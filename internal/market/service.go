package market

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/mygaga2024/market-trace-v6/internal/domain"
	"github.com/mygaga2024/market-trace-v6/internal/store"
)

type Service struct {
	provider     Provider
	primaryKline KlineProvider
	store        *store.Store
	now          func() time.Time

	mu         sync.RWMutex
	quoteCache map[string]domain.Quote
	quoteAt    time.Time
	indexCache []domain.IndexQuote
	indexAt    time.Time
	breadth    domain.MarketBreadth
	breadthAt  time.Time
	klineCache map[string]cachedBars
	quoteTTL   time.Duration
	klineTTL   time.Duration
	staleAfter time.Duration

	healthMu          sync.RWMutex
	healthLastAttempt time.Time
	healthLastSuccess time.Time
	healthLastError   string
	healthLatencyMS   int64
	healthQuality     domain.DataQuality
	klineLastAttempt  time.Time
	klineLastSuccess  time.Time
	klineLastSource   string
	klineLastError    string
}

type cachedBars struct {
	result KlineResult
	at     time.Time
}

func NewService(provider Provider, state *store.Store) *Service {
	return NewServiceWithOptions(provider, state, ServiceOptions{})
}

type ServiceOptions struct {
	QuoteTTL     time.Duration
	KlineTTL     time.Duration
	StaleAfter   time.Duration
	PrimaryKline KlineProvider
	Now          func() time.Time
}

func NewServiceWithOptions(provider Provider, state *store.Store, options ServiceOptions) *Service {
	if options.QuoteTTL <= 0 {
		options.QuoteTTL = defaultQuoteTTL
	}
	if options.KlineTTL <= 0 {
		options.KlineTTL = defaultKlineTTL
	}
	if options.StaleAfter <= 0 {
		options.StaleAfter = defaultStaleAfter
	}
	if options.Now == nil {
		options.Now = nowInShanghai
	}
	return &Service{
		provider:     provider,
		primaryKline: options.PrimaryKline,
		store:        state,
		now:          options.Now,
		quoteCache:   make(map[string]domain.Quote),
		klineCache:   make(map[string]cachedBars),
		quoteTTL:     options.QuoteTTL,
		klineTTL:     options.KlineTTL,
		staleAfter:   options.StaleAfter,
	}
}

func (s *Service) Dashboard(ctx context.Context) domain.Dashboard {
	now := s.now()
	watchlist := s.store.Watchlist()
	symbols := make([]string, 0, len(watchlist))
	for _, item := range watchlist {
		symbols = append(symbols, item.Symbol)
	}

	quotes, quoteSource, quoteErr := s.quotes(ctx, symbols)
	indices, indexErr := s.indices(ctx)
	breadth, _ := s.marketBreadth(ctx)
	marketQuality := aggregateQuoteQuality(quotes, len(symbols), quoteSource, now, s.staleAfter)

	quoteBySymbol := make(map[string]domain.Quote, len(quotes))
	for _, quote := range quotes {
		quoteBySymbol[quote.Symbol] = quote
	}

	stocks := make([]domain.StockView, 0, len(watchlist))
	positive, negative := 0, 0
	var scoreSum float64
	scoreCount := 0
	for _, item := range watchlist {
		quote := quoteBySymbol[item.Symbol]
		if quote.Symbol == "" {
			quote.Symbol = item.Symbol
		}
		if quote.Name == "" {
			quote.Name = item.Name
		}
		if quote.Price == nil && quote.Source == "" {
			quote.DataQuality = dataQuality(quoteSource, time.Time{}, now, now, s.staleAfter, 0)
		}
		if quote.ChangePct != nil && !quote.Stale {
			if *quote.ChangePct > 0 {
				positive++
			} else if *quote.ChangePct < 0 {
				negative++
			}
		}

		view := domain.StockView{
			Symbol:      item.Symbol,
			Name:        item.Name,
			Notes:       item.Notes,
			AddedAt:     item.AddedAt,
			Price:       quote.Price,
			PrevClose:   quote.PrevClose,
			Open:        quote.Open,
			High:        quote.High,
			Low:         quote.Low,
			Change:      quote.Change,
			ChangePct:   quote.ChangePct,
			Volume:      quote.Volume,
			Amount:      quote.Amount,
			UpdatedAt:   quote.UpdatedAt,
			Action:      "待分析",
			Risk:        "未评估",
			DataQuality: quote.DataQuality,
		}
		if decision, ok := s.store.LatestDecision(item.Symbol); ok {
			score := decision.Score
			view.Score = &score
			view.Action = decision.Action
			view.Risk = decision.Risk
			view.LastSummary = decision.Summary
			scoreSum += float64(decision.Score)
			scoreCount++
		}
		stocks = append(stocks, view)
	}

	risk := summarizeRisk(stocks, indices)
	decisions := s.store.Decisions()
	if len(decisions) > 12 {
		decisions = decisions[:12]
	}

	overview := domain.Overview{
		WatchCount:    len(watchlist),
		PositiveCount: positive,
		NegativeCount: negative,
		DecisionCount: len(s.store.Decisions()),
		RiskLevel:     risk.Level,
		DataSource:    quoteSource,
		LastRefresh:   now,
		LiveMarket:    quoteErr == nil && quoteSource != "unavailable" && !marketQuality.Stale,
		DataQuality:   marketQuality,
	}
	if scoreCount > 0 {
		avg := math.Round(scoreSum/float64(scoreCount)*10) / 10
		overview.AverageScore = &avg
	}

	healthLatency, healthLastSuccess, healthError := s.healthSnapshot()
	agents := []domain.AgentStatus{
		{Key: "market", Name: "行情", Role: s.provider.Name(), Status: "running", Detail: "实时指数与自选股行情"},
		{Key: "quant", Name: "量化", Role: "Indicator engine", Status: "running", Detail: "MA / MACD / RSI / KDJ / ATR"},
		{Key: "risk", Name: "风控", Role: "Guardrails", Status: "running", Detail: "仓位、止损与置信度约束"},
		{Key: "memory", Name: "记忆", Role: "Decision journal", Status: "running", Detail: "决策与审计记录已持久化"},
		{Key: "api", Name: "接口", Role: "Go net/http", Status: "running", Detail: "嵌入式 Web 控制台与 JSON API"},
	}
	if quoteErr != nil {
		agents[0].Status = "degraded"
		agents[0].Detail = "行情源暂不可用：" + quoteErr.Error()
	} else if marketQuality.Stale {
		agents[0].Status = "degraded"
		agents[0].Detail = marketQuality.QualityReason
	}
	if indexErr != nil {
		agents[0].Status = "degraded"
		agents[0].Detail = "指数行情暂不可用：" + indexErr.Error()
	} else if healthError != "" {
		agents[0].Status = "degraded"
		agents[0].Detail = healthError
	}
	agents[0].LatencyMS = healthLatency
	if !healthLastSuccess.IsZero() {
		agents[0].Detail += "；最近成功 " + healthLastSuccess.Format("15:04:05")
	}

	return domain.Dashboard{
		Overview:      overview,
		Risk:          risk,
		Indices:       indices,
		MarketBreadth: breadth,
		Stocks:        stocks,
		Decisions:     decisions,
		Audits:        s.store.Audits(30),
		Agents:        agents,
		Settings:      s.store.Settings(),
		Strategies:    s.store.Strategies(),
		MarketContext: marketContext(stocks, marketQuality, risk),
		GeneratedAt:   now,
	}
}

func (s *Service) Analyze(ctx context.Context, symbol string) (domain.Analysis, error) {
	symbol = normalizeSymbol(symbol)
	if symbol == "" {
		return domain.Analysis{}, errors.New("请提供 6 位股票代码")
	}
	now := s.now()
	klineData, err := s.kline(ctx, symbol, 140)
	if err != nil {
		return domain.Analysis{}, err
	}
	bars := completedDailyBars(klineData.Bars, now)
	result := analyzeBars(bars, s.store.EnabledStrategies())

	name := ""
	for _, item := range s.store.Watchlist() {
		if item.Symbol == symbol {
			name = item.Name
			break
		}
	}
	if name == "" {
		name = symbol
	}

	var price, changePct *float64
	var quote domain.Quote
	quotes, _, quoteErr := s.quotes(ctx, []string{symbol})
	if quoteErr == nil && len(quotes) > 0 {
		quote = quotes[0]
		price = quotes[0].Price
		changePct = quotes[0].ChangePct
		if quotes[0].Name != "" {
			name = quotes[0].Name
		}
	}
	if price == nil {
		if len(bars) > 0 {
			value := bars[len(bars)-1].Close
			price = &value
			if len(bars) >= 2 && bars[len(bars)-2].Close != 0 {
				change := math.Round((bars[len(bars)-1].Close-bars[len(bars)-2].Close)/bars[len(bars)-2].Close*10000) / 100
				changePct = &change
			}
		}
	}

	quality := analysisDataQuality(klineData, bars, quote, result.Complete, now, s.staleAfter)
	if quality.Stale || !result.Complete {
		result.Action = "HOLD"
		result.Confidence = 0
		result.Risk = "未知"
		if quality.QualityReason != "" {
			result.Summary = quality.QualityReason + "，暂不生成买卖方向。"
		} else {
			result.Summary = "K 线样本不足 60 日，暂不生成买卖方向。"
		}
	}

	chartBars := bars
	if len(chartBars) > 80 {
		chartBars = chartBars[len(chartBars)-80:]
	}
	analysis := domain.Analysis{
		Symbol:       symbol,
		Name:         name,
		Price:        price,
		ChangePct:    changePct,
		Score:        result.Score,
		Action:       result.Action,
		Confidence:   result.Confidence,
		Risk:         result.Risk,
		Summary:      result.Summary,
		Indicators:   result.Indicators,
		Signals:      result.Signals,
		Bars:         chartBars,
		DataComplete: result.Complete,
		DataSource:   klineData.Source,
		PriceSource:  quote.Source,
		Adjustment:   klineData.Adjustment,
		RuleVersion:  "go-technical-2026.12-phase0",
		GeneratedAt:  now,
		DataQuality:  quality,
	}
	if err := s.store.RecordAnalysis(analysis); err != nil {
		return domain.Analysis{}, fmt.Errorf("保存决策失败: %w", err)
	}
	return analysis, nil
}

func (s *Service) Quote(ctx context.Context, symbol string) (domain.Quote, error) {
	symbol = normalizeSymbol(symbol)
	if symbol == "" {
		return domain.Quote{}, errors.New("请提供 6 位股票代码")
	}
	quotes, _, err := s.quotes(ctx, []string{symbol})
	if err != nil {
		return domain.Quote{}, err
	}
	if len(quotes) == 0 || quotes[0].Price == nil {
		return domain.Quote{}, fmt.Errorf("股票 %s 暂无可用实时价格", symbol)
	}
	return quotes[0], nil
}

func (s *Service) Health(ctx context.Context) map[string]any {
	start := s.now()
	attemptAt := start
	indices, err := s.provider.Indices(ctx)
	latency := s.now().Sub(start).Milliseconds()
	quality := domain.DataQuality{Source: s.provider.Name(), ReceivedAt: attemptAt}
	if err == nil {
		quality = aggregateIndexQuality(indices, s.provider.Name(), attemptAt, s.staleAfter)
	} else {
		quality.Stale = true
		quality.QualityReason = "指数行情源不可用"
	}
	status := "ok"
	if err != nil || quality.Stale || quality.CompletenessPct <= 0 {
		status = "degraded"
	}

	s.healthMu.Lock()
	s.healthLastAttempt = attemptAt
	s.healthLatencyMS = latency
	s.healthQuality = quality
	if err != nil {
		s.healthLastError = err.Error()
	} else if quality.Stale {
		s.healthLastError = quality.QualityReason
	} else {
		s.healthLastSuccess = s.now()
		s.healthLastError = ""
	}
	lastSuccess := s.healthLastSuccess
	s.healthMu.Unlock()

	var lastSuccessValue any
	if !lastSuccess.IsZero() {
		lastSuccessValue = lastSuccess
	}
	var asOfValue any
	if !quality.AsOf.IsZero() {
		asOfValue = quality.AsOf
	}
	s.healthMu.RLock()
	klineLastAttempt := s.klineLastAttempt
	klineLastSuccess := s.klineLastSuccess
	klineLastSource := s.klineLastSource
	klineLastError := s.klineLastError
	s.healthMu.RUnlock()
	var klineAttemptValue any
	if !klineLastAttempt.IsZero() {
		klineAttemptValue = klineLastAttempt
	}
	var klineSuccessValue any
	if !klineLastSuccess.IsZero() {
		klineSuccessValue = klineLastSuccess
	}
	return map[string]any{
		"status":                     status,
		"service":                    "market-trace-go",
		"version":                    "2.6.1",
		"time":                       s.now(),
		"market_source":              s.provider.Name(),
		"market_latency_ms":          latency,
		"market_last_success_at":     lastSuccessValue,
		"market_data_as_of":          asOfValue,
		"market_data_received_at":    quality.ReceivedAt,
		"market_data_delay_ms":       quality.DelayMS,
		"market_completeness_pct":    quality.CompletenessPct,
		"market_stale":               quality.Stale,
		"market_quality_reason":      quality.QualityReason,
		"market_stale_after_seconds": int64(s.staleAfter.Seconds()),
		"kline_primary_configured":   s.primaryKline != nil,
		"kline_last_attempt_at":      klineAttemptValue,
		"kline_last_success_at":      klineSuccessValue,
		"kline_last_source":          klineLastSource,
		"kline_last_error":           klineLastError,
		"error":                      errorString(err),
	}
}

func (s *Service) quotes(ctx context.Context, symbols []string) ([]domain.Quote, string, error) {
	if len(symbols) == 0 {
		return []domain.Quote{}, s.provider.Name(), nil
	}
	now := s.now()
	s.mu.RLock()
	cacheReady := now.Sub(s.quoteAt) < s.quoteTTL && len(s.quoteCache) > 0
	if cacheReady {
		for _, symbol := range symbols {
			if _, ok := s.quoteCache[symbol]; !ok {
				cacheReady = false
				break
			}
		}
	}
	if cacheReady {
		out := s.copyCachedQuotes(symbols)
		s.mu.RUnlock()
		return out, quoteSourceFrom(out, s.provider.Name()), nil
	}
	s.mu.RUnlock()

	quotes, err := s.provider.Quotes(ctx, symbols)
	if err != nil {
		s.mu.RLock()
		defer s.mu.RUnlock()
		if len(s.quoteCache) > 0 {
			out := make([]domain.Quote, 0, len(symbols))
			for _, symbol := range symbols {
				quote, ok := s.quoteCache[symbol]
				if !ok {
					quote = domain.Quote{
						Symbol: symbol,
						DataQuality: domain.DataQuality{
							Source:     "stale-cache",
							ReceivedAt: now,
							Stale:      true,
						},
					}
				}
				quote.Source = "stale-cache"
				quote.Stale = true
				quote.QualityReason = "行情源请求失败，显示上一轮缓存"
				out = append(out, quote)
			}
			return out, "stale-cache", err
		}
		return nil, "unavailable", err
	}

	s.mu.Lock()
	s.quoteCache = make(map[string]domain.Quote, len(quotes))
	normalized := make([]domain.Quote, 0, len(quotes))
	for _, quote := range quotes {
		if quote.Source == "" {
			quote.Source = s.provider.Name()
		}
		if quote.ReceivedAt.IsZero() {
			quote.ReceivedAt = now
		}
		if quote.AsOf.IsZero() {
			quote.AsOf = quote.ReceivedAt
		}
		quote = refreshQuoteQuality(quote, s.staleAfter, now)
		s.quoteCache[quote.Symbol] = quote
		normalized = append(normalized, quote)
	}
	s.quoteAt = now
	s.mu.Unlock()
	return normalized, quoteSourceFrom(normalized, s.provider.Name()), nil
}

func (s *Service) copyCachedQuotes(symbols []string) []domain.Quote {
	out := make([]domain.Quote, 0, len(symbols))
	for _, symbol := range symbols {
		quote, ok := s.quoteCache[symbol]
		if !ok {
			quote = domain.Quote{
				Symbol:      symbol,
				DataQuality: dataQuality(s.provider.Name(), time.Time{}, s.now(), s.now(), s.staleAfter, 0),
			}
		}
		out = append(out, refreshQuoteQuality(quote, s.staleAfter, s.now()))
	}
	return out
}

func quoteSourceFrom(quotes []domain.Quote, fallback string) string {
	seen := make(map[string]bool)
	sources := make([]string, 0, 2)
	for _, quote := range quotes {
		if quote.Price == nil || quote.Source == "" || seen[quote.Source] {
			continue
		}
		seen[quote.Source] = true
		sources = append(sources, quote.Source)
	}
	if len(sources) == 0 {
		return fallback
	}
	if len(sources) == 1 {
		return sources[0]
	}
	return "mixed-market"
}

func (s *Service) indices(ctx context.Context) ([]domain.IndexQuote, error) {
	now := s.now()
	s.mu.RLock()
	if now.Sub(s.indexAt) < s.quoteTTL && len(s.indexCache) > 0 {
		out := make([]domain.IndexQuote, len(s.indexCache))
		copy(out, s.indexCache)
		for i := range out {
			out[i] = refreshIndexQuality(out[i], s.staleAfter, now)
		}
		s.mu.RUnlock()
		return out, nil
	}
	s.mu.RUnlock()

	indices, err := s.provider.Indices(ctx)
	if err != nil {
		s.mu.RLock()
		defer s.mu.RUnlock()
		if len(s.indexCache) > 0 {
			out := make([]domain.IndexQuote, len(s.indexCache))
			copy(out, s.indexCache)
			for i := range out {
				out[i].Source = "stale-cache"
				out[i].Stale = true
				out[i].QualityReason = "指数行情请求失败，显示上一轮缓存"
				out[i] = refreshIndexQuality(out[i], s.staleAfter, now)
				out[i].Stale = true
				out[i].QualityReason = "指数行情请求失败，显示上一轮缓存"
			}
			return out, err
		}
		return []domain.IndexQuote{}, err
	}
	s.mu.Lock()
	normalized := make([]domain.IndexQuote, 0, len(indices))
	for _, index := range indices {
		if index.Source == "" {
			index.Source = s.provider.Name()
		}
		if index.ReceivedAt.IsZero() {
			index.ReceivedAt = now
		}
		if index.AsOf.IsZero() {
			index.AsOf = index.ReceivedAt
		}
		index = refreshIndexQuality(index, s.staleAfter, now)
		normalized = append(normalized, index)
	}
	s.indexCache = normalized
	s.indexAt = now
	s.mu.Unlock()
	return normalized, nil
}

func (s *Service) marketBreadth(ctx context.Context) (domain.MarketBreadth, error) {
	now := s.now()
	s.mu.RLock()
	if now.Sub(s.breadthAt) < s.quoteTTL && s.breadth.Total > 0 {
		out := refreshBreadthQuality(s.breadth, s.staleAfter, now)
		s.mu.RUnlock()
		return out, nil
	}
	s.mu.RUnlock()

	breadth, err := s.provider.Breadth(ctx)
	if err != nil {
		s.mu.RLock()
		defer s.mu.RUnlock()
		if s.breadth.Total > 0 {
			out := s.breadth
			out.Source = "stale-cache"
			out = refreshBreadthQuality(out, s.staleAfter, now)
			out.Stale = true
			out.QualityReason = "全市场涨跌家数请求失败，显示上一轮缓存"
			return out, err
		}
		return unavailableBreadth(s.provider.Name(), now), err
	}

	if breadth.Scope == "" {
		breadth.Scope = "all-a-shares"
	}
	if breadth.Source == "" {
		breadth.Source = s.provider.Name()
	}
	if breadth.ReceivedAt.IsZero() {
		breadth.ReceivedAt = now
	}
	if breadth.AsOf.IsZero() {
		breadth.AsOf = breadth.ReceivedAt
	}
	breadth = refreshBreadthQuality(breadth, s.staleAfter, now)

	s.mu.Lock()
	s.breadth = breadth
	s.breadthAt = now
	s.mu.Unlock()
	return breadth, nil
}

func (s *Service) kline(ctx context.Context, symbol string, limit int) (KlineResult, error) {
	now := s.now()
	s.mu.RLock()
	if cached, ok := s.klineCache[symbol]; ok && now.Sub(cached.at) < s.klineTTL {
		out := make([]domain.Bar, len(cached.result.Bars))
		copy(out, cached.result.Bars)
		s.mu.RUnlock()
		result := cached.result
		result.Bars = out
		return result, nil
	}
	s.mu.RUnlock()

	s.healthMu.Lock()
	s.klineLastAttempt = now
	s.healthMu.Unlock()

	primaryErr := error(nil)
	if s.primaryKline != nil {
		result, err := s.primaryKline.Kline(ctx, symbol, limit)
		if err == nil {
			s.recordKlineSuccess(result, now)
			return s.cacheKlineResult(symbol, result, now), nil
		}
		primaryErr = err
	}

	result, err := s.provider.Kline(ctx, symbol, limit)
	if err != nil {
		if primaryErr != nil {
			err = fmt.Errorf("主源失败: %v；降级源失败: %w", primaryErr, err)
		}
		s.recordKlineFailure(err)
		return KlineResult{}, err
	}
	if result.Source == "" {
		result.Source = s.provider.Name()
	}
	if result.ReceivedAt.IsZero() {
		result.ReceivedAt = now
	}
	if primaryErr != nil {
		s.recordKlineFallback(result, primaryErr, now)
	} else {
		s.recordKlineSuccess(result, now)
	}
	return s.cacheKlineResult(symbol, result, now), nil
}

func (s *Service) cacheKlineResult(symbol string, result KlineResult, now time.Time) KlineResult {
	s.mu.Lock()
	s.klineCache[symbol] = cachedBars{result: result, at: now}
	s.mu.Unlock()
	out := make([]domain.Bar, len(result.Bars))
	copy(out, result.Bars)
	result.Bars = out
	return result
}

func (s *Service) recordKlineSuccess(result KlineResult, now time.Time) {
	s.healthMu.Lock()
	defer s.healthMu.Unlock()
	s.klineLastSuccess = now
	s.klineLastSource = result.Source
	s.klineLastError = ""
}

func (s *Service) recordKlineFallback(result KlineResult, primaryErr error, now time.Time) {
	s.healthMu.Lock()
	defer s.healthMu.Unlock()
	s.klineLastSuccess = now
	s.klineLastSource = result.Source
	s.klineLastError = "主源已降级: " + primaryErr.Error()
}

func (s *Service) recordKlineFailure(err error) {
	s.healthMu.Lock()
	defer s.healthMu.Unlock()
	s.klineLastError = err.Error()
}

func summarizeRisk(stocks []domain.StockView, indices []domain.IndexQuote) domain.RiskSummary {
	summary := domain.RiskSummary{
		Label:           "数据不足",
		Level:           "unknown",
		HighRiskSymbols: []string{},
	}
	var changes []float64
	var indexChanges []float64
	for _, stock := range stocks {
		if stock.Stale {
			summary.StaleQuotes++
		}
		if stock.ChangePct == nil || stock.Stale {
			summary.MissingQuotes++
			continue
		}
		changes = append(changes, *stock.ChangePct)
		switch {
		case *stock.ChangePct > 0:
			summary.Up++
		case *stock.ChangePct < 0:
			summary.Down++
		default:
			summary.Flat++
		}
		if stock.Risk == "高" || stock.Risk == "中高" {
			summary.HighRiskSymbols = append(summary.HighRiskSymbols, stock.Symbol)
		}
	}
	for _, index := range indices {
		if index.ChangePct != nil && !index.Stale {
			indexChanges = append(indexChanges, *index.ChangePct)
		}
	}
	if len(changes) == 0 && len(indexChanges) == 0 {
		return summary
	}

	var breadth float64
	if len(changes) > 0 {
		positive := 0
		for _, change := range changes {
			if change > 0 {
				positive++
			}
		}
		breadth = float64(positive) / float64(len(changes))
		avg := math.Round(average(changes)*100) / 100
		summary.AverageChange = &avg
		ratio := math.Round(breadth*10000) / 100
		summary.PositiveRatio = &ratio
	} else {
		breadth = 0.5
	}
	indexMomentum := 0.5
	if len(indexChanges) > 0 {
		avgIndex := average(indexChanges)
		indexMomentum = clampFloat(0.5+avgIndex/6, 0, 1)
	}
	rai := math.Round((breadth*0.62+indexMomentum*0.38)*10000) / 100
	summary.RAI = &rai
	summary.Level = riskLevel(rai)
	switch {
	case rai >= 70:
		summary.Label = "积极"
	case rai >= 55:
		summary.Label = "偏多"
	case rai >= 45:
		summary.Label = "中性"
	case rai >= 30:
		summary.Label = "偏防守"
	default:
		summary.Label = "防守"
	}
	return summary
}

func marketContext(stocks []domain.StockView, quality domain.DataQuality, risk domain.RiskSummary) domain.MarketContext {
	context := domain.MarketContext{
		Scope:        "watchlist",
		Up:           risk.Up,
		Down:         risk.Down,
		MarketRegime: risk.Level,
		DataQuality:  quality,
	}
	var turnover float64
	withQuotes := risk.Up + risk.Down + risk.Flat
	for _, stock := range stocks {
		if !stock.Stale && stock.Amount != nil {
			turnover += *stock.Amount
		}
	}
	if turnover > 0 {
		context.Turnover = &turnover
	}
	if withQuotes > 0 {
		breadth := math.Round(float64(risk.Up)/float64(withQuotes)*10000) / 100
		context.BreadthRatio = &breadth
	}
	return context
}

func riskLevel(rai float64) string {
	switch {
	case rai >= 66:
		return "low"
	case rai >= 45:
		return "medium"
	default:
		return "high"
	}
}

func clampFloat(value, low, high float64) float64 {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}

func normalizeSymbol(symbol string) string {
	symbol = trimSpace(symbol)
	if len(symbol) == 8 {
		lower := symbol[:2]
		if lower == "sh" || lower == "sz" {
			symbol = symbol[2:]
		}
	}
	if len(symbol) != 6 {
		return ""
	}
	for _, r := range symbol {
		if r < '0' || r > '9' {
			return ""
		}
	}
	return symbol
}

func trimSpace(value string) string {
	start, end := 0, len(value)
	for start < end && (value[start] == ' ' || value[start] == '\t' || value[start] == '\n' || value[start] == '\r') {
		start++
	}
	for end > start && (value[end-1] == ' ' || value[end-1] == '\t' || value[end-1] == '\n' || value[end-1] == '\r') {
		end--
	}
	return value[start:end]
}

func (s *Service) healthSnapshot() (int64, time.Time, string) {
	s.healthMu.RLock()
	defer s.healthMu.RUnlock()
	return s.healthLatencyMS, s.healthLastSuccess, s.healthLastError
}

func errorString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
