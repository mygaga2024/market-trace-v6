package monitor

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestEastmoneyNewsProviderMergesNewsAndAnnouncements(t *testing.T) {
	now := time.Date(2026, 12, 8, 11, 0, 0, 0, monitorLocation)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("stock_list") == "600590" {
			_, _ = w.Write([]byte(`{"success":1,"data":{"list":[{"art_code":"AN1","title":"泰豪科技:关于股东部分股份质押的公告","display_time":"2026-12-07 15:31:50:722","notice_date":"2026-12-08 00:00:00","columns":[{"column_name":"股份质押、冻结"}]}]}}`))
			return
		}
		_, _ = w.Write([]byte(`mt6Callback({"code":0,"result":{"cmsArticleWebOld":[{"date":"2026-12-08 10:30:00","code":"NEWS1","title":"电力设备股资金流出","content":"600590 泰豪科技资金净流出","mediaName":"证券时报","url":"https://example.test/news"}]}})`))
	}))
	defer server.Close()

	provider := NewEastmoneyNewsProvider(server.Client())
	provider.newsEndpoint = server.URL
	provider.announcementEndpoint = server.URL
	provider.now = func() time.Time { return now }
	digest, err := provider.Fetch(context.Background(), "600590", 72*time.Hour)
	if err != nil {
		t.Fatalf("Fetch() error = %v", err)
	}
	if len(digest.Items) != 2 {
		t.Fatalf("items = %d, want 2", len(digest.Items))
	}
	if digest.Items[0].ID != "news-NEWS1" {
		t.Fatalf("newest item = %+v", digest.Items[0])
	}
	if digest.Items[0].Impact != "negative" || digest.Items[1].Impact != "negative" {
		t.Fatalf("impacts = %s / %s", digest.Items[0].Impact, digest.Items[1].Impact)
	}
	if digest.DataQuality.CompletenessPct != 100 || digest.Degraded {
		t.Fatalf("quality = %+v", digest.DataQuality)
	}
}

func TestParseNewsTimeHandlesAnnouncementMilliseconds(t *testing.T) {
	parsed, ok := parseNewsTime("2026-11-20 15:31:50:722")
	if !ok || parsed.Format("2006-01-02 15:04:05.000") != "2026-11-20 15:31:50.722" {
		t.Fatalf("parsed = %s, ok = %v", parsed, ok)
	}
}

func TestClassifyNewsPrioritizesMajorNegative(t *testing.T) {
	item := NewsItem{Title: "公司收到立案调查通知书并提示终止上市风险"}
	classifyNews(&item)
	if item.Impact != "negative" || item.Severity != "high" {
		t.Fatalf("classification = %+v", item)
	}
	if !strings.Contains(item.Title, "立案调查") {
		t.Fatal("test title missing keyword")
	}
}
