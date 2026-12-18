package market

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/mygaga2024/market-trace-v6/internal/domain"
)

const (
	eastmoneyQuoteURL = "https://push2.eastmoney.com/api/qt/ulist.np/get"
	eastmoneyKlineURL = "https://push2his.eastmoney.com/api/qt/stock/kline/get"
	tencentQuoteURL   = "https://qt.gtimg.cn/q"
	tencentKlineURL   = "https://web.ifzq.gtimg.cn/appstock/app/fqkline/get"
)

var indexSecIDs = []struct {
	code string
	name string
	id   string
}{
	{"000001", "上证指数", "1.000001"},
	{"399001", "深证成指", "0.399001"},
	{"399006", "创业板指", "0.399006"},
	{"000688", "科创50", "1.000688"},
	{"000300", "沪深300", "1.000300"},
}

var breadthSecIDs = []string{"1.000001", "0.399001", "0.899050"}

type EastmoneyProvider struct {
	client          *http.Client
	quoteURL        string
	tencentQuoteURL string
}

func NewEastmoneyProvider(client *http.Client) *EastmoneyProvider {
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}
	return &EastmoneyProvider{
		client:          client,
		quoteURL:        eastmoneyQuoteURL,
		tencentQuoteURL: tencentQuoteURL,
	}
}

func (p *EastmoneyProvider) Name() string {
	return "eastmoney-live"
}

func (p *EastmoneyProvider) Quotes(ctx context.Context, symbols []string) ([]domain.Quote, error) {
	if len(symbols) == 0 {
		return []domain.Quote{}, nil
	}
	secids := make([]string, 0, len(symbols))
	for _, symbol := range symbols {
		secids = append(secids, stockSecID(symbol))
	}

	rows, err := p.fetchQuoteRows(ctx, secids)
	byCode := make(map[string]quoteRow, len(rows))
	for _, row := range rows {
		byCode[row.Code] = row
	}

	now := nowInShanghai()
	missing := make([]string, 0)
	for _, symbol := range symbols {
		if _, ok := byCode[symbol]; !ok {
			missing = append(missing, symbol)
		}
	}
	tencentByCode := map[string]domain.Quote{}
	var tencentErr error
	if len(missing) > 0 {
		tencentByCode, tencentErr = p.tencentQuotes(ctx, missing, now)
	}
	out := make([]domain.Quote, 0, len(symbols))
	for _, symbol := range symbols {
		row, ok := byCode[symbol]
		if !ok {
			if quote, fallbackOK := tencentByCode[symbol]; fallbackOK {
				out = append(out, quote)
				continue
			}
			out = append(out, domain.Quote{
				Symbol:      symbol,
				UpdatedAt:   now,
				DataQuality: dataQuality(p.Name(), time.Time{}, now, now, defaultStaleAfter, 0),
			})
			continue
		}
		out = append(out, quoteFromRow(row, now))
	}
	if err != nil && tencentErr != nil && len(out) > 0 {
		return nil, fmt.Errorf("实时行情源均不可用: eastmoney=%v; tencent=%v", err, tencentErr)
	}
	return out, nil
}

func (p *EastmoneyProvider) Indices(ctx context.Context) ([]domain.IndexQuote, error) {
	secids := make([]string, 0, len(indexSecIDs))
	for _, item := range indexSecIDs {
		secids = append(secids, item.id)
	}
	rows, err := p.fetchQuoteRows(ctx, secids)
	if err != nil {
		return nil, err
	}
	byCode := make(map[string]quoteRow, len(rows))
	for _, row := range rows {
		byCode[row.Code] = row
	}
	out := make([]domain.IndexQuote, 0, len(indexSecIDs))
	now := nowInShanghai()
	for _, item := range indexSecIDs {
		row, ok := byCode[item.code]
		if !ok {
			out = append(out, domain.IndexQuote{
				Code:        item.code,
				Name:        item.name,
				DataQuality: dataQuality(p.Name(), time.Time{}, now, now, defaultStaleAfter, 0),
			})
			continue
		}
		name := row.Name
		if name == "" {
			name = item.name
		}
		index := domain.IndexQuote{
			Code:      item.code,
			Name:      name,
			Price:     row.Price.ptr(),
			Change:    row.Change.ptr(),
			ChangePct: row.ChangePct.ptr(),
		}
		index.DataQuality = dataQuality(
			p.Name(),
			rowTimestamp(row),
			now,
			now,
			defaultStaleAfter,
			fieldCompleteness(index.Price != nil, index.Change != nil, index.ChangePct != nil),
		)
		out = append(out, index)
	}
	return out, nil
}

func (p *EastmoneyProvider) Breadth(ctx context.Context) (domain.MarketBreadth, error) {
	params := url.Values{}
	params.Set("fltt", "2")
	params.Set("secids", strings.Join(breadthSecIDs, ","))
	params.Set("fields", "f12,f14,f104,f105,f106,f124")

	var payload struct {
		Data *struct {
			Diff []breadthRow `json:"diff"`
		} `json:"data"`
	}
	if err := p.getJSON(ctx, p.quoteURL+"?"+params.Encode(), &payload); err != nil {
		return domain.MarketBreadth{}, err
	}
	if payload.Data == nil || len(payload.Data.Diff) == 0 {
		return domain.MarketBreadth{}, errors.New("全市场涨跌家数返回空数据")
	}

	seen := make(map[string]bool, len(breadthSecIDs))
	up, down, flat := 0, 0, 0
	var asOf time.Time
	for _, row := range payload.Data.Diff {
		if !row.Up.valid || !row.Down.valid || !row.Flat.valid {
			continue
		}
		if row.Up.value < 0 || row.Down.value < 0 || row.Flat.value < 0 {
			continue
		}
		seen[row.Code] = true
		up += int(row.Up.value + 0.5)
		down += int(row.Down.value + 0.5)
		flat += int(row.Flat.value + 0.5)
		if row.Timestamp.valid && row.Timestamp.value > 0 {
			at := time.Unix(int64(row.Timestamp.value), 0).In(shanghaiLocation)
			if asOf.IsZero() || at.Before(asOf) {
				asOf = at
			}
		}
	}
	for _, secid := range breadthSecIDs {
		code := secid[strings.IndexByte(secid, '.')+1:]
		if !seen[code] {
			return domain.MarketBreadth{}, fmt.Errorf("全市场涨跌家数缺少交易所行情: %s", code)
		}
	}
	total := up + down + flat
	if total <= 0 {
		return domain.MarketBreadth{}, errors.New("全市场涨跌家数为空")
	}

	now := nowInShanghai()
	return domain.MarketBreadth{
		Scope: "all-a-shares",
		Up:    up,
		Down:  down,
		Flat:  flat,
		Total: total,
		DataQuality: dataQuality(
			p.Name(),
			asOf,
			now,
			now,
			defaultStaleAfter,
			100,
		),
	}, nil
}

func (p *EastmoneyProvider) Kline(ctx context.Context, symbol string, limit int) (KlineResult, error) {
	bars, eastErr := p.eastmoneyKline(ctx, symbol, limit)
	if eastErr == nil && len(bars) >= 5 {
		return KlineResult{Bars: bars, Source: "eastmoney-kline", Adjustment: "qfq", ReceivedAt: nowInShanghai()}, nil
	}
	bars, tencentErr := p.tencentKline(ctx, symbol, limit)
	if tencentErr == nil && len(bars) >= 5 {
		return KlineResult{Bars: bars, Source: "tencent-kline", Adjustment: "qfq", ReceivedAt: nowInShanghai()}, nil
	}
	return KlineResult{}, fmt.Errorf("K 线数据源均不可用: eastmoney=%v; tencent=%v", eastErr, tencentErr)
}

func (p *EastmoneyProvider) eastmoneyKline(ctx context.Context, symbol string, limit int) ([]domain.Bar, error) {
	if limit < 30 {
		limit = 30
	}
	if limit > 500 {
		limit = 500
	}
	params := url.Values{}
	params.Set("secid", stockSecID(symbol))
	params.Set("klt", "101")
	params.Set("fqt", "1")
	params.Set("lmt", strconv.Itoa(limit))
	params.Set("end", "20500101")
	params.Set("fields1", "f1,f2,f3,f4,f5,f6")
	params.Set("fields2", "f51,f52,f53,f54,f55,f56,f57,f58,f59,f60,f61")

	var payload struct {
		Data *struct {
			Code   string   `json:"code"`
			Name   string   `json:"name"`
			Klines []string `json:"klines"`
		} `json:"data"`
	}
	if err := p.getJSON(ctx, eastmoneyKlineURL+"?"+params.Encode(), &payload); err != nil {
		return nil, err
	}
	if payload.Data == nil || len(payload.Data.Klines) == 0 {
		return nil, fmt.Errorf("股票 %s 暂无 K 线数据", symbol)
	}

	bars := make([]domain.Bar, 0, len(payload.Data.Klines))
	for _, line := range payload.Data.Klines {
		fields := strings.Split(line, ",")
		if len(fields) < 7 {
			continue
		}
		open, err1 := strconv.ParseFloat(fields[1], 64)
		closePrice, err2 := strconv.ParseFloat(fields[2], 64)
		high, err3 := strconv.ParseFloat(fields[3], 64)
		low, err4 := strconv.ParseFloat(fields[4], 64)
		volume, err5 := strconv.ParseFloat(fields[5], 64)
		amount, err6 := strconv.ParseFloat(fields[6], 64)
		if err1 != nil || err2 != nil || err3 != nil || err4 != nil || err5 != nil || err6 != nil {
			continue
		}
		bars = append(bars, domain.Bar{
			Date:   fields[0],
			Open:   open,
			Close:  closePrice,
			High:   high,
			Low:    low,
			Volume: volume,
			Amount: amount,
		})
	}
	if len(bars) < 5 {
		return nil, fmt.Errorf("股票 %s K 线数据不足", symbol)
	}
	return bars, nil
}

func (p *EastmoneyProvider) tencentKline(ctx context.Context, symbol string, limit int) ([]domain.Bar, error) {
	if limit < 30 {
		limit = 30
	}
	if limit > 500 {
		limit = 500
	}
	prefix := "sz"
	if stockSecID(symbol)[0] == '1' {
		prefix = "sh"
	}
	params := url.Values{}
	params.Set("param", fmt.Sprintf("%s%s,day,,,%d,qfq", prefix, symbol, limit))
	var payload struct {
		Code int `json:"code"`
		Data map[string]struct {
			QFQDay [][]any `json:"qfqday"`
			Day    [][]any `json:"day"`
		} `json:"data"`
	}
	if err := p.getJSON(ctx, tencentKlineURL+"?"+params.Encode(), &payload); err != nil {
		return nil, err
	}
	item, ok := payload.Data[prefix+symbol]
	if !ok {
		return nil, fmt.Errorf("腾讯行情缺少 %s 数据", symbol)
	}
	rows := item.QFQDay
	if len(rows) == 0 {
		rows = item.Day
	}
	bars := parseTencentBars(rows)
	if len(bars) < 5 {
		return nil, fmt.Errorf("腾讯 K 线数据不足: %d", len(bars))
	}
	return bars, nil
}

func parseTencentBars(rows [][]any) []domain.Bar {
	bars := make([]domain.Bar, 0, len(rows))
	for _, fields := range rows {
		if len(fields) < 6 {
			continue
		}
		date, _ := fields[0].(string)
		open, ok1 := anyFloat(fields[1])
		closePrice, ok2 := anyFloat(fields[2])
		high, ok3 := anyFloat(fields[3])
		low, ok4 := anyFloat(fields[4])
		volume, ok5 := anyFloat(fields[5])
		if date == "" || !ok1 || !ok2 || !ok3 || !ok4 || !ok5 {
			continue
		}
		bars = append(bars, domain.Bar{
			Date:   date,
			Open:   open,
			Close:  closePrice,
			High:   high,
			Low:    low,
			Volume: volume,
		})
	}
	return bars
}

func (p *EastmoneyProvider) fetchQuoteRows(ctx context.Context, secids []string) ([]quoteRow, error) {
	params := url.Values{}
	params.Set("fltt", "2")
	params.Set("secids", strings.Join(secids, ","))
	params.Set("fields", "f2,f3,f4,f5,f6,f12,f14,f15,f16,f17,f18,f124")

	var payload struct {
		Data *struct {
			Diff []quoteRow `json:"diff"`
		} `json:"data"`
	}
	if err := p.getJSON(ctx, p.quoteURL+"?"+params.Encode(), &payload); err != nil {
		return nil, err
	}
	if payload.Data == nil {
		return nil, errors.New("行情服务返回空数据")
	}
	return payload.Data.Diff, nil
}

func (p *EastmoneyProvider) getJSON(ctx context.Context, endpoint string, target any) error {
	raw, err := p.getRaw(ctx, endpoint)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return fmt.Errorf("解析行情响应失败: %w", err)
	}
	return nil
}

func (p *EastmoneyProvider) getRaw(ctx context.Context, endpoint string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 MarketTrace/2.0")
	req.Header.Set("Accept", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求行情服务失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("行情服务返回 HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("读取行情响应失败: %w", err)
	}
	return raw, nil
}

func (p *EastmoneyProvider) tencentQuotes(ctx context.Context, symbols []string, now time.Time) (map[string]domain.Quote, error) {
	if len(symbols) == 0 {
		return map[string]domain.Quote{}, nil
	}
	secids := make([]string, 0, len(symbols))
	for _, symbol := range symbols {
		prefix := "sz"
		if stockSecID(symbol)[0] == '1' {
			prefix = "sh"
		}
		secids = append(secids, prefix+symbol)
	}
	raw, err := p.getRaw(ctx, p.tencentQuoteURL+"?q="+strings.Join(secids, ","))
	if err != nil {
		return nil, err
	}
	byCode := make(map[string]domain.Quote, len(symbols))
	for _, line := range strings.Split(string(raw), ";") {
		start := strings.IndexByte(line, '=')
		if start < 0 {
			continue
		}
		fields := strings.Split(strings.Trim(line[start+1:], "\"\r\n "), "~")
		if len(fields) <= 37 {
			continue
		}
		symbol := strings.TrimSpace(fields[2])
		if normalizeSymbol(symbol) == "" {
			continue
		}
		price, ok1 := parseTencentNumber(fields[3])
		prevClose, ok2 := parseTencentNumber(fields[4])
		open, ok3 := parseTencentNumber(fields[5])
		change, ok4 := parseTencentNumber(fields[31])
		changePct, ok5 := parseTencentNumber(fields[32])
		high, ok6 := parseTencentNumber(fields[33])
		low, ok7 := parseTencentNumber(fields[34])
		volume, ok8 := parseTencentNumber(fields[36])
		amount, ok9 := parseTencentNumber(fields[37])
		if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 || !ok7 || !ok8 || !ok9 || price <= 0 || prevClose <= 0 {
			continue
		}
		asOf := now
		if parsed, parseErr := time.ParseInLocation("20060102150405", fields[30], shanghaiLocation); parseErr == nil {
			asOf = parsed
		}
		amount *= 10000
		quote := domain.Quote{
			Symbol:    symbol,
			Price:     floatValue(price),
			PrevClose: floatValue(prevClose),
			Open:      floatValue(open),
			High:      floatValue(high),
			Low:       floatValue(low),
			Change:    floatValue(change),
			ChangePct: floatValue(changePct),
			Volume:    floatValue(volume),
			Amount:    floatValue(amount),
			UpdatedAt: asOf,
		}
		quote.DataQuality = dataQuality("tencent-live", asOf, now, now, defaultStaleAfter, quoteCompleteness(quote))
		byCode[symbol] = quote
	}
	if len(byCode) == 0 {
		return nil, errors.New("腾讯行情缺少有效数据")
	}
	return byCode, nil
}

func parseTencentNumber(value string) (float64, bool) {
	parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if err != nil {
		return 0, false
	}
	return parsed, true
}

func floatValue(value float64) *float64 {
	return &value
}

type quoteRow struct {
	Price     flexFloat `json:"f2"`
	ChangePct flexFloat `json:"f3"`
	Change    flexFloat `json:"f4"`
	Volume    flexFloat `json:"f5"`
	Amount    flexFloat `json:"f6"`
	Code      string    `json:"f12"`
	Name      string    `json:"f14"`
	High      flexFloat `json:"f15"`
	Low       flexFloat `json:"f16"`
	Open      flexFloat `json:"f17"`
	PrevClose flexFloat `json:"f18"`
	Timestamp flexFloat `json:"f124"`
}

type breadthRow struct {
	Code      string    `json:"f12"`
	Name      string    `json:"f14"`
	Up        flexFloat `json:"f104"`
	Down      flexFloat `json:"f105"`
	Flat      flexFloat `json:"f106"`
	Timestamp flexFloat `json:"f124"`
}

type flexFloat struct {
	value float64
	valid bool
}

func (f *flexFloat) UnmarshalJSON(raw []byte) error {
	text := strings.TrimSpace(string(raw))
	if text == "null" || text == `""` || text == `"-"` {
		return nil
	}
	text = strings.Trim(text, `"`)
	if text == "-" || text == "" {
		return nil
	}
	value, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return nil
	}
	f.value = value
	f.valid = true
	return nil
}

func (f flexFloat) ptr() *float64 {
	if !f.valid {
		return nil
	}
	value := f.value
	return &value
}

func quoteFromRow(row quoteRow, at time.Time) domain.Quote {
	quote := domain.Quote{
		Symbol:    row.Code,
		Name:      row.Name,
		Price:     row.Price.ptr(),
		PrevClose: row.PrevClose.ptr(),
		Open:      row.Open.ptr(),
		High:      row.High.ptr(),
		Low:       row.Low.ptr(),
		Change:    row.Change.ptr(),
		ChangePct: row.ChangePct.ptr(),
		Volume:    row.Volume.ptr(),
		Amount:    row.Amount.ptr(),
		UpdatedAt: rowTimestamp(row),
	}
	if quote.UpdatedAt.IsZero() {
		quote.UpdatedAt = at
	}
	quote.DataQuality = dataQuality(
		"eastmoney-live",
		quote.UpdatedAt,
		at,
		at,
		defaultStaleAfter,
		quoteCompleteness(quote),
	)
	return quote
}

func rowTimestamp(row quoteRow) time.Time {
	if !row.Timestamp.valid || row.Timestamp.value <= 0 {
		return time.Time{}
	}
	return time.Unix(int64(row.Timestamp.value), 0).In(shanghaiLocation)
}

func anyFloat(value any) (float64, bool) {
	switch item := value.(type) {
	case float64:
		return item, true
	case string:
		parsed, err := strconv.ParseFloat(item, 64)
		return parsed, err == nil
	case json.Number:
		parsed, err := item.Float64()
		return parsed, err == nil
	default:
		return 0, false
	}
}

func stockSecID(symbol string) string {
	if len(symbol) > 0 && strings.Contains("569", symbol[:1]) {
		return "1." + symbol
	}
	return "0." + symbol
}
