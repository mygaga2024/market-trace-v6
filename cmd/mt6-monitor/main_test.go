package main

import (
	"testing"
	"time"
)

func TestIsTradingSession(t *testing.T) {
	location := shanghaiLocation()
	tests := []struct {
		name string
		at   time.Time
		want bool
	}{
		{"morning", time.Date(2026, 12, 8, 9, 30, 0, 0, location), true},
		{"lunch", time.Date(2026, 12, 8, 12, 0, 0, 0, location), false},
		{"afternoon", time.Date(2026, 12, 8, 14, 30, 0, 0, location), true},
		{"after-close", time.Date(2026, 12, 8, 15, 30, 0, 0, location), false},
		{"weekend", time.Date(2026, 12, 12, 10, 0, 0, 0, location), false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := isTradingSession(test.at); got != test.want {
				t.Fatalf("isTradingSession(%s) = %v, want %v", test.at, got, test.want)
			}
		})
	}
}
