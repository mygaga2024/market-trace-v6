package market

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTushareProviderBuildsQFQBars(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			APIName string `json:"api_name"`
			Token   string `json:"token"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if body.Token != "test-token" {
			t.Error("request token mismatch")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch body.APIName {
		case "daily":
			_, _ = w.Write([]byte(`{"code":0,"msg":"","data":{"fields":["ts_code","trade_date","open","high","low","close","pre_close","pct_chg","vol","amount"],"items":[
				["600590.SH","20261208",99,101,97,100,90,11.111111,1000,2000],
				["600590.SH","20261207",89,91,87,90,80,12.5,900,1800],
				["600590.SH","20261204",79,81,77,80,70,14.285714,800,1600],
				["600590.SH","20261203",69,71,67,70,60,16.666667,700,1400],
				["600590.SH","20261202",119,121,117,120,120,0,600,1200]
			]}}`))
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()

	provider := NewTushareProvider(server.Client(), "test-token")
	provider.endpoint = server.URL
	result, err := provider.Kline(context.Background(), "600590", 30)
	if err != nil {
		t.Fatalf("Kline() error = %v", err)
	}
	if len(result.Bars) != 5 {
		t.Fatalf("bars = %d, want 5", len(result.Bars))
	}
	if result.Source != "tushare-daily" || result.Adjustment != "return_continuous" {
		t.Fatalf("result metadata = %+v", result)
	}
	if result.Bars[0].Date != "2026-12-02" || result.Bars[4].Date != "2026-12-08" {
		t.Fatalf("bar order = %s -> %s", result.Bars[0].Date, result.Bars[4].Date)
	}
	if result.Bars[0].Close < 59.99 || result.Bars[0].Close > 60.01 {
		t.Fatalf("oldest adjusted close = %.2f, want 60", result.Bars[0].Close)
	}
	if result.Bars[4].Close != 100 {
		t.Fatalf("latest adjusted close = %.2f, want 100", result.Bars[4].Close)
	}
	if result.Bars[4].Amount != 2_000_000 {
		t.Fatalf("latest amount = %.2f, want 2000000", result.Bars[4].Amount)
	}
}

func TestTushareCode(t *testing.T) {
	tests := map[string]string{
		"600590": "600590.SH",
		"688309": "688309.SH",
		"000001": "000001.SZ",
		"300750": "300750.SZ",
	}
	for symbol, want := range tests {
		if got := tushareCode(symbol); got != want {
			t.Errorf("tushareCode(%q) = %q, want %q", symbol, got, want)
		}
	}
}
