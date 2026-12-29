package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"anqiong/internal/scan"
)

func TestScanHostWithStartupRetryRetriesEmptyResult(t *testing.T) {
	calls := 0
	var logs []string
	got := scanHostWithStartupRetry(context.Background(), "10.0.0.1", []int{8080}, time.Millisecond,
		func(ports []int) []scan.PortResult {
			calls++
			if calls == 1 {
				return nil
			}
			return []scan.PortResult{{Host: "10.0.0.1", Port: 8080, Open: true, Service: "http"}}
		},
		func(level, format string, args ...any) { logs = append(logs, format) })
	if calls != 2 {
		t.Fatalf("empty first scan should retry once, calls=%d", calls)
	}
	if len(got) != 1 || got[0].Port != 8080 {
		t.Fatalf("retry should return discovered port, got %+v", got)
	}
	if len(logs) == 0 {
		t.Fatal("retry should leave an operator-visible warning log")
	}
}

func TestScanHostWithStartupRetrySkipsNonEmptyResult(t *testing.T) {
	calls := 0
	want := []scan.PortResult{{Host: "10.0.0.1", Port: 80, Open: true, Service: "http"}}
	got := scanHostWithStartupRetry(context.Background(), "10.0.0.1", []int{80}, time.Millisecond,
		func(ports []int) []scan.PortResult {
			calls++
			return want
		},
		func(level, format string, args ...any) {
			if strings.Contains(format, "复扫") {
				t.Fatalf("non-empty scan should not log startup retry: %s", format)
			}
		})
	if calls != 1 || len(got) != 1 || got[0].Port != 80 {
		t.Fatalf("non-empty scan should not retry, calls=%d got=%+v", calls, got)
	}
}

func TestScanHostWithStartupRetryStopsOnCancel(t *testing.T) {
	calls := 0
	ctx, cancel := context.WithCancel(context.Background())
	got := scanHostWithStartupRetry(ctx, "10.0.0.1", []int{8080}, time.Second,
		func(ports []int) []scan.PortResult {
			calls++
			cancel()
			return nil
		},
		func(level, format string, args ...any) {})
	if calls != 1 || got != nil {
		t.Fatalf("canceled context should skip retry, calls=%d got=%+v", calls, got)
	}
}

func TestScanHostWithStartupRetryBoundsTotalRetries(t *testing.T) {
	calls := 0
	logs := 0
	got := scanHostWithStartupRetry(context.Background(), "10.0.0.1", []int{8080}, time.Millisecond,
		func(ports []int) []scan.PortResult {
			calls++
			return nil
		},
		func(level, format string, args ...any) { logs++ })
	if calls != 1+startupScanRetries {
		t.Fatalf("should cap total scans at %d, calls=%d", 1+startupScanRetries, calls)
	}
	if logs != startupScanRetries || got != nil {
		t.Fatalf("should log each bounded retry once, logs=%d got=%+v", logs, got)
	}
}