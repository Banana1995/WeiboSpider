package ledger

import (
	"math"
	"regexp"
	"time"
)

// Some issuers declare in RMB and publish an explicit HKD equivalent. Never
// substitute a spot rate or parse amounts from in-kind distribution text.
var hkConvertedCash = regexp.MustCompile(`^每股派(?:人民币|人民幣|美元)[0-9]+(?:\.[0-9]+)?元?[（(](?:相当于|相當於)(?:港币|港幣|港元)([0-9]+(?:\.[0-9]+)?)元?[）)]$`)

// One event ID per ex-date is also the key for historical cash corrections,
// FX evidence and user suppression. Keep that identity for a combined payout.
type hkPayouts map[string]hkPayoutParts

type hkPayoutParts struct {
	regular, special DividendEvent
}

func (p hkPayouts) add(e DividendEvent, special bool) error {
	if !e.valid() {
		return nil // incomplete announcement; wait for confirmed dates
	}
	parts := p[e.ID]
	part := &parts.regular
	if special {
		part = &parts.special
	}
	if part.ID != "" && *part != e {
		return ErrConflict // two different amounts for the same component
	}
	*part = e
	p[e.ID] = parts
	return nil
}

func (p hkPayoutParts) event() (DividendEvent, error) {
	a, b := p.regular, p.special
	if a.ID == "" {
		return b, nil
	}
	if b.ID == "" {
		return a, nil
	}
	if a.PayDate != b.PayDate || a.Currency != b.Currency || a.PerShare > math.MaxInt64-b.PerShare {
		return DividendEvent{}, ErrConflict
	}
	a.PerShare += b.PerShare
	a.Content = "普通股息：" + a.Content + "；特别股息：" + b.Content
	return a, nil
}

// Stock Connect receipts can follow the announced pay date by several days
// (including a weekend or holiday). Only match forward, never back to ex.
func (e DividendEvent) hkBrokerCredit(day string) bool {
	if day <= e.PayDate || !validDate(day) {
		return false
	}
	pay, err := time.Parse(time.DateOnly, e.PayDate)
	return err == nil && day <= pay.AddDate(0, 0, 5).Format(time.DateOnly)
}
