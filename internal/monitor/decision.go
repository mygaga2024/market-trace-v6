package monitor

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/mygaga2024/market-trace-v6/internal/domain"
)

type AnalysisSource interface {
	Analyze(ctx context.Context, symbol string) (domain.Analysis, error)
}

type Decision struct {
	Symbol              string             `json:"symbol"`
	Name                string             `json:"name"`
	GeneratedAt         time.Time          `json:"generated_at"`
	Signal              string             `json:"signal"`
	SignalLabel         string             `json:"signal_label"`
	TechnicalAction     string             `json:"technical_action"`
	TechnicalScore      int                `json:"technical_score"`
	TechnicalConfidence float64            `json:"technical_confidence"`
	Confidence          float64            `json:"confidence"`
	Price               *float64           `json:"price"`
	ChangePct           *float64           `json:"change_pct"`
	Risk                string             `json:"risk"`
	TechnicalSummary    string             `json:"technical_summary"`
	Support             *float64           `json:"support"`
	Resistance          *float64           `json:"resistance"`
	NewsBias            string             `json:"news_bias"`
	NewsScore           int                `json:"news_score"`
	NewsSummary         string             `json:"news_summary"`
	MajorEvent          string             `json:"major_event,omitempty"`
	Reasons             []string           `json:"reasons"`
	Items               []NewsItem         `json:"items"`
	DataQuality         domain.DataQuality `json:"data_quality"`
	NewsQuality         domain.DataQuality `json:"news_quality"`
}

type Evaluator struct {
	analysis AnalysisSource
	news     NewsProvider
	now      func() time.Time
}

func NewEvaluator(analysis AnalysisSource, news NewsProvider) *Evaluator {
	return &Evaluator{analysis: analysis, news: news, now: time.Now}
}

func (e *Evaluator) Evaluate(ctx context.Context, symbol string, lookback time.Duration) (Decision, error) {
	technical, err := e.analysis.Analyze(ctx, symbol)
	if err != nil {
		return Decision{}, err
	}
	digest, newsErr := e.news.Fetch(ctx, symbol, lookback)
	decision := Decision{
		Symbol:              technical.Symbol,
		Name:                technical.Name,
		GeneratedAt:         e.now().In(monitorLocation),
		Signal:              technical.Action,
		TechnicalAction:     technical.Action,
		TechnicalScore:      technical.Score,
		TechnicalConfidence: technical.Confidence,
		Confidence:          technical.Confidence,
		Price:               technical.Price,
		ChangePct:           technical.ChangePct,
		Risk:                technical.Risk,
		TechnicalSummary:    technical.Summary,
		Support:             technical.Indicators.Support,
		Resistance:          technical.Indicators.Resistance,
		Reasons:             []string{technical.Summary},
		DataQuality:         technical.DataQuality,
	}
	if newsErr != nil {
		decision.Signal = "HOLD"
		decision.Confidence = 0
		decision.NewsBias = "unavailable"
		decision.NewsSummary = "资讯源不可用，按数据不足处理，不生成买卖信号。"
		decision.Reasons = append(decision.Reasons, decision.NewsSummary)
		return decision, nil
	}

	decision.Items = digest.Items
	if len(decision.Items) > 8 {
		decision.Items = decision.Items[:8]
	}
	decision.NewsQuality = digest.DataQuality
	score, majorEvent := newsScore(digest.Items)
	decision.NewsScore = score
	decision.MajorEvent = majorEvent
	switch {
	case score <= -4:
		decision.NewsBias = "negative"
	case score >= 4:
		decision.NewsBias = "positive"
	default:
		decision.NewsBias = "neutral"
	}
	decision.NewsSummary = summarizeNews(digest, score)
	decision.Reasons = append(decision.Reasons, decision.NewsSummary)

	switch {
	case majorEvent != "":
		decision.Signal = "SELL"
		decision.Confidence = maxFloat(decision.TechnicalConfidence, 0.8)
		decision.Risk = "高"
		decision.Reasons = append(decision.Reasons, "重大负面事件触发风险否决："+majorEvent)
	case decision.TechnicalAction == "BUY" && score < 0:
		decision.Signal = "HOLD"
		decision.Confidence = minFloat(decision.TechnicalConfidence, 0.55)
		decision.Reasons = append(decision.Reasons, "技术面偏多，但近期资讯偏空，买入信号降级为观望。")
	case decision.TechnicalAction == "SELL" && score > 0:
		decision.Signal = "HOLD"
		decision.Confidence = minFloat(decision.TechnicalConfidence, 0.55)
		decision.Reasons = append(decision.Reasons, "技术面偏空，但近期资讯偏多，卖出信号降级为观望。")
	case decision.Signal == "BUY" && score > 0:
		decision.Confidence = minFloat(decision.Confidence+0.03, 0.92)
		decision.Reasons = append(decision.Reasons, "技术与资讯方向一致，买入置信度小幅上调。")
	case decision.Signal == "SELL" && score < 0:
		decision.Confidence = minFloat(decision.Confidence+0.03, 0.92)
		decision.Reasons = append(decision.Reasons, "技术与资讯方向一致，卖出/减仓置信度小幅上调。")
	}
	decision.SignalLabel = signalLabel(decision.Signal)
	return decision, nil
}

func newsScore(items []NewsItem) (int, string) {
	score := 0
	major := ""
	for _, item := range items {
		switch item.Impact {
		case "positive":
			if item.Severity == "medium" {
				score += 2
			} else {
				score++
			}
		case "negative":
			if item.Severity == "high" {
				score -= 4
				if major == "" {
					major = item.Title
				}
			} else if item.Severity == "medium" {
				score -= 2
			} else {
				score--
			}
		}
	}
	if score < -8 {
		score = -8
	}
	if score > 8 {
		score = 8
	}
	return score, major
}

func summarizeNews(digest NewsDigest, score int) string {
	if len(digest.Items) == 0 {
		return "资讯时间窗内无新增实质消息，资讯影响中性。"
	}
	bias := "中性"
	if score <= -4 {
		bias = "偏空"
	} else if score >= 4 {
		bias = "偏多"
	}
	latest := digest.Items[0]
	status := "完整"
	if digest.Degraded {
		status = "降级"
	}
	return fmt.Sprintf("时间窗内 %d 条资讯，综合%s；最新：%s（%s，%s）。",
		len(digest.Items), bias, latest.Title, latest.Category, status)
}

func signalLabel(signal string) string {
	switch signal {
	case "BUY":
		return "买入"
	case "SELL":
		return "卖出/减仓"
	default:
		return "观望，不买入也不卖出"
	}
}

func minFloat(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

func maxFloat(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func FormatDecision(decision Decision) string {
	var builder strings.Builder
	builder.WriteString(fmt.Sprintf("%s %s｜%s\n", decision.Symbol, decision.Name, decision.GeneratedAt.Format("2006-01-02 15:04")))
	builder.WriteString(fmt.Sprintf("明确信号：%s（%s，置信度 %.0f%%）\n", decision.Signal, decision.SignalLabel, decision.Confidence*100))
	if decision.Price != nil {
		builder.WriteString(fmt.Sprintf("最新价：%.2f", *decision.Price))
		if decision.ChangePct != nil {
			builder.WriteString(fmt.Sprintf("（%+.2f%%）", *decision.ChangePct))
		}
		builder.WriteString("\n")
	}
	builder.WriteString(fmt.Sprintf("技术面：%s，评分 %d，风险 %s\n", decision.TechnicalAction, decision.TechnicalScore, decision.Risk))
	quality := "完整"
	if decision.DataQuality.Stale {
		quality = "陈旧/降级"
	}
	builder.WriteString(fmt.Sprintf("数据状态：%s，行情时间 %s\n", quality, decision.DataQuality.AsOf.In(monitorLocation).Format("01-02 15:04")))
	if decision.Support != nil || decision.Resistance != nil {
		builder.WriteString("关键位：")
		if decision.Support != nil {
			builder.WriteString(fmt.Sprintf("支撑 %.2f", *decision.Support))
		}
		if decision.Resistance != nil {
			if decision.Support != nil {
				builder.WriteString("｜")
			}
			builder.WriteString(fmt.Sprintf("压力 %.2f", *decision.Resistance))
		}
		builder.WriteString("\n")
	}
	builder.WriteString("资讯判断：")
	builder.WriteString(decision.NewsSummary)
	builder.WriteString("\n")
	if len(decision.Items) > 0 {
		builder.WriteString("最新资讯：\n")
		for _, item := range decision.Items[:minInt(3, len(decision.Items))] {
			builder.WriteString(fmt.Sprintf("- %s [%s/%s] %s\n", item.PublishedAt.In(monitorLocation).Format("01-02 15:04"), item.Category, impactLabel(item.Impact), item.Title))
		}
	}
	builder.WriteString("决策依据：")
	builder.WriteString(strings.Join(decision.Reasons, " "))
	return builder.String()
}

func impactLabel(impact string) string {
	switch impact {
	case "positive":
		return "偏多"
	case "negative":
		return "偏空"
	default:
		return "中性"
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
