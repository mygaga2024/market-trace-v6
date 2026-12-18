package market

import (
	"fmt"
	"math"
	"time"

	"github.com/mygaga2024/market-trace-v6/internal/domain"
)

const (
	defaultQuoteTTL   = 18 * time.Second
	defaultKlineTTL   = 3 * time.Minute
	defaultStaleAfter = 3 * time.Minute
)

var shanghaiLocation = func() *time.Location {
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.FixedZone("CST", 8*60*60)
	}
	return location
}()

func nowInShanghai() time.Time {
	return time.Now().In(shanghaiLocation)
}

func isContinuousTrading(now time.Time) bool {
	local := now.In(shanghaiLocation)
	if local.Weekday() == time.Saturday || local.Weekday() == time.Sunday {
		return false
	}
	minutes := local.Hour()*60 + local.Minute()
	return (minutes >= 9*60+30 && minutes <= 11*60+30) ||
		(minutes >= 13*60 && minutes <= 15*60)
}

func dataQuality(source string, asOf, receivedAt, now time.Time, staleAfter time.Duration, completeness float64) domain.DataQuality {
	if source == "" {
		source = "unknown"
	}
	if receivedAt.IsZero() {
		receivedAt = now
	}
	receivedAt = receivedAt.In(shanghaiLocation)
	if asOf.IsZero() {
		asOf = receivedAt
	} else {
		asOf = asOf.In(shanghaiLocation)
	}
	delay := receivedAt.Sub(asOf)
	if delay < 0 {
		delay = 0
	}
	completeness = math.Max(0, math.Min(100, completeness))
	quality := domain.DataQuality{
		Source:          source,
		AsOf:            asOf,
		ReceivedAt:      receivedAt,
		DelayMS:         delay.Milliseconds(),
		CompletenessPct: math.Round(completeness*10) / 10,
	}
	switch {
	case completeness <= 0:
		quality.Stale = true
		quality.QualityReason = "行情字段缺失，未获得可用价格"
	case isContinuousTrading(now) && delay > staleAfter:
		quality.Stale = true
		quality.QualityReason = fmt.Sprintf("连续竞价期间行情延迟超过 %s", staleAfter)
	}
	return quality
}

func refreshQuoteQuality(quote domain.Quote, staleAfter time.Duration, now time.Time) domain.Quote {
	quote.DataQuality = dataQuality(
		quote.Source,
		quote.AsOf,
		quote.ReceivedAt,
		now,
		staleAfter,
		quoteCompleteness(quote),
	)
	return quote
}

func refreshIndexQuality(index domain.IndexQuote, staleAfter time.Duration, now time.Time) domain.IndexQuote {
	completeness := fieldCompleteness(
		index.Price != nil,
		index.Change != nil,
		index.ChangePct != nil,
	)
	index.DataQuality = dataQuality(
		index.Source,
		index.AsOf,
		index.ReceivedAt,
		now,
		staleAfter,
		completeness,
	)
	return index
}

func refreshBreadthQuality(breadth domain.MarketBreadth, staleAfter time.Duration, now time.Time) domain.MarketBreadth {
	completeness := 0.0
	if breadth.Total > 0 {
		completeness = 100
	}
	breadth.DataQuality = dataQuality(
		breadth.Source,
		breadth.AsOf,
		breadth.ReceivedAt,
		now,
		staleAfter,
		completeness,
	)
	return breadth
}

func unavailableBreadth(source string, now time.Time) domain.MarketBreadth {
	return domain.MarketBreadth{
		Scope: "all-a-shares",
		DataQuality: domain.DataQuality{
			Source:          source,
			AsOf:            now,
			ReceivedAt:      now,
			Stale:           true,
			CompletenessPct: 0,
			QualityReason:   "全市场涨跌家数暂不可用",
		},
	}
}

func quoteCompleteness(quote domain.Quote) float64 {
	return fieldCompleteness(
		quote.Price != nil,
		quote.PrevClose != nil,
		quote.Open != nil,
		quote.High != nil,
		quote.Low != nil,
		quote.Change != nil,
		quote.ChangePct != nil,
		quote.Volume != nil,
		quote.Amount != nil,
	)
}

func fieldCompleteness(fields ...bool) float64 {
	if len(fields) == 0 {
		return 0
	}
	present := 0
	for _, field := range fields {
		if field {
			present++
		}
	}
	return float64(present) / float64(len(fields)) * 100
}

func aggregateQuoteQuality(quotes []domain.Quote, expected int, source string, now time.Time, staleAfter time.Duration) domain.DataQuality {
	if expected <= 0 {
		return dataQuality(source, now, now, now, staleAfter, 100)
	}

	var receivedAt time.Time
	var asOf time.Time
	available := 0
	stale := false
	reasons := []string{}
	for _, quote := range quotes {
		if quote.Price == nil {
			continue
		}
		available++
		if quote.ReceivedAt.After(receivedAt) {
			receivedAt = quote.ReceivedAt
		}
		if !quote.AsOf.IsZero() && (asOf.IsZero() || quote.AsOf.Before(asOf)) {
			asOf = quote.AsOf
		}
		if quote.Stale {
			stale = true
			if quote.QualityReason != "" && len(reasons) < 2 {
				reasons = append(reasons, quote.QualityReason)
			}
		}
	}
	if receivedAt.IsZero() {
		receivedAt = now
	}
	quality := dataQuality(
		source,
		asOf,
		receivedAt,
		now,
		staleAfter,
		float64(available)/float64(expected)*100,
	)
	if stale {
		quality.Stale = true
		quality.QualityReason = "部分行情数据陈旧"
		if len(reasons) > 0 {
			quality.QualityReason = reasons[0]
		}
	}
	return quality
}

func aggregateIndexQuality(indices []domain.IndexQuote, source string, now time.Time, staleAfter time.Duration) domain.DataQuality {
	quotes := make([]domain.Quote, 0, len(indices))
	for _, index := range indices {
		quote := domain.Quote{
			Symbol:      index.Code,
			Name:        index.Name,
			Price:       index.Price,
			Change:      index.Change,
			ChangePct:   index.ChangePct,
			DataQuality: index.DataQuality,
		}
		if quote.Source == "" {
			quote.Source = source
		}
		quotes = append(quotes, quote)
	}
	return aggregateQuoteQuality(quotes, len(indices), source, now, staleAfter)
}

func analysisDataQuality(kline KlineResult, bars []domain.Bar, quote domain.Quote, complete bool, now time.Time, staleAfter time.Duration) domain.DataQuality {
	sampleCompleteness := math.Min(float64(len(bars))/60*100, 100)
	source := kline.Source
	asOf := latestCompletedBarAsOf(bars)
	receivedAt := kline.ReceivedAt
	completeness := sampleCompleteness
	reason := ""
	if !complete {
		reason = "K 线样本不足 60 日"
	}
	if quote.Price != nil {
		source += " + " + quote.Source
		asOf = quote.AsOf
		receivedAt = quote.ReceivedAt
		completeness = math.Round((sampleCompleteness+quoteCompleteness(quote))/2*10) / 10
		if quote.Stale {
			reason = quote.QualityReason
		}
	}
	if receivedAt.IsZero() {
		receivedAt = now
	}
	quality := dataQuality(source, asOf, receivedAt, now, staleAfter, completeness)
	if !complete || quote.Stale {
		quality.Stale = true
		if quality.QualityReason != "" {
			reason = quality.QualityReason
		}
		quality.QualityReason = reason
	}
	return quality
}

func completedDailyBars(bars []domain.Bar, now time.Time) []domain.Bar {
	if len(bars) == 0 {
		return bars
	}
	local := now.In(shanghaiLocation)
	last := bars[len(bars)-1]
	if last.Date != local.Format("2006-01-02") {
		return bars
	}
	closeAt := time.Date(local.Year(), local.Month(), local.Day(), 15, 5, 0, 0, shanghaiLocation)
	if local.Before(closeAt) {
		out := make([]domain.Bar, len(bars)-1)
		copy(out, bars[:len(bars)-1])
		return out
	}
	return bars
}

func latestCompletedBarAsOf(bars []domain.Bar) time.Time {
	if len(bars) == 0 {
		return time.Time{}
	}
	last := bars[len(bars)-1]
	date, err := time.ParseInLocation("2006-01-02", last.Date, shanghaiLocation)
	if err != nil {
		return time.Time{}
	}
	return date.Add(15 * time.Hour)
}
