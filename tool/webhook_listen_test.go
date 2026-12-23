package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

func webhookFreePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	return port
}

func runWebhookTool(ctx context.Context, t *testing.T, input map[string]any) map[string]any {
	t.Helper()
	raw, _ := json.Marshal(input)
	res, err := NewWebhookListen().Call(ctx, raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(res.Flatten()), &out); err != nil {
		t.Fatalf("result not JSON: %s", res.Flatten())
	}
	return out
}

func TestWebhookListenReceivesPost(t *testing.T) {
	port := webhookFreePort(t)
	body := `{"event":"push"}`

	resultCh := make(chan map[string]any, 1)
	go func() {
		resultCh <- runWebhookTool(context.Background(), t, map[string]any{
			"port": port, "timeout_seconds": 10,
		})
	}()

	time.Sleep(80 * time.Millisecond)

	resp, err := http.Post(fmt.Sprintf("http://127.0.0.1:%d/", port), "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatalf("POST failed: %v", err)
	}
	resp.Body.Close()

	res := <-resultCh
	if res["method"] != "POST" {
		t.Errorf("method: got %v, want POST", res["method"])
	}
	if res["body"] != body {
		t.Errorf("body: got %v, want %q", res["body"], body)
	}
	if res["timed_out"] != false {
		t.Error("expected timed_out=false")
	}
}

func TestWebhookListenReceivesGet(t *testing.T) {
	port := webhookFreePort(t)

	resultCh := make(chan map[string]any, 1)
	go func() {
		resultCh <- runWebhookTool(context.Background(), t, map[string]any{
			"port": port, "timeout_seconds": 10,
		})
	}()

	time.Sleep(80 * time.Millisecond)

	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/?foo=bar", port))
	if err != nil {
		t.Fatalf("GET failed: %v", err)
	}
	resp.Body.Close()

	res := <-resultCh
	if res["method"] != "GET" {
		t.Errorf("method: got %v, want GET", res["method"])
	}
	path, _ := res["path"].(string)
	if !strings.Contains(path, "foo=bar") {
		t.Errorf("path %q does not contain query string", path)
	}
}

func TestWebhookListenTimeout(t *testing.T) {
	start := time.Now()
	res := runWebhookTool(context.Background(), t, map[string]any{
		"port": 0, "timeout_seconds": 1,
	})
	elapsed := time.Since(start)

	if res["timed_out"] != true {
		t.Errorf("expected timed_out=true, got %v", res["timed_out"])
	}
	if elapsed > 4*time.Second {
		t.Errorf("took too long: %v", elapsed)
	}
}

func TestWebhookListenMaxBody(t *testing.T) {
	port := webhookFreePort(t)

	resultCh := make(chan map[string]any, 1)
	go func() {
		resultCh <- runWebhookTool(context.Background(), t, map[string]any{
			"port": port, "timeout_seconds": 10, "max_body_bytes": 512,
		})
	}()

	time.Sleep(80 * time.Millisecond)

	bigBody := strings.Repeat("x", 10*1024)
	resp, err := http.Post(fmt.Sprintf("http://127.0.0.1:%d/", port), "text/plain", strings.NewReader(bigBody))
	if err != nil {
		t.Fatalf("POST failed: %v", err)
	}
	resp.Body.Close()

	res := <-resultCh
	captured, _ := res["body"].(string)
	if len(captured) != 512 {
		t.Errorf("body len: got %d, want 512", len(captured))
	}
}

func TestWebhookListenPortZero(t *testing.T) {
	resultCh := make(chan map[string]any, 1)
	go func() {
		resultCh <- runWebhookTool(context.Background(), t, map[string]any{
			"port": 0, "timeout_seconds": 1,
		})
	}()

	res := <-resultCh
	portVal, ok := res["port"].(float64)
	if !ok {
		t.Fatalf("port field missing or wrong type: %v", res["port"])
	}
	p := int(portVal)
	if p <= 0 || p > 65535 {
		t.Errorf("expected valid port 1-65535, got %d", p)
	}
}
