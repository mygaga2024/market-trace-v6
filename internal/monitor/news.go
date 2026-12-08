package monitor

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mygaga2024/market-trace-v6/internal/domain"
)

const (
	eastmoneyNewsURL         = "https://search-api-web.eastmoney.com/search/jsonp"
	eastmoneyAnnouncementURL = "https://np-anotice-stock.eastmoney.com/api/security/ann"
)

var monitorLocation = func() *time.Location {
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.FixedZone("CST", 8*60*60)
	}
	return location
}()

type NewsItem struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	Summary     string    `json:"summary,omitempty"`
	Source      string    `json:"source"`
	URL         string    `json:"url,omitempty"`
	PublishedAt time.Time `json:"published_at"`
	Category    string    `json:"category"`
	Impact      string    `json:"impact"`
	Severity    string    `json:"severity"`
}

type NewsDigest struct {
	Symbol      string
	Items       []NewsItem
	LatestAt    time.Time
	Degraded    bool
	SourceNote  string
	DataQuality domain.DataQuality
}

type NewsProvider interface {
	Fetch(ctx context.Context, symbol string, lookback time.Duration) (NewsDigest, error)
}

type EastmoneyNewsProvider struct {
	client               *http.Client
	now                  func() time.Time
	newsEndpoint         string
	announcementEndpoint string
}

func NewEastmoneyNewsProvider(client *http.Client) *EastmoneyNewsProvider {
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}
	return &EastmoneyNewsProvider{
		client:               client,
		now:                  time.Now,
		newsEndpoint:         eastmoneyNewsURL,
		announcementEndpoint: eastmoneyAnnouncementURL,
	}
}

func (p *EastmoneyNewsProvider) Fetch(ctx context.Context, symbol string, lookback time.Duration) (NewsDigest, error) {
	if lookback <= 0 {
		lookback = 72 * time.Hour
	}
	now := p.now()
	receivedAt := now
	cutoff := now.Add(-lookback)

	type result struct {
		items  []NewsItem
		source string
		err    error
	}
	results := make(chan result, 2)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		items, err := p.fetchNews(ctx, symbol)
		results <- result{items: items, source: "eastmoney-news", err: err}
	}()
	go func() {
		defer wg.Done()
		items, err := p.fetchAnnouncements(ctx, symbol)
		results <- result{items: items, source: "eastmoney-announcements", err: err}
	}()
	wg.Wait()
	close(results)

	seen := make(map[string]bool)
	items := make([]NewsItem, 0)
	failures := make([]string, 0)
	sources := make([]string, 0)
	for result := range results {
		if result.err != nil {
			failures = append(failures, result.source+": "+result.err.Error())
			continue
		}
		sources = append(sources, result.source)
		for _, item := range result.items {
			if item.PublishedAt.Before(cutoff) || seen[item.ID] {
				continue
			}
			seen[item.ID] = true
			items = append(items, item)
		}
	}
	if len(sources) == 0 {
		return NewsDigest{}, fmt.Errorf("资讯源均不可用: %s", strings.Join(failures, "；"))
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].PublishedAt.After(items[j].PublishedAt)
	})
	digest := NewsDigest{
		Symbol:     symbol,
		Items:      items,
		Degraded:   len(failures) > 0,
		SourceNote: strings.Join(failures, "；"),
	}
	if len(items) > 0 {
		digest.LatestAt = items[0].PublishedAt
	}
	delayMS := int64(0)
	if !digest.LatestAt.IsZero() {
		delayMS = receivedAt.Sub(digest.LatestAt).Milliseconds()
		if delayMS < 0 {
			delayMS = 0
		}
	}
	digest.DataQuality = domain.DataQuality{
		Source:          strings.Join(sources, "+"),
		AsOf:            digest.LatestAt,
		ReceivedAt:      receivedAt,
		DelayMS:         delayMS,
		CompletenessPct: float64(len(sources)) / 2 * 100,
		Stale:           digest.Degraded,
		QualityReason:   digest.SourceNote,
	}
	return digest, nil
}

func (p *EastmoneyNewsProvider) fetchNews(ctx context.Context, symbol string) ([]NewsItem, error) {
	param := map[string]any{
		"uid":           "",
		"keyword":       symbol,
		"type":          []string{"cmsArticleWebOld"},
		"client":        "web",
		"clientType":    "web",
		"clientVersion": "curr",
		"param": map[string]any{
			"cmsArticleWebOld": map[string]any{
				"searchScope": "default",
				"sort":        "time",
				"pageIndex":   1,
				"pageSize":    20,
				"preTag":      "",
				"postTag":     "",
			},
		},
	}
	rawParam, _ := json.Marshal(param)
	params := url.Values{}
	params.Set("cb", "mt6Callback")
	params.Set("param", string(rawParam))
	raw, err := p.get(ctx, p.newsEndpoint+"?"+params.Encode(), "https://so.eastmoney.com/")
	if err != nil {
		return nil, err
	}
	start := strings.IndexByte(string(raw), '(')
	end := strings.LastIndexByte(string(raw), ')')
	if start < 0 || end <= start {
		return nil, fmt.Errorf("资讯响应格式异常")
	}
	var payload struct {
		Code   int `json:"code"`
		Result struct {
			CMSArticleWebOld []struct {
				Date      string `json:"date"`
				Code      string `json:"code"`
				Title     string `json:"title"`
				Content   string `json:"content"`
				MediaName string `json:"mediaName"`
				URL       string `json:"url"`
			} `json:"cmsArticleWebOld"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw[start+1:end], &payload); err != nil {
		return nil, err
	}
	if payload.Code != 0 {
		return nil, fmt.Errorf("资讯接口返回 code=%d", payload.Code)
	}
	items := make([]NewsItem, 0, len(payload.Result.CMSArticleWebOld))
	for _, row := range payload.Result.CMSArticleWebOld {
		published, ok := parseNewsTime(row.Date)
		if !ok || strings.TrimSpace(row.Title) == "" {
			continue
		}
		item := NewsItem{
			ID:          "news-" + row.Code,
			Title:       strings.TrimSpace(row.Title),
			Summary:     truncateRunes(strings.TrimSpace(row.Content), 140),
			Source:      strings.TrimSpace(row.MediaName),
			URL:         strings.TrimSpace(row.URL),
			PublishedAt: published,
			Category:    "资讯",
		}
		classifyNews(&item)
		items = append(items, item)
	}
	return items, nil
}

func (p *EastmoneyNewsProvider) fetchAnnouncements(ctx context.Context, symbol string) ([]NewsItem, error) {
	params := url.Values{}
	params.Set("sr", "-1")
	params.Set("page_size", "20")
	params.Set("page_index", "1")
	params.Set("ann_type", "A")
	params.Set("client_source", "web")
	params.Set("stock_list", symbol)
	raw, err := p.get(ctx, p.announcementEndpoint+"?"+params.Encode(), "https://data.eastmoney.com/")
	if err != nil {
		return nil, err
	}
	var payload struct {
		Success int `json:"success"`
		Data    struct {
			List []struct {
				ArtCode    string `json:"art_code"`
				Title      string `json:"title"`
				DisplayAt  string `json:"display_time"`
				NoticeDate string `json:"notice_date"`
				Columns    []struct {
					Name string `json:"column_name"`
				} `json:"columns"`
			} `json:"list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	if payload.Success != 1 {
		return nil, fmt.Errorf("公告接口返回异常")
	}
	items := make([]NewsItem, 0, len(payload.Data.List))
	for _, row := range payload.Data.List {
		published, ok := parseNewsTime(row.DisplayAt)
		if !ok {
			published, ok = parseNewsTime(row.NoticeDate)
		}
		if !ok || strings.TrimSpace(row.Title) == "" {
			continue
		}
		category := "公告"
		if len(row.Columns) > 0 && strings.TrimSpace(row.Columns[0].Name) != "" {
			category = "公告/" + strings.TrimSpace(row.Columns[0].Name)
		}
		item := NewsItem{
			ID:          "ann-" + row.ArtCode,
			Title:       strings.TrimSpace(row.Title),
			Source:      "东方财富公告",
			URL:         fmt.Sprintf("https://data.eastmoney.com/notices/detail/%s/%s.html", symbol, row.ArtCode),
			PublishedAt: published,
			Category:    category,
		}
		classifyNews(&item)
		items = append(items, item)
	}
	return items, nil
}

func (p *EastmoneyNewsProvider) get(ctx context.Context, endpoint, referer string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 MarketTrace/2.4")
	req.Header.Set("Referer", referer)
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
}

func parseNewsTime(value string) (time.Time, bool) {
	value = strings.TrimSpace(value)
	for _, layout := range []string{"2006-01-02 15:04:05.000", "2006-01-02 15:04:05", "2006-01-02"} {
		if parsed, err := time.ParseInLocation(layout, value, monitorLocation); err == nil {
			return parsed, true
		}
	}
	if strings.Count(value, ":") == 3 {
		last := strings.LastIndex(value, ":")
		return parseNewsTime(value[:last] + "." + value[last+1:])
	}
	return time.Time{}, false
}

func classifyNews(item *NewsItem) {
	title := item.Title
	item.Impact = "neutral"
	item.Severity = "low"
	switch {
	case containsAny(title, "立案调查", "涉嫌", "行政处罚", "退市", "暂停上市", "终止上市", "重大违法", "资金占用", "债务违约", "破产"):
		item.Impact = "negative"
		item.Severity = "high"
	case containsAny(title, "减持", "质押", "诉讼", "亏损", "预亏", "下调", "风险提示", "监管函", "问询函", "资金流出", "下跌", "冻结"):
		item.Impact = "negative"
		item.Severity = "medium"
	case containsAny(title, "增持", "回购", "中标", "签订", "预增", "扭亏", "上调", "获批", "订单", "净流入", "上涨"):
		item.Impact = "positive"
		item.Severity = "medium"
	case containsAny(title, "挂牌", "合作", "股东大会", "董事会"):
		item.Impact = "positive"
		item.Severity = "low"
	}
}

func containsAny(value string, terms ...string) bool {
	for _, term := range terms {
		if strings.Contains(value, term) {
			return true
		}
	}
	return false
}

func truncateRunes(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit]) + "…"
}
