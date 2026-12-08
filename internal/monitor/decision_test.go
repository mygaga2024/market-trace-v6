package monitor

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mygaga2024/market-trace-v6/internal/domain"
)

type fakeAnalysis struct {
	analysis domain.Analysis
	err      error
}

func (f fakeAnalysis) Analyze(context.Context, string) (domain.Analysis, error) {
	return f.analysis, f.err
}

type fakeNews struct {
	digest NewsDigest
	err    error
}

func (f fakeNews) Fetch(context.Context, string, time.Duration) (NewsDigest, error) {
	return f.digest, f.err
}

func baseAnalysis(action string) domain.Analysis {
	price := 6.55
	change := -1.2
	return domain.Analysis{
		Symbol:       "600590",
		Name:         "泰豪科技",
		Price:        &price,
		ChangePct:    &change,
		Score:        75,
		Action:       action,
		Confidence:   0.78,
		Risk:         "中",
		Summary:      "技术面测试摘要",
		DataComplete: true,
	}
}

func TestMajorNegativeNewsOverridesBuySignal(t *testing.T) {
	now := time.Now()
	digest := NewsDigest{
		Items: []NewsItem{{
			ID: "ann-1", Title: "公司收到立案调查通知书", PublishedAt: now,
			Category: "公告", Impact: "negative", Severity: "high",
		}},
		LatestAt: now,
	}
	evaluator := NewEvaluator(fakeAnalysis{analysis: baseAnalysis("BUY")}, fakeNews{digest: digest})
	evaluator.now = func() time.Time { return now }
	decision, err := evaluator.Evaluate(context.Background(), "600590", 72*time.Hour)
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if decision.Signal != "SELL" || decision.MajorEvent == "" {
		t.Fatalf("decision = %+v", decision)
	}
}

func TestNegativeNewsDowngradesTechnicalBuy(t *testing.T) {
	now := time.Now()
	digest := NewsDigest{Items: []NewsItem{{
		ID: "news-1", Title: "电力设备股资金流出", PublishedAt: now,
		Impact: "negative", Severity: "medium",
	}}}
	evaluator := NewEvaluator(fakeAnalysis{analysis: baseAnalysis("BUY")}, fakeNews{digest: digest})
	evaluator.now = func() time.Time { return now }
	decision, err := evaluator.Evaluate(context.Background(), "600590", 72*time.Hour)
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if decision.Signal != "HOLD" {
		t.Fatalf("signal = %s, want HOLD", decision.Signal)
	}
}

func TestPositiveNewsDowngradesTechnicalSell(t *testing.T) {
	now := time.Now()
	digest := NewsDigest{Items: []NewsItem{{
		ID: "news-2", Title: "公司签订重大订单", PublishedAt: now,
		Impact: "positive", Severity: "medium",
	}}}
	evaluator := NewEvaluator(fakeAnalysis{analysis: baseAnalysis("SELL")}, fakeNews{digest: digest})
	evaluator.now = func() time.Time { return now }
	decision, err := evaluator.Evaluate(context.Background(), "600590", 72*time.Hour)
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if decision.Signal != "HOLD" {
		t.Fatalf("signal = %s, want HOLD", decision.Signal)
	}
}

func TestNewsFailureForcesHold(t *testing.T) {
	evaluator := NewEvaluator(fakeAnalysis{analysis: baseAnalysis("BUY")}, fakeNews{err: errors.New("offline")})
	decision, err := evaluator.Evaluate(context.Background(), "600590", 72*time.Hour)
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if decision.Signal != "HOLD" || decision.Confidence != 0 || decision.NewsBias != "unavailable" {
		t.Fatalf("decision = %+v", decision)
	}
}

func TestFormatDecisionContainsExplicitSignalAndNews(t *testing.T) {
	decision := Decision{
		Symbol: "600590", Name: "泰豪科技", GeneratedAt: time.Now(), Signal: "HOLD",
		SignalLabel: "观望，不买入也不卖出", TechnicalAction: "BUY", TechnicalScore: 75,
		Risk: "中", NewsSummary: "资讯偏空", Reasons: []string{"技术偏多但资讯偏空"},
		Items: []NewsItem{{Title: "资金流出", Category: "资讯", Impact: "negative", PublishedAt: time.Now()}},
	}
	text := FormatDecision(decision)
	for _, want := range []string{"明确信号：HOLD", "观望，不买入也不卖出", "资讯判断", "资金流出"} {
		if !strings.Contains(text, want) {
			t.Fatalf("formatted decision missing %q:\n%s", want, text)
		}
	}
}
