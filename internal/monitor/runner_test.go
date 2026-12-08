package monitor

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type recordingNotifier struct {
	title   string
	content string
	err     error
}

func (n *recordingNotifier) Send(context.Context, string, string) error {
	return n.err
}

type captureNotifier struct {
	title   string
	content string
}

func (n *captureNotifier) Send(_ context.Context, title, content string) error {
	n.title, n.content = title, content
	return nil
}

type fakeCalendar struct {
	open bool
}

func (f fakeCalendar) TradingDay(context.Context, time.Time) (bool, error) {
	return f.open, nil
}

func TestRunnerPushesExplicitDecision(t *testing.T) {
	now := time.Date(2026, 12, 9, 10, 30, 0, 0, monitorLocation)
	evaluator := NewEvaluator(
		fakeAnalysis{analysis: baseAnalysis("BUY")},
		fakeNews{digest: NewsDigest{Items: []NewsItem{{
			ID: "news-1", Title: "公司签订重大订单", PublishedAt: now,
			Impact: "positive", Severity: "medium",
		}}}},
	)
	notifier := &captureNotifier{}
	runner := NewRunner(evaluator, notifier, fakeCalendar{open: true}, RunnerConfig{
		Symbol: "600590", Interval: 30 * time.Minute, Lookback: 72 * time.Hour, MarketHoursOnly: true,
	}, nil)
	runner.now = func() time.Time { return now }
	if err := runner.RunOnce(context.Background()); err != nil {
		t.Fatalf("RunOnce() error = %v", err)
	}
	if !strings.Contains(notifier.title, "600590 BUY") {
		t.Fatalf("title = %q", notifier.title)
	}
	if !strings.Contains(notifier.content, "明确信号：BUY") {
		t.Fatalf("content = %q", notifier.content)
	}
}

func TestRunnerSkipsLunch(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, monitorLocation)
	notifier := &captureNotifier{}
	runner := NewRunner(
		NewEvaluator(fakeAnalysis{analysis: baseAnalysis("BUY")}, fakeNews{}),
		notifier, fakeCalendar{open: true},
		RunnerConfig{Symbol: "600590", Interval: 30 * time.Minute, MarketHoursOnly: true}, nil,
	)
	runner.now = func() time.Time { return now }
	if err := runner.RunOnce(context.Background()); err != nil {
		t.Fatalf("RunOnce() error = %v", err)
	}
	if notifier.title != "" {
		t.Fatalf("unexpected notification = %q", notifier.title)
	}
}

func TestTradingSessionIncludesClosingMinute(t *testing.T) {
	now := time.Date(2026, 12, 9, 15, 0, 30, 0, monitorLocation)
	if !IsTradingSession(now) {
		t.Fatal("15:00 closing report should still run")
	}
	now = time.Date(2026, 12, 9, 15, 1, 0, 0, monitorLocation)
	if IsTradingSession(now) {
		t.Fatal("15:01 must be outside trading session")
	}
}

func TestNotifyClientPostsToConfiguredApp(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/notify/7" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer notify-token" {
			t.Error("authorization header mismatch")
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		if !strings.Contains(body["content"], "明确信号") {
			t.Errorf("content = %q", body["content"])
		}
		_, _ = w.Write([]byte(`{"code":0,"msg":"success"}`))
	}))
	defer server.Close()
	client := NewNotifyClient(server.Client(), server.URL, "7", "notify-token")
	if err := client.Send(context.Background(), "600590 HOLD", "明确信号：HOLD"); err != nil {
		t.Fatalf("Send() error = %v", err)
	}
}

func TestNextRunAlignsInterval(t *testing.T) {
	now := time.Date(2026, 12, 9, 10, 1, 0, 0, monitorLocation)
	next := nextRun(now, 30*time.Minute)
	want := time.Date(2026, 12, 9, 10, 30, 0, 0, monitorLocation)
	if !next.Equal(want) {
		t.Fatalf("nextRun() = %s, want %s", next, want)
	}
}

func TestRunnerReturnsNotifierFailure(t *testing.T) {
	now := time.Date(2026, 12, 9, 10, 30, 0, 0, monitorLocation)
	runner := NewRunner(
		NewEvaluator(fakeAnalysis{analysis: baseAnalysis("HOLD")}, fakeNews{}),
		&recordingNotifier{err: errors.New("notify offline")}, fakeCalendar{open: true},
		RunnerConfig{Symbol: "600590", Interval: 30 * time.Minute}, nil,
	)
	runner.now = func() time.Time { return now }
	if err := runner.RunOnce(context.Background()); err == nil {
		t.Fatal("RunOnce() error = nil")
	}
}
