package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"testing"
)

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	return port
}

func TestPortScan_OpenPort(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port

	tool := NewPortScan()
	target := fmt.Sprintf("127.0.0.1:%d", port)
	input, _ := json.Marshal(map[string]any{"targets": []string{target}, "timeout_ms": 1000})
	res, err := tool.Call(context.Background(), input, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		t.Fatalf("unexpected error: %s", res.Flatten())
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(res.Flatten()), &out); err != nil {
		t.Fatal(err)
	}
	open := toStringSlice(out["open"])
	if len(open) != 1 || open[0] != target {
		t.Errorf("expected %q in open, got %v", target, open)
	}
}

func TestPortScan_ClosedPort(t *testing.T) {
	port := freePort(t)
	target := fmt.Sprintf("127.0.0.1:%d", port)
	tool := NewPortScan()
	input, _ := json.Marshal(map[string]any{"targets": []string{target}, "timeout_ms": 500})
	res, _ := tool.Call(context.Background(), input, nil)
	var out map[string]any
	json.Unmarshal([]byte(res.Flatten()), &out)
	closed := toStringSlice(out["closed"])
	if len(closed) != 1 || closed[0] != target {
		t.Errorf("expected %q in closed, got %v", target, closed)
	}
}

func TestPortScan_RangeParsing(t *testing.T) {
	tool := NewPortScan()
	// 80-85 = 6 ports, all closed (loopback)
	input, _ := json.Marshal(map[string]any{"targets": []string{"127.0.0.1:80-85"}, "timeout_ms": 300})
	res, _ := tool.Call(context.Background(), input, nil)
	if res.IsError {
		t.Fatalf("unexpected error: %s", res.Flatten())
	}
	var out map[string]any
	json.Unmarshal([]byte(res.Flatten()), &out)
	open := toStringSlice(out["open"])
	closed := toStringSlice(out["closed"])
	total := len(open) + len(closed)
	if total != 6 {
		t.Errorf("expected 6 ports scanned, got %d (open=%d, closed=%d)", total, len(open), len(closed))
	}
}

func TestPortScan_OverLimit(t *testing.T) {
	tool := NewPortScan()
	// 1-1025 = 1025 ports — over limit
	input, _ := json.Marshal(map[string]any{"targets": []string{"127.0.0.1:1-1025"}})
	res, _ := tool.Call(context.Background(), input, nil)
	if !res.IsError {
		t.Error("expected error for over-limit port count")
	}
}

func toStringSlice(v any) []string {
	if v == nil {
		return nil
	}
	raw, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, len(raw))
	for i, r := range raw {
		out[i] = fmt.Sprint(r)
	}
	return out
}
