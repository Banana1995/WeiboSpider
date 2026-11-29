package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

const stockIntervalMinutes = 20

var stockMarkets = [...]string{"SH", "SZ", "HK"}

// A post-close sample records the settled closing price. An intraday slot can
// land just before the closing auction prints, and the source may keep serving
// that tick afterwards, so each market gets one more sample after its session
// ends: A 股 15:05；港股 16:15（16:00 收市竞价，收盘价约 16:10 公布）。
func stockCloseSample(day time.Time, market string) time.Time {
	day = day.In(fxBeijing)
	day = time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, fxBeijing)
	minute := 15*60 + 5
	if market == "HK" {
		minute = 16*60 + 15
	}
	return day.Add(time.Duration(minute) * time.Minute)
}

func isStockCloseSample(slot time.Time, market string) bool {
	slot = slot.In(fxBeijing)
	return !slot.IsZero() && slot.Equal(stockCloseSample(slot, market))
}

func stockWeekday(day time.Time) bool {
	return day.Weekday() != time.Saturday && day.Weekday() != time.Sunday
}

// Calendar times only nominate slots. Actual trading is confirmed separately
// for each held exchange. Never replay missed slots over lunch or after close.
func stockQuoteSchedule(now time.Time) (slot time.Time, markets []string, next time.Time) {
	now = now.In(fxBeijing)
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, fxBeijing)
	for next = day.AddDate(0, 0, 1); !stockWeekday(next); next = next.AddDate(0, 0, 1) {
	}
	const morning, afternoon = 9*60 + 30, 13 * 60
	next = next.Add((morning + stockIntervalMinutes) * time.Minute)
	if !stockWeekday(day) {
		return
	}
	for _, market := range stockMarkets {
		lunch, closeMinute := 11*60+30, 15*60
		if market == "HK" {
			lunch, closeMinute = 12*60, 16*60
		}
		for _, window := range [][2]int{{morning, lunch}, {afternoon, closeMinute}} {
			if !now.Before(day.Add(time.Duration(window[1]+1) * time.Minute)) {
				continue
			}
			// End of each 20-minute interval, plus the close of a short interval.
			for m := window[0]; m < window[1]; {
				m = min(m+stockIntervalMinutes, window[1])
				at := day.Add(time.Duration(m) * time.Minute)
				if at.After(now) {
					if at.Before(next) {
						next = at
					}
					break
				}
				if at.After(slot) {
					slot, markets = at, nil
				}
				if at.Equal(slot) {
					markets = append(markets, market)
				}
			}
		}
		// One settled-close sample after the session, even when the ordinary
		// 20-minute grid has no slot left that day.
		if at := stockCloseSample(day, market); at.After(now) {
			if at.Before(next) {
				next = at
			}
		} else {
			if at.After(slot) {
				slot, markets = at, nil
			}
			if at.Equal(slot) {
				markets = append(markets, market)
			}
		}
	}
	return
}

var errStockSession = errors.New("market session evidence unavailable")

type stockTape struct {
	date string
	bar  time.Time
}

// Parse the exchange's own index minute tape. It is NOT an individual holding
// (which could be suspended), a weekday alone, or a quote-server timestamp
// (which may advance on a holiday). No annual holiday table to expire.
func (p *TencentQuotes) stockIndexTape(ctx context.Context, market string) (stockTape, error) {
	symbol := map[string]string{"SH": "sh000001", "SZ": "sz399001", "HK": "hkHSI"}[market]
	if symbol == "" {
		return stockTape{}, errStockSession
	}
	body, err := p.get(ctx, "https://web.ifzq.gtimg.cn/appstock/app/minute/query?code="+symbol, 256<<10)
	if err != nil {
		return stockTape{}, err
	}
	var tape struct {
		Code *int `json:"code"`
		Data map[string]struct {
			Data struct {
				Date string   `json:"date"`
				Bars []string `json:"data"`
			} `json:"data"`
			QT map[string]json.RawMessage `json:"qt"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &tape); err != nil || tape.Code == nil || *tape.Code != 0 {
		return stockTape{}, errStockSession
	}
	row, ok := tape.Data[symbol]
	var identity []string
	if !ok || json.Unmarshal(row.QT[symbol], &identity) != nil || len(identity) < 3 || identity[2] != symbol[2:] {
		return stockTape{}, errStockSession
	}
	if len(row.Data.Bars) == 0 {
		return stockTape{date: row.Data.Date}, nil
	}
	fields := strings.Fields(row.Data.Bars[len(row.Data.Bars)-1])
	if len(fields) < 3 {
		return stockTape{}, errStockSession
	}
	bar, err := time.ParseInLocation("200601021504", row.Data.Date+fields[0], fxBeijing)
	price, pErr := ParsePrice(fields[1])
	volume, vErr := ParseQuantity(fields[2])
	if err != nil || pErr != nil || vErr != nil || price <= 0 || volume <= 0 {
		return stockTape{}, errStockSession
	}
	return stockTape{date: row.Data.Date, bar: bar}, nil
}

func (p *TencentQuotes) stockMarketOpen(ctx context.Context, market string, now time.Time) (bool, error) {
	tape, err := p.stockIndexTape(ctx, market)
	if err != nil {
		return false, err
	}
	now = now.In(fxBeijing)
	if tape.date != now.Format("20060102") || tape.bar.IsZero() {
		return false, nil
	}
	// At 13:00 the tape may simply repeat the morning close. A half-day
	// (or a halt) cannot authorize an afternoon refresh from that marker.
	if now.Hour() >= 13 && (tape.bar.Hour() < 13 || tape.bar.Hour() == 13 && tape.bar.Minute() == 0) {
		return false, nil
	}
	age := now.Truncate(time.Minute).Sub(tape.bar)
	return age >= 0 && age <= stockIntervalMinutes*time.Minute, nil
}

// stockMarketClosedToday proves the exchange already produced today's tape, so
// the one post-close sample can read the settled closing price even on a half
// day or when the ordinary 20-minute freshness window has passed. A holiday
// has no tape for today and yields false.
func (p *TencentQuotes) stockMarketClosedToday(ctx context.Context, market string, now time.Time) (bool, error) {
	tape, err := p.stockIndexTape(ctx, market)
	if err != nil {
		return false, err
	}
	now = now.In(fxBeijing)
	if tape.date != now.Format("20060102") || tape.bar.IsZero() {
		return false, nil
	}
	return !tape.bar.After(now), nil
}
