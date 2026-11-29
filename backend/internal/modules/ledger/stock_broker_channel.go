package ledger

import (
	"context"
	"database/sql"
)

const brokerChannelTool = "ledger_set_broker_channel"
const brokerChannelAction = "broker_channel"

type MCPBrokerChannelInput struct {
	MCPWriteFields
	Channel string `json:"channel"`
	Reason  string `json:"reason"`
}

// Backfill one confirmed broker, in place, without reconstructing trades.
// In particular a subscription's actual debit, rounded NAV and original source
// must survive a metadata correction. Named channels are never silently merged.
func assignBrokerChannel(ctx context.Context, tx *sql.Tx, st *stockState, key, stamp, name string) error {
	if !validChannelName(name) {
		return ErrOperation
	}
	compatible := func(s string) bool { return s == "" || s == name }
	if !compatible(st.journal.DefaultChannel) {
		return ErrConflict
	}
	for _, o := range st.journal.CashBalances {
		if !compatible(o.Channel) {
			return ErrConflict
		}
	}
	seen := map[string]bool{}
	for _, o := range st.journal.Openings {
		if !compatible(o.Channel) || seen[o.InstrumentID] {
			return ErrConflict
		}
		seen[o.InstrumentID] = true
	}
	for _, e := range st.entries {
		if !e.Voided && !compatible(e.Channel) {
			return ErrConflict
		}
	}
	for n, old := range st.entries {
		if old.Voided || old.Channel != "" {
			continue
		}
		next := old
		next.Channel = name
		if err := putStockEntry(ctx, tx, st.account.ID, key, "human", stamp, &next, &old); err != nil {
			return err
		}
		st.entries[n] = next
	}
	for n := range st.journal.Openings {
		st.journal.Openings[n].Channel = name
	}
	st.journal.DefaultChannel = name
	return nil
}

// The fallback is explicit per account. It is not inferred from an unrelated
// account, a currency or the name of the investor. Never overwrite a supplied label.
func (j StockJournal) brokerChannel(channel string) string {
	if channel == "" {
		return j.DefaultChannel
	}
	return channel
}
