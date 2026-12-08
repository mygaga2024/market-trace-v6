package monitor

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"
)

type TradingCalendar interface {
	TradingDay(ctx context.Context, date time.Time) (bool, error)
}

type RunnerConfig struct {
	Symbol          string
	Interval        time.Duration
	Lookback        time.Duration
	MarketHoursOnly bool
}

type Runner struct {
	evaluator *Evaluator
	notifier  Notifier
	calendar  TradingCalendar
	logger    *slog.Logger
	now       func() time.Time
	config    RunnerConfig
}

func NewRunner(evaluator *Evaluator, notifier Notifier, calendar TradingCalendar, cfg RunnerConfig, logger *slog.Logger) *Runner {
	if cfg.Interval < 5*time.Minute {
		cfg.Interval = 30 * time.Minute
	}
	if cfg.Lookback <= 0 {
		cfg.Lookback = 72 * time.Hour
	}
	if cfg.Symbol == "" {
		cfg.Symbol = "600590"
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Runner{
		evaluator: evaluator,
		notifier:  notifier,
		calendar:  calendar,
		logger:    logger,
		now:       time.Now,
		config:    cfg,
	}
}

func (r *Runner) Start(ctx context.Context) {
	for {
		now := r.now().In(monitorLocation)
		next := nextRun(now, r.config.Interval)
		timer := time.NewTimer(time.Until(next))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
			if err := r.RunOnce(ctx); err != nil {
				r.logger.Warn("600590 监控执行失败", "error", err)
				notifyCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
				_ = r.notifier.Send(notifyCtx, "600590 监控失败", err.Error())
				cancel()
			}
		}
	}
}

func (r *Runner) RunOnce(ctx context.Context) error {
	now := r.now().In(monitorLocation)
	if r.config.MarketHoursOnly && !IsTradingSession(now) {
		return nil
	}
	if r.calendar != nil {
		tradingDay, err := r.calendar.TradingDay(ctx, now)
		if err == nil && !tradingDay {
			return nil
		}
	}
	decision, err := r.evaluator.Evaluate(ctx, r.config.Symbol, r.config.Lookback)
	if err != nil {
		return err
	}
	content := FormatDecision(decision)
	title := fmt.Sprintf("%s %s %s", decision.Symbol, decision.Signal, now.Format("01-02 15:04"))
	notifyCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := r.notifier.Send(notifyCtx, title, content); err != nil {
		return err
	}
	r.logger.Info("600590 监控已推送", "signal", decision.Signal, "confidence", decision.Confidence)
	return nil
}

func nextRun(now time.Time, interval time.Duration) time.Time {
	if interval <= 0 {
		interval = 30 * time.Minute
	}
	truncated := now.Truncate(interval)
	next := truncated.Add(interval)
	if next.Sub(now) < time.Second {
		next = next.Add(interval)
	}
	return next
}

func IsTradingSession(now time.Time) bool {
	local := now.In(monitorLocation)
	if local.Weekday() == time.Saturday || local.Weekday() == time.Sunday {
		return false
	}
	minutes := local.Hour()*60 + local.Minute()
	return (minutes >= 9*60+30 && minutes <= 11*60+30) ||
		(minutes >= 13*60 && minutes <= 15*60)
}

func NotifyTitle(decision Decision, now time.Time) string {
	return strings.TrimSpace(fmt.Sprintf("%s %s %s", decision.Symbol, decision.Signal, now.In(monitorLocation).Format("01-02 15:04")))
}
