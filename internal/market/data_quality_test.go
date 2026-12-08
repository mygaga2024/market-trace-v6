package market

import (
	"testing"
	"time"

	"github.com/mygaga2024/market-trace-v6/internal/domain"
)

func TestDataQualityMarksDelayOnlyDuringContinuousTrading(t *testing.T) {
	tradingNow := time.Date(2026, 12, 8, 10, 0, 0, 0, shanghaiLocation)
	receivedAt := tradingNow
	asOf := tradingNow.Add(-5 * time.Minute)

	quality := dataQuality("test-live", asOf, receivedAt, tradingNow, 3*time.Minute, 100)
	if !quality.Stale {
		t.Fatal("stale = false during continuous trading")
	}
	if quality.DelayMS != (5 * time.Minute).Milliseconds() {
		t.Fatalf("delay_ms = %d", quality.DelayMS)
	}

	afterClose := time.Date(2026, 12, 8, 16, 0, 0, 0, shanghaiLocation)
	quality = dataQuality("test-live", asOf, receivedAt, afterClose, 3*time.Minute, 100)
	if quality.Stale {
		t.Fatal("last completed quote should not be stale outside continuous trading")
	}
}

func TestCompletedDailyBarsExcludeUnclosedCurrentBar(t *testing.T) {
	now := time.Date(2026, 12, 8, 10, 30, 0, 0, shanghaiLocation)
	bars := []domain.Bar{
		{Date: "2026-12-07", Close: 100},
		{Date: "2026-12-08", Close: 101},
	}

	completed := completedDailyBars(bars, now)
	if len(completed) != 1 || completed[0].Date != "2026-12-07" {
		t.Fatalf("completed bars = %+v", completed)
	}

	afterClose := time.Date(2026, 12, 8, 15, 10, 0, 0, shanghaiLocation)
	completed = completedDailyBars(bars, afterClose)
	if len(completed) != 2 {
		t.Fatalf("after close bar count = %d, want 2", len(completed))
	}
}

func TestIncompleteAnalysisCannotProduceTradeDirection(t *testing.T) {
	now := time.Date(2026, 12, 8, 10, 30, 0, 0, shanghaiLocation)
	bars := make([]domain.Bar, 40)
	for i := range bars {
		price := 100 + float64(i)
		bars[i] = domain.Bar{Date: time.Date(2026, 1, 1, 0, 0, 0, 0, shanghaiLocation).AddDate(0, 0, i).Format("2006-01-02"), Close: price}
	}
	quote := domain.Quote{
		Symbol: "600590",
		Price:  floatPtr(141),
		DataQuality: domain.DataQuality{
			Source:     "test-live",
			AsOf:       now,
			ReceivedAt: now,
		},
	}
	result := analyzeBars(bars, map[string]bool{"ma_cross": true})
	quality := analysisDataQuality(KlineResult{
		Bars:       bars,
		Source:     "test-kline",
		ReceivedAt: now,
	}, completedDailyBars(bars, now), quote, result.Complete, now, 3*time.Minute)

	if quality.Stale != true {
		t.Fatal("incomplete analysis should be marked stale")
	}
	if result.Complete {
		t.Fatal("40 daily bars should not be complete")
	}
}
