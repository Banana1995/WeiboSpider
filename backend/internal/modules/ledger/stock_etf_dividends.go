package ledger

import (
	"encoding/xml"
	"regexp"
	"strings"
)

// Mainland brokers can credit on the record date or between ex and payment.
// Use the same window when syncing and when accepting a manual entry.
func (e DividendEvent) matchesPaymentDate(day string) bool {
	if day == e.ExDate || day == e.PayDate {
		return true
	}
	if e.Market == "HK" {
		return e.hkBrokerCredit(day)
	}
	return day == e.RecordDate || (e.bShare() || listedFundName(e.Market, e.Code) != "") && day > e.ExDate && day < e.PayDate
}

var etfTable = regexp.MustCompile(`(?is)<table\b[^>]*>.*?</table>`)
var etfTitle = regexp.MustCompile(`<title>[^<]*\(([0-9]{6})\)基金分红送配[^<]*</title>`)
var etfCashPlan = regexp.MustCompile(`^每10份派现金([0-9]+(?:\.[0-9]+)?)元$`)

// Eastmoney publishes the cash and split tables as self-contained XML-compatible
// fragments. Require both schemas and the requested code before trusting a page.
func parseETFDistributions(data []byte, i Instrument, c *DividendCache) error {
	title := etfTitle.FindSubmatch(data)
	if i.Currency != CNY || title == nil || string(title[1]) != i.Code {
		return ErrOperation
	}
	seenCash, seenSplit := false, false
	for _, fragment := range etfTable.FindAll(data, -1) {
		var table struct {
			Header []string `xml:"thead>tr>th"`
			Rows   []struct {
				Cells []string `xml:"td"`
			} `xml:"tbody>tr"`
		}
		if xml.Unmarshal(fragment, &table) != nil {
			continue
		}
		cash := false
		empty := "暂无拆分信息!"
		switch strings.Join(table.Header, "|") {
		case "年份|权益登记日|除息日|每10份分红|分红发放日":
			if seenCash {
				return ErrConflict
			}
			cash, seenCash, empty = true, true, "暂无分红信息!"
		case "年份|拆分折算日|拆分类型|拆分折算比例":
			if seenSplit {
				return ErrConflict
			}
			seenSplit = true
		default:
			continue
		}
		if len(table.Rows) == 0 {
			return ErrOperation
		}
		for _, row := range table.Rows {
			v := row.Cells
			if len(table.Rows) == 1 && len(v) == 1 && strings.TrimSpace(v[0]) == empty {
				continue
			}
			if len(v) != len(table.Header) || !validDate(v[1]) {
				return ErrOperation
			}
			if !cash {
				c.Blocks = append(c.Blocks, v[1])
				continue
			}
			plan := etfCashPlan.FindStringSubmatch(v[3])
			if plan == nil {
				return ErrOperation
			}
			price, ok := dividendPrice("10派"+plan[1]+"元", false, CNY)
			e := DividendEvent{dividendID(i.Market, i.Code, v[2]), i.Market, i.Code, CNY, price, v[1], v[2], v[4], "Eastmoney", v[3]}
			if !ok || !e.valid() {
				return ErrOperation
			}
			c.Events = append(c.Events, e)
		}
	}
	if !seenCash || !seenSplit {
		return ErrOperation
	}
	c.Message = "场内 ETF 按公告每份现金分红计算；涉及份额折算时请核对券商流水。"
	return nil
}
