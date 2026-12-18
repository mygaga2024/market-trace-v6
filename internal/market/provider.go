package market

import (
	"context"
	"time"

	"github.com/mygaga2024/market-trace-v6/internal/domain"
)

type Provider interface {
	Name() string
	Quotes(ctx context.Context, symbols []string) ([]domain.Quote, error)
	Indices(ctx context.Context) ([]domain.IndexQuote, error)
	Breadth(ctx context.Context) (domain.MarketBreadth, error)
	KlineProvider
}

type KlineProvider interface {
	Kline(ctx context.Context, symbol string, limit int) (KlineResult, error)
}

type KlineResult struct {
	Bars       []domain.Bar
	Source     string
	Adjustment string
	ReceivedAt time.Time
}

type snapshotCache struct {
	quotes    []domain.Quote
	indices   []domain.IndexQuote
	fetchedAt time.Time
	err       error
}

func movingAverage(values []float64, period int) (float64, bool) {
	if period <= 0 || len(values) < period {
		return 0, false
	}
	var sum float64
	for _, value := range values[len(values)-period:] {
		sum += value
	}
	return sum / float64(period), true
}
