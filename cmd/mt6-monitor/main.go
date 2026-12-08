package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/mygaga2024/market-trace-v6/internal/config"
	"github.com/mygaga2024/market-trace-v6/internal/market"
	"github.com/mygaga2024/market-trace-v6/internal/monitor"
	"github.com/mygaga2024/market-trace-v6/internal/store"
)

var symbolPattern = regexp.MustCompile(`^\d{6}$`)

func main() {
	symbol := flag.String("symbol", "600590", "6 位 A 股代码")
	lookback := flag.Duration("lookback", 72*time.Hour, "资讯回看时间窗")
	asJSON := flag.Bool("json", false, "输出 JSON")
	marketHoursOnly := flag.Bool("market-hours-only", true, "仅在中国 A 股交易时段输出决策")
	flag.Parse()

	if !symbolPattern.MatchString(*symbol) {
		fmt.Fprintln(os.Stderr, "股票代码必须是 6 位数字")
		os.Exit(2)
	}
	output, err := run(*symbol, *lookback, *asJSON, *marketHoursOnly)
	if err != nil {
		fmt.Fprintln(os.Stderr, "监控失败:", err)
		os.Exit(1)
	}
	fmt.Println(output)
}

func run(symbol string, lookback time.Duration, asJSON, marketHoursOnly bool) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	now := time.Now().In(shanghaiLocation())
	if marketHoursOnly && !isTradingSession(now) {
		return "NOOP", nil
	}
	tempDir, err := os.MkdirTemp("", "mt6-monitor-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tempDir)

	state, err := store.Open(filepath.Join(tempDir, "state.json"))
	if err != nil {
		return "", err
	}
	httpClient := &http.Client{Timeout: 10 * time.Second}
	eastmoney := market.NewEastmoneyProvider(httpClient)
	var tushare market.KlineProvider
	var tushareProvider *market.TushareProvider
	if token := config.ResolveTushareToken(); token != "" {
		provider := market.NewTushareProvider(httpClient, token)
		tushareProvider = provider
		tushare = provider
		if marketHoursOnly {
			if tradingDay, calendarErr := provider.TradingDay(ctx, now); calendarErr == nil && !tradingDay {
				return "NOOP", nil
			}
		}
	}
	if tushareProvider != nil {
		if name, nameErr := tushareProvider.StockName(ctx, symbol); nameErr == nil && name != "" {
			if _, addErr := state.AddStock(symbol, name, "30 分钟监控"); addErr != nil && !errors.Is(addErr, store.ErrExists) {
				return "", addErr
			}
		}
	}
	marketService := market.NewServiceWithOptions(eastmoney, state, market.ServiceOptions{
		StaleAfter:   3 * time.Minute,
		PrimaryKline: tushare,
	})
	evaluator := monitor.NewEvaluator(marketService, monitor.NewEastmoneyNewsProvider(httpClient))
	decision, err := evaluator.Evaluate(ctx, symbol, lookback)
	if err != nil {
		return "", err
	}
	if asJSON {
		raw, err := json.MarshalIndent(decision, "", "  ")
		if err != nil {
			return "", err
		}
		return string(raw), nil
	}
	return monitor.FormatDecision(decision), nil
}

func isTradingSession(now time.Time) bool {
	local := now.In(shanghaiLocation())
	if local.Weekday() == time.Saturday || local.Weekday() == time.Sunday {
		return false
	}
	minutes := local.Hour()*60 + local.Minute()
	return (minutes >= 9*60+30 && minutes <= 11*60+30) ||
		(minutes >= 13*60 && minutes <= 15*60)
}

func shanghaiLocation() *time.Location {
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.FixedZone("CST", 8*60*60)
	}
	return location
}
