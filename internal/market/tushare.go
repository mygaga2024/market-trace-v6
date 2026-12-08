package market

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mygaga2024/market-trace-v6/internal/domain"
)

const tushareEndpoint = "https://api.tushare.pro"

type TushareProvider struct {
	client   *http.Client
	token    string
	endpoint string
}

func NewTushareProvider(client *http.Client, token string) *TushareProvider {
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}
	return &TushareProvider{
		client:   client,
		token:    strings.TrimSpace(token),
		endpoint: tushareEndpoint,
	}
}

func (p *TushareProvider) Configured() bool {
	return p != nil && p.token != ""
}

func (p *TushareProvider) Name() string {
	return "tushare-daily"
}

func (p *TushareProvider) Kline(ctx context.Context, symbol string, limit int) (KlineResult, error) {
	if !p.Configured() {
		return KlineResult{}, errors.New("Tushare Token 未配置")
	}
	if limit < 30 {
		limit = 30
	}
	if limit > 500 {
		limit = 500
	}
	tsCode := tushareCode(symbol)
	if tsCode == "" {
		return KlineResult{}, fmt.Errorf("无法识别股票代码 %s", symbol)
	}
	now := nowInShanghai()
	endDate := now.Format("20060102")
	startDate := now.AddDate(0, 0, -(limit*2 + 30)).Format("20060102")

	daily, err := p.fetchRows(ctx, "daily", map[string]any{
		"ts_code": tsCode, "start_date": startDate, "end_date": endDate,
	}, "ts_code,trade_date,open,high,low,close,pre_close,pct_chg,vol,amount")
	if err != nil {
		return KlineResult{}, err
	}
	bars, err := buildTushareContinuousBars(daily, limit)
	if err != nil {
		return KlineResult{}, err
	}
	return KlineResult{
		Bars:       bars,
		Source:     "tushare-daily",
		Adjustment: "return_continuous",
		ReceivedAt: now,
	}, nil
}

func (p *TushareProvider) TradingDay(ctx context.Context, date time.Time) (bool, error) {
	if !p.Configured() {
		return false, errors.New("Tushare Token 未配置")
	}
	day := date.In(shanghaiLocation).Format("20060102")
	rows, err := p.fetchRows(ctx, "trade_cal", map[string]any{
		"exchange": "SSE", "start_date": day, "end_date": day,
	}, "exchange,cal_date,is_open")
	if err != nil {
		return false, err
	}
	if len(rows) == 0 {
		return false, errors.New("Tushare 交易日历为空")
	}
	open, ok := recordFloat(rows[0], "is_open")
	if !ok {
		return false, errors.New("Tushare 交易日历缺少 is_open")
	}
	return open == 1, nil
}

func (p *TushareProvider) StockName(ctx context.Context, symbol string) (string, error) {
	if !p.Configured() {
		return "", errors.New("Tushare Token 未配置")
	}
	code := tushareCode(symbol)
	if code == "" {
		return "", fmt.Errorf("无法识别股票代码 %s", symbol)
	}
	rows, err := p.fetchRows(ctx, "stock_basic", map[string]any{
		"ts_code": code, "list_status": "L",
	}, "ts_code,symbol,name")
	if err != nil {
		return "", err
	}
	if len(rows) == 0 {
		return "", errors.New("Tushare 股票基础资料为空")
	}
	return strings.TrimSpace(recordString(rows[0], "name")), nil
}

func (p *TushareProvider) fetchRows(ctx context.Context, apiName string, params map[string]any, fields string) ([]map[string]any, error) {
	payload, err := json.Marshal(map[string]any{
		"api_name": apiName,
		"token":    p.token,
		"params":   params,
		"fields":   fields,
	})
	if err != nil {
		return nil, fmt.Errorf("构建 Tushare 请求失败: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("创建 Tushare 请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "MarketTrace/2.4")
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Tushare %s 请求失败: %w", apiName, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("读取 Tushare %s 响应失败: %w", apiName, err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Tushare %s 返回 HTTP %d", apiName, resp.StatusCode)
	}

	var body struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data *struct {
			Fields []string `json:"fields"`
			Items  [][]any  `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, fmt.Errorf("解析 Tushare %s 响应失败: %w", apiName, err)
	}
	if body.Code != 0 {
		return nil, fmt.Errorf("Tushare %s: %s", apiName, body.Msg)
	}
	if body.Data == nil {
		return nil, fmt.Errorf("Tushare %s 返回空数据", apiName)
	}
	rows := make([]map[string]any, 0, len(body.Data.Items))
	for _, item := range body.Data.Items {
		row := make(map[string]any, len(body.Data.Fields))
		for i, field := range body.Data.Fields {
			if i < len(item) {
				row[field] = item[i]
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func buildTushareContinuousBars(daily []map[string]any, limit int) ([]domain.Bar, error) {
	sort.Slice(daily, func(i, j int) bool {
		return recordString(daily[i], "trade_date") < recordString(daily[j], "trade_date")
	})
	if len(daily) < 2 {
		return nil, fmt.Errorf("Tushare 日线数据不足: %d", len(daily))
	}
	normalizedClose := make([]float64, len(daily))
	closePrice, ok := recordFloat(daily[len(daily)-1], "close")
	if !ok || closePrice <= 0 {
		return nil, errors.New("Tushare 最新收盘价无效")
	}
	normalizedClose[len(daily)-1] = closePrice
	for i := len(daily) - 2; i >= 0; i-- {
		pct, ok := recordFloat(daily[i+1], "pct_chg")
		if !ok || pct <= -100 {
			nextClose, _ := recordFloat(daily[i+1], "close")
			preClose, preOK := recordFloat(daily[i+1], "pre_close")
			if !preOK || preClose <= 0 || nextClose <= 0 {
				continue
			}
			normalizedClose[i] = normalizedClose[i+1] * preClose / nextClose
		} else {
			normalizedClose[i] = normalizedClose[i+1] / (1 + pct/100)
		}
	}

	bars := make([]domain.Bar, 0, len(daily))
	for i, row := range daily {
		date := strings.TrimSpace(recordString(row, "trade_date"))
		if len(date) != 8 || normalizedClose[i] <= 0 {
			continue
		}
		open, ok1 := recordFloat(row, "open")
		high, ok2 := recordFloat(row, "high")
		low, ok3 := recordFloat(row, "low")
		rawClose, ok4 := recordFloat(row, "close")
		volume, ok5 := recordFloat(row, "vol")
		amount, ok6 := recordFloat(row, "amount")
		if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || rawClose <= 0 {
			continue
		}
		ratio := normalizedClose[i] / rawClose
		if !ok6 {
			amount = 0
		}
		bars = append(bars, domain.Bar{
			Date:   date[:4] + "-" + date[4:6] + "-" + date[6:8],
			Open:   open * ratio,
			High:   high * ratio,
			Low:    low * ratio,
			Close:  normalizedClose[i],
			Volume: volume,
			Amount: amount * 1000,
		})
	}
	sort.Slice(bars, func(i, j int) bool { return bars[i].Date < bars[j].Date })
	if len(bars) < 5 {
		return nil, fmt.Errorf("Tushare 连续 K 线不足: %d", len(bars))
	}
	if len(bars) > limit {
		bars = bars[len(bars)-limit:]
	}
	return bars, nil
}

func recordString(row map[string]any, key string) string {
	switch value := row[key].(type) {
	case string:
		return value
	case json.Number:
		return value.String()
	case float64:
		return strconv.FormatFloat(value, 'f', -1, 64)
	default:
		return ""
	}
}

func recordFloat(row map[string]any, key string) (float64, bool) {
	switch value := row[key].(type) {
	case float64:
		return value, true
	case json.Number:
		parsed, err := value.Float64()
		return parsed, err == nil
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		return parsed, err == nil
	default:
		return 0, false
	}
}

func tushareCode(symbol string) string {
	symbol = normalizeSymbol(symbol)
	if symbol == "" {
		return ""
	}
	if symbol[0] == '6' || symbol[0] == '9' {
		return symbol + ".SH"
	}
	return symbol + ".SZ"
}
