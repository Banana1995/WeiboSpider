package ledger

import "slices"

// A CNY broker can keep HKD for Shenzhen B shares. Neither an HKD balance
// nor a broker's display name identifies a local Hong Kong trading channel.
func (j StockJournal) validHKLocalChannels() bool {
	for n, ch := range j.HKLocalChannels {
		if !validChannelName(ch) || n > 0 && j.HKLocalChannels[n-1] >= ch || !slices.ContainsFunc(j.CashBalances, func(b CashObservation) bool { return b.Channel == ch && b.Currency == HKD }) {
			return false
		}
	}
	return true
}

func (st *stockState) registerHKLocalChannels(channels []string, rows []CashBalance) error {
	if len(channels) == 0 {
		return nil
	}
	if len(channels) > len(rows) {
		return ErrOperation
	}
	next := slices.Clone(st.journal.HKLocalChannels)
	for n, ch := range channels {
		if !validChannelName(ch) || slices.Contains(channels[:n], ch) || !slices.ContainsFunc(rows, func(b CashBalance) bool { return b.Channel == ch && b.Currency == HKD }) {
			return ErrOperation
		}
		if slices.Contains(next, ch) {
			continue
		}
		// Do not reinterpret a Stock Connect channel as a local brokerage.
		for _, e := range st.entries {
			if !e.Voided && e.Channel == ch && st.instruments[e.InstrumentID].Market == "HK" && e.FXCurrency != HKD {
				return ErrConflict
			}
		}
		next = append(next, ch)
	}
	slices.Sort(next)
	st.journal.HKLocalChannels = next
	return nil
}

func (st stockState) channelSettlement(i Instrument, channel string, old *StockEntry) Currency {
	if i.Market == "HK" && slices.Contains(st.journal.HKLocalChannels, channel) {
		return HKD
	}
	return st.settlementTarget(old)
}

func sameDividendChannel(a, b string) bool { return a == "" || b == "" || a == b }

type payoutLeg struct {
	id, channel string
	quantity    Quantity
}

// Keep the existing aggregate ID for historical corrections. New HK payouts
// have a stable identity per broker, even if a second channel is added later.
func (st stockState) payoutLegs(event DividendEvent, id string, p *stockPosition) []payoutLeg {
	base := payoutLeg{id: event.ID + "-" + receiptDigest(id)[:12]}
	if p != nil {
		base.quantity = p.quantity
		if ch := st.journal.DefaultChannel; ch != "" && p.channels[ch] == p.quantity {
			base.channel = ch
		}
	}
	if event.Market != "HK" {
		return []payoutLeg{base}
	}
	byChannel := map[string]Quantity{}
	var shares Quantity
	if p != nil {
		for ch, q := range p.channels {
			if ch != "" && q > 0 {
				byChannel[ch] = q
				shares += q
			}
		}
	}
	legacyChannel := ""
	for _, e := range st.entries {
		if e.InstrumentID != id || e.Event == nil || e.Event.ID != event.ID {
			continue
		}
		if e.ID == base.id {
			if e.Channel == "" {
				return []payoutLeg{base}
			}
			legacyChannel = e.Channel
		}
		if _, ok := byChannel[e.Channel]; !ok {
			byChannel[e.Channel] = 0
		} // replay a deleted or corrected trade
	}
	if shares != base.quantity || len(byChannel) == 0 {
		return []payoutLeg{base}
	}
	channels := make([]string, 0, len(byChannel))
	for ch := range byChannel {
		channels = append(channels, ch)
	}
	slices.Sort(channels)
	legs := make([]payoutLeg, 0, len(channels))
	for _, ch := range channels {
		entryID := base.id
		if ch != legacyChannel {
			entryID = event.ID + "-" + receiptDigest(id + "\x00" + ch)[:24]
		}
		legs = append(legs, payoutLeg{entryID, ch, byChannel[ch]})
	}
	return legs
}
