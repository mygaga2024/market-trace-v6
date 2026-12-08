package market

import (
	"encoding/json"
	"strconv"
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
