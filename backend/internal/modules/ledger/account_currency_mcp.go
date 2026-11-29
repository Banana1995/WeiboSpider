package ledger

import (
	"context"
	"encoding/json"
)

const currencyTool = "ledger_change_currency"

type MCPCurrencyInput struct {
	RequestID       string   `json:"request_id"`
	AccountID       string   `json:"account_id"`
	Currency        Currency `json:"currency"`
	ExpectedVersion string   `json:"expected_version"`
	Reason          string   `json:"reason"`
}

func (in MCPCurrencyInput) mcpWriteIdentity() MCPWriteFields {
	return MCPWriteFields{AccountID: in.AccountID, RequestID: in.RequestID, ExpectedVersion: in.ExpectedVersion}
}

type MCPCurrencyResult struct {
	Account accountJSON `json:"account"`
	Rates   int         `json:"rates_used"`
}

func (s MCPService) ChangeCurrency(ctx context.Context, in MCPCurrencyInput) (MCPCurrencyResult, error) {
	var out MCPCurrencyResult
	if !validID(in.AccountID) || !validID(in.RequestID) || !in.Currency.valid() || !mcpText(in.Reason, 512, true) {
		return out, mcpInvalid("account_id", "request_id", "currency", "reason")
	}
	if _, err := positiveInteger(in.ExpectedVersion); err != nil {
		return out, mcpInvalid("expected_version")
	}
	if s.FX == nil {
		return out, mcpIssue("fx_unavailable", "汇率服务暂不可用，未切换币种", "retry_same_request")
	}
	info, _, err := s.Store.Account(ctx, in.AccountID)
	if err != nil {
		return out, err
	}
	if info.Currency == in.Currency {
		return out, mcpIssue("same_currency", "账户已经是该币种", "fix_input", "currency")
	}
	dates, err := s.Store.RecordDates(ctx, in.AccountID)
	if err != nil {
		return out, err
	}
	rates := map[string]Rate{}
	for _, d := range dates {
		q, err := s.FX.Fetch(ctx, FXRequest{Base: info.Currency, Quote: in.Currency, Mode: "historical", Date: d})
		if err != nil || q.Rate <= 0 || q.Date > d {
			return out, mcpIssue("fx_unavailable", "无法取得该记录日期的历史汇率，未切换币种", "retry_same_request")
		}
		rates[d] = q.Rate
	}
	raw, err := s.Store.ChangeCurrency(ctx, mcpWriteKey(in.AccountID, in.RequestID), in.AccountID, in.Currency, in.ExpectedVersion, in.Reason, rates)
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(raw, &out.Account); err != nil {
		return out, err
	}
	out.Rates = len(rates)
	return out, nil
}
