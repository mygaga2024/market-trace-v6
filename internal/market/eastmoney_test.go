package market

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestFlexFloatParsesNumbersAndMissingValues(t *testing.T) {
	var payload struct {
		A flexFloat `json:"a"`
		B flexFloat `json:"b"`
		C flexFloat `json:"c"`
	}
	if err := json.Unmarshal([]byte(`{"a":12.34,"b":"-","c":null}`), &payload); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}
	if payload.A.ptr() == nil || *payload.A.ptr() != 12.34 {
		t.Fatalf("A = %+v", payload.A)
	}
	if payload.B.ptr() != nil || payload.C.ptr() != nil {
		t.Fatal("missing values should stay nil")
	}
}

func TestStockSecID(t *testing.T) {
	tests := map[string]string{
		"600519": "1.600519",
		"688981": "1.688981",
		"000001": "0.000001",
		"300750": "0.300750",
	}
	for symbol, want := range tests {
		if got := stockSecID(symbol); got != want {
			t.Errorf("stockSecID(%q) = %q, want %q", symbol, got, want)
		}
	}
}

func TestParseTencentBars(t *testing.T) {
	rows := [][]any{
		{"2026-10-20", "1321.01", "1325.58", "1335.00", "1316.14", "15205"},
		{"2026-10-19", 1322.5, 1324.97, 1348.6, 1321.0, 39729.0},
	}
	bars := parseTencentBars(rows)
	if len(bars) != 2 {
		t.Fatalf("bars = %d, want 2", len(bars))
	}
	if bars[0].Date != "2026-10-20" || bars[0].Close != 1325.58 || bars[0].Volume != 15205 {
		t.Fatalf("first bar = %+v", bars[0])
	}
	if bars[1].Open != 1322.5 {
		t.Fatalf("second bar = %+v", bars[1])
	}
}

func TestQuoteFromRowCarriesSourceTimestampAndCompleteness(t *testing.T) {
	receivedAt := time.Date(2026, 12, 8, 10, 0, 5, 0, shanghaiLocation)
	asOf := time.Date(2026, 12, 8, 10, 0, 0, 0, shanghaiLocation)
	var row quoteRow
	raw := `{"f2":10.5,"f3":1.2,"f4":0.12,"f5":1000,"f6":10500,"f12":"600590","f14":"测试","f15":10.8,"f16":10.1,"f17":10.2,"f18":10.38,"f124":` +
		strconv.FormatInt(asOf.Unix(), 10) + `}`
	if err := json.Unmarshal([]byte(raw), &row); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}

	quote := quoteFromRow(row, receivedAt)
	if quote.Source != "eastmoney-live" {
		t.Fatalf("source = %q", quote.Source)
	}
	if !quote.AsOf.Equal(asOf) {
		t.Fatalf("as_of = %s, want %s", quote.AsOf, asOf)
	}
	if quote.DelayMS != 5000 {
		t.Fatalf("delay_ms = %d, want 5000", quote.DelayMS)
	}
	if quote.CompletenessPct != 100 {
		t.Fatalf("completeness = %.1f", quote.CompletenessPct)
	}
}

func TestQuotesFallBackToTencentWhenEastmoneyFails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("secids") != "" {
			http.Error(w, "blocked", http.StatusBadGateway)
			return
		}
		fields := make([]string, 38)
		fields[2] = "600590"
		fields[3] = "6.60"
		fields[4] = "6.24"
		fields[5] = "6.27"
		fields[30] = time.Now().In(shanghaiLocation).Format("20060102150405")
		fields[31] = "0.36"
		fields[32] = "5.77"
		fields[33] = "6.60"
		fields[34] = "6.17"
		fields[36] = "207602"
		fields[37] = "13301"
		_, _ = w.Write([]byte(`v_sh600590="` + strings.Join(fields, "~") + `";`))
	}))
	defer server.Close()

	provider := NewEastmoneyProvider(server.Client())
	provider.quoteURL = server.URL
	provider.tencentQuoteURL = server.URL
	quotes, err := provider.Quotes(context.Background(), []string{"600590"})
	if err != nil {
		t.Fatalf("Quotes() error = %v", err)
	}
	if len(quotes) != 1 || quotes[0].Price == nil || *quotes[0].Price != 6.6 {
		t.Fatalf("quote = %+v", quotes)
	}
	if quotes[0].Source != "tencent-live" || quotes[0].Amount == nil || *quotes[0].Amount != 133010000 {
		t.Fatalf("quote lineage = %+v", quotes[0])
	}
}

func TestBreadthSumsShanghaiShenzhenBeijingCounts(t *testing.T) {
	asOf := time.Date(2026, 12, 18, 14, 0, 3, 0, shanghaiLocation)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("secids") != "1.000001,0.399001,0.899050" {
			t.Fatalf("secids = %q", r.URL.Query().Get("secids"))
		}
		for _, field := range []string{"f104", "f105", "f106", "f124"} {
			if !strings.Contains(r.URL.Query().Get("fields"), field) {
				t.Fatalf("fields %q missing %s", r.URL.Query().Get("fields"), field)
			}
		}
		_, _ = w.Write([]byte(`{"data":{"diff":[` +
			`{"f12":"000001","f104":614,"f105":1661,"f106":80,"f124":` + strconv.FormatInt(asOf.Unix(), 10) + `},` +
			`{"f12":"399001","f104":767,"f105":2049,"f106":124,"f124":` + strconv.FormatInt(asOf.Unix(), 10) + `},` +
			`{"f12":"899050","f104":46,"f105":307,"f106":7,"f124":` + strconv.FormatInt(asOf.Unix(), 10) + `}` +
			`]}}`))
	}))
	defer server.Close()

	provider := NewEastmoneyProvider(server.Client())
	provider.quoteURL = server.URL
	breadth, err := provider.Breadth(context.Background())
	if err != nil {
		t.Fatalf("Breadth() error = %v", err)
	}
	if breadth.Scope != "all-a-shares" || breadth.Up != 1427 || breadth.Down != 4017 || breadth.Flat != 211 || breadth.Total != 5655 {
		t.Fatalf("breadth = %+v", breadth)
	}
	if breadth.Source != "eastmoney-live" || !breadth.AsOf.Equal(asOf) || breadth.CompletenessPct != 100 {
		t.Fatalf("breadth quality = %+v", breadth.DataQuality)
	}
}

func TestBreadthRejectsPartialExchangeData(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"diff":[` +
			`{"f12":"000001","f104":614,"f105":1661,"f106":80},` +
			`{"f12":"399001","f104":767,"f105":2049,"f106":124}` +
			`]}}`))
	}))
	defer server.Close()

	provider := NewEastmoneyProvider(server.Client())
	provider.quoteURL = server.URL
	if _, err := provider.Breadth(context.Background()); err == nil || !strings.Contains(err.Error(), "899050") {
		t.Fatalf("Breadth() error = %v, want missing Beijing exchange", err)
	}
}
