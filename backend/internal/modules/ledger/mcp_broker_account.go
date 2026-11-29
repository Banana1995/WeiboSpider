package ledger

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const brokerAccountTool = "ledger_create_account"

// A statement is a complete initial history for a NEW investment account.
// It cannot replace an existing book, alter a site login, or create funding.
type brokerAccountInput struct {
	RequestID   string            `json:"request_id"`
	Name        string            `json:"name"`
	Currency    Currency          `json:"currency"`
	OpeningDate string            `json:"opening_date"`
	Statement   *initialStatement `json:"statement,omitempty"`
}
type initialStatement struct {
	Through string         `json:"through"`
	Rows    []statementRow `json:"rows"`
}
type statementRow struct {
	Instrument MCPInstrumentSelector `json:"instrument"`
	Currency   Currency              `json:"currency"`
	Kind       string                `json:"kind"`
	Date       string                `json:"date"`
	Time       string                `json:"time,omitempty"`
	Quantity   string                `json:"quantity"`
	Price      string                `json:"price"`
	Fee        string                `json:"fee"`
	Amount     string                `json:"amount"`
	Channel    string                `json:"channel,omitempty"`
	SourceRef  string                `json:"source_ref"`
}
type brokerAccountResult struct {
	AccountID   string   `json:"account_id"`
	Name        string   `json:"name"`
	Currency    Currency `json:"currency"`
	OpeningDate string   `json:"opening_date"`
	Imported    int      `json:"imported"`
	ReceiptID   string   `json:"receipt_id"`
}

func brokerAccountSchema() mcpSchema {
	r := mcpObject(mcpSchema{
		"instrument": mcpInstrumentSchema(), "currency": mcpEnum("HKD", "CNY", "USD"),
		"kind": mcpEnum("buy", "sell", "subscribe", "dividend", "tax"), "date": mcpDate("券商实际日期"),
		"time":     mcpSchema{"type": "string", "pattern": "^[0-9]{2}:[0-9]{2}:[0-9]{2}$", "description": "券商实际时间，未知时省略"},
		"quantity": mcpNumber("6"), "price": mcpNumber("6"), "fee": mcpNumber("2"), "amount": mcpNumber("2"),
		"channel": mcpString("实际券商渠道，可省略", 128), "source_ref": mcpString("每笔唯一的原始凭证编号或文件名加图内行号", 256),
	}, "instrument", "currency", "kind", "date", "quantity", "price", "fee", "amount", "source_ref")
	return mcpObject(mcpSchema{
		"request_id": mcpID("稳定业务请求号：重试必须沿用同号和相同数据"), "name": mcpString("投资账户名称；已有同名账户则拒绝", 512),
		"currency": mcpEnum("HKD", "CNY", "USD"), "opening_date": mcpDate("用户确认的账本开始日期；不可猜测"),
		"statement": mcpObject(mcpSchema{"through": mcpDate("券商完整历史的截止日期；在此日及之前到账的分红按凭证记，不另外自动生成"), "rows": mcpSchema{"type": "array", "items": r, "minItems": 1, "maxItems": 100}}, "through", "rows"),
	}, "request_id", "name", "currency", "opening_date")
}

func (r statementRow) stockInput() (*StockInput, error) {
	c, ok := mcpChannel(r.Channel)
	if !ok || !r.Instrument.valid() || !r.Currency.valid() || !validDate(r.Date) || !mcpText(r.SourceRef, 256, true) || strings.TrimSpace(r.SourceRef) != r.SourceRef {
		return nil, ErrOperation
	}
	if r.Time != "" {
		if t, e := time.Parse("15:04:05", r.Time); e != nil || t.Format("15:04:05") != r.Time {
			return nil, ErrOperation
		}
	}
	q, eq := mcpDecimal(r.Quantity, 6, false)
	p, ep := mcpDecimal(r.Price, 6, false)
	f, ef := mcpDecimal(r.Fee, 2, false)
	a, ea := mcpDecimal(r.Amount, 2, false)
	if errors.Join(eq, ep, ef, ea) != nil {
		return nil, ErrPrecision
	}
	e := &StockInput{Kind: r.Kind, Date: r.Date, Quantity: Quantity(mcpFixed(q, 6)), Price: Price(mcpFixed(p, 6)), Fee: Money(mcpFixed(f, 2)), Channel: c}
	amount := Money(mcpFixed(a, 2))
	switch r.Kind {
	case "buy", "sell":
		if e.Quantity <= 0 || e.Price <= 0 {
			return nil, ErrOperation
		}
		v, err := TradeAmount(e.Quantity, e.Price)
		if err != nil {
			return nil, err
		}
		if r.Kind == "buy" {
			v, err = AddMoney(v, e.Fee)
		} else {
			v, err = SubMoney(v, e.Fee)
		}
		if err != nil || v != amount {
			return nil, ErrOperation
		}
	case "subscribe":
		if !isSubscriptionFund(r.Instrument.Market, r.Instrument.Code) || !validSubscription(e.Quantity, e.Price, e.Fee, amount) {
			return nil, ErrOperation
		}
		e.Kind, e.Subscription, e.Amount = "buy", true, amount
	case "dividend", "tax":
		if e.Quantity != 0 || e.Fee != 0 || amount <= 0 || r.Kind == "tax" && e.Price != 0 {
			return nil, ErrOperation
		}
		// A broker's displayed price on a dividend is not its per-share payout.
		// The original row, including that price, goes into the creation audit.
		e.Price = 0
		e.Amount = amount
	default:
		return nil, ErrOperation
	}
	return e, nil
}

// fmtUnits renders an exact fixed-point value without insignificant zeros.
func fmtUnits(value string) string {
	whole, fraction, _ := strings.Cut(value, ".")
	if whole == "" {
		whole = "0"
	}
	for n := len(whole) - 3; n > 0; n -= 3 {
		whole = whole[:n] + "," + whole[n:]
	}
	if fraction = strings.TrimRight(fraction, "0"); fraction != "" {
		whole += "." + fraction
	}
	return whole
}

// Cash amounts keep the two currency decimals even when they end in zero.
func fmtMoney(value string) string {
	whole, fraction, _ := strings.Cut(value, ".")
	if whole == "" {
		whole = "0"
	}
	for n := len(whole) - 3; n > 0; n -= 3 {
		whole = whole[:n] + "," + whole[n:]
	}
	return whole + "." + (fraction + "00")[:2]
}

// The record start already shows the date, so the note names the security and
// the actual transaction: quantity, displayed unit price or cash amount.
func (r statementRow) readableNote(name string, quantity Quantity) string {
	name = strings.ReplaceAll(name, "Ｂ", "B")
	amount, err := ParseMoney(r.Amount)
	if err != nil {
		return name
	}
	switch r.Kind {
	case "dividend":
		return name + "分红 " + fmtMoney(amount.String()) + " " + string(r.Currency)
	case "tax":
		return name + "红利税 " + fmtMoney(amount.String()) + " " + string(r.Currency)
	}
	action := map[string]string{"buy": "买入", "sell": "卖出", "subscribe": "申购"}[r.Kind]
	unit := "股"
	if listedFundName(r.Instrument.Market, r.Instrument.Code) != "" {
		unit = "份"
	}
	// A subscription's displayed figure is NAV, but its real debit is the
	// amount the broker took. Never present an unscaled figure as a unit price.
	price, err := ParsePrice(r.Price)
	if err != nil || r.Kind == "subscribe" || price <= 0 {
		return action + name + " " + fmtUnits(quantity.String()) + " " + unit + "，实际扣款 " + fmtMoney(amount.String()) + " " + string(r.Currency)
	}
	return action + name + " " + fmtUnits(quantity.String()) + " " + unit + "，成交单价 " + fmtUnits(price.String()) + " " + string(r.Currency)
}

func (s MCPService) createBrokerAccount(ctx context.Context, in brokerAccountInput) (brokerAccountResult, error) {
	var zero brokerAccountResult
	today, _, err := s.Store.cutoff()
	if err != nil {
		return zero, err
	}
	if !validID(in.RequestID) || !validText(in.Name) || strings.TrimSpace(in.Name) != in.Name || !mcpText(in.Name, 512, true) || !in.Currency.valid() || !validDate(in.OpeningDate) || in.OpeningDate > today {
		return zero, mcpInvalid("request_id", "name", "currency", "opening_date")
	}
	id := "mcp-acct-" + receiptDigest(in.RequestID)[:32]
	key := "mcp-create-" + receiptDigest(in.RequestID)
	account := ReportedAccountInput{id, in.Name, in.Currency, in.OpeningDate}
	result := brokerAccountResult{AccountID: id, Name: in.Name, Currency: in.Currency, OpeningDate: in.OpeningDate, ReceiptID: key}
	var rows []statementRow
	if st := in.Statement; st != nil {
		if !validDate(st.Through) || st.Through < in.OpeningDate || st.Through > today || len(st.Rows) == 0 || len(st.Rows) > 100 {
			return zero, mcpInvalid("statement.through", "statement.rows")
		}
		rows = st.Rows
	}
	result.Imported = len(rows)
	inputs := make([]*StockInput, len(rows))
	refs := map[string]bool{}
	for n, r := range rows {
		e, err := r.stockInput()
		if err != nil || r.Date < in.OpeningDate || r.Date > in.Statement.Through || n > 0 && rows[n-1].Date > r.Date || refs[r.SourceRef] {
			return zero, mcpInvalid(fmt.Sprintf("statement.rows[%d]", n))
		}
		inputs[n] = e
		refs[r.SourceRef] = true
	}
	// Bind the web account receipt to the entire ordered statement, including
	// repeated fills. Each original source reference is also on its audited row.
	batch, err := json.Marshal(in)
	if err != nil {
		return zero, err
	}
	intent := reportedAccountIntent{"mcp-broker-account-v1/" + receiptDigest(string(batch)), account}
	canonical, err := json.Marshal(intent)
	if err != nil {
		return zero, err
	}
	var found bool
	err = s.Store.db.WithTx(ctx, func(tx *sql.Tx) error {
		r, ok, err := loadReceipt(ctx, tx, key, "reported_account", string(canonical))
		found = ok
		if err != nil || !ok {
			return err
		}
		return validateAccountReceipt(ctx, tx, intent, r.Response, key, r.AuditID)
	})
	if err != nil {
		return zero, err
	}
	if found {
		return result, nil
	}
	// Resolve each exact identity before opening the writing transaction.
	identities := map[MCPInstrumentSelector]InstrumentSearchItem{}
	for n, r := range rows {
		item, ok := identities[r.Instrument]
		if !ok {
			x, err := s.SearchInstruments(ctx, MCPInstrumentQuery{Market: r.Instrument.Market, Query: r.Instrument.Code})
			if err != nil {
				return zero, err
			}
			if len(x.Items) != 1 || x.Items[0].Market != r.Instrument.Market || x.Items[0].Code != r.Instrument.Code {
				return zero, mcpInvalid(fmt.Sprintf("statement.rows[%d].instrument", n))
			}
			item = x.Items[0]
			identities[r.Instrument] = item
		}
		if item.Currency != r.Currency {
			return zero, mcpInvalid(fmt.Sprintf("statement.rows[%d].currency", n))
		}
	}
	_, err = s.Store.accountReceipt(ctx, key, "reported_account", intent, func(tx *sql.Tx) (any, int64, error) {
		var same bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM accounts WHERE name=?)`, in.Name).Scan(&same); err != nil {
			return nil, 0, err
		}
		if same {
			return nil, 0, mcpIssue("account_name_exists", "已有同名投资账户，未写入任何数据", "select_existing", "name")
		}
		acct, audit, err := s.Store.createReportedAccountTx(ctx, tx, key, account)
		if err != nil || in.Statement == nil {
			return acct, audit, err
		}
		// Fresh, empty state: set the paid-dividend coverage before replaying
		// the first fill, so statement dates never race the background worker.
		st, err := readStockState(ctx, tx, id)
		if err != nil {
			return nil, 0, err
		}
		day, stamp, err := s.Store.cutoff()
		if err != nil {
			return nil, 0, err
		}
		st.journal.StatementThrough = in.Statement.Through
		if _, err = saveStockProjection(ctx, tx, &st, key, "human", day, stamp); err != nil {
			return nil, 0, err
		}
		securities := map[MCPInstrumentSelector]instrumentJSON{}
		version := st.version()
		for n, r := range rows {
			e := inputs[n]
			security, seen := securities[r.Instrument]
			if !seen {
				i := identities[r.Instrument]
				security = instrumentJSON{"mcp-instrument-" + receiptDigest(i.Market+"/"+i.Code), i.Market, i.Code, i.Name, i.Currency}
				var existing instrumentJSON
				err := tx.QueryRowContext(ctx, `SELECT id,market,code,name,currency FROM instruments WHERE market=? AND code=? ORDER BY id LIMIT 1`, i.Market, i.Code).Scan(&existing.ID, &existing.Market, &existing.Code, &existing.Name, &existing.Currency)
				if err == nil {
					if existing.Currency != i.Currency {
						return nil, 0, ErrCorrupt
					}
					security = existing
				} else if !errors.Is(err, sql.ErrNoRows) {
					return nil, 0, err
				}
				securities[r.Instrument] = security
			}
			e.InstrumentID = security.ID
			e.Note = r.readableNote(security.Name, e.Quantity)
			if security.Currency == account.Currency {
				e.FX = 100000000
			}
			cmd := StockCommand{Action: "create", ExpectedVersion: version, ID: "broker-row-" + receiptDigest(id+"/"+r.SourceRef), Entry: e, statementProof: &rows[n]}
			if !seen {
				cmd.Security = &security
			}
			m, err := s.Store.applyStockCommandTx(ctx, tx, id, key, cmd)
			if err != nil {
				return nil, 0, err
			}
			version = m.After.version()
		}
		return acct, audit, nil
	})
	if err != nil {
		return zero, err
	}
	if s.Dividends != nil {
		s.Dividends.Trigger()
	}
	return result, nil
}
