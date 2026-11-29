package ledger

import (
	"context"
	"encoding/json"
	"errors"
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
	raw, count, err := s.Store.ChangeCurrency(ctx, mcpWriteKey(in.AccountID, in.RequestID), in.AccountID, in.Currency, in.ExpectedVersion, in.Reason, s.FX)
	if errors.Is(err, ErrFXUnavailable) || errors.Is(err, ErrFXTimeout) {
		return out, mcpIssue("fx_unavailable", "缺少记录日期的历史参考汇率，未切换币种", "retry_same_request")
	}
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(raw, &out.Account); err != nil {
		return out, err
	}
	out.Rates = count
	return out, nil
}
