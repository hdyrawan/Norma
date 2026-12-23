package tool

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHttpRequest_GETWithChromeUA(t *testing.T) {
	var gotUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Get("User-Agent")
		w.WriteHeader(200)
		w.Write([]byte("hello"))
	}))
	defer srv.Close()

	tool := NewHttpRequest()
	input, _ := json.Marshal(map[string]any{"url": srv.URL, "ua_preset": "chrome"})
	res, err := tool.Call(context.Background(), input, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		t.Fatalf("unexpected error: %s", res.Flatten())
	}
	if !strings.Contains(gotUA, "Chrome") {
		t.Errorf("expected Chrome UA, got %q", gotUA)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(res.Flatten()), &out); err != nil {
		t.Fatal("output not JSON:", err)
	}
	if int(out["status"].(float64)) != 200 {
		t.Errorf("expected status 200, got %v", out["status"])
	}
}

func TestHttpRequest_POST(t *testing.T) {
	var gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(405)
			return
		}
		body, _ := io.ReadAll(r.Body)
		gotBody = string(body)
		w.WriteHeader(201)
	}))
	defer srv.Close()

	tool := NewHttpRequest()
	input, _ := json.Marshal(map[string]any{
		"url":    srv.URL,
		"method": "POST",
		"body":   `{"key":"value"}`,
	})
	res, err := tool.Call(context.Background(), input, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		t.Fatal(res.Flatten())
	}
	if gotBody != `{"key":"value"}` {
		t.Errorf("unexpected body %q", gotBody)
	}
	var out map[string]any
	json.Unmarshal([]byte(res.Flatten()), &out)
	if int(out["status"].(float64)) != 201 {
		t.Errorf("expected 201, got %v", out["status"])
	}
}

func TestHttpRequest_RedirectFollowed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/final", http.StatusFound)
			return
		}
		w.WriteHeader(200)
		w.Write([]byte("final"))
	}))
	defer srv.Close()

	tool := NewHttpRequest()
	input, _ := json.Marshal(map[string]any{"url": srv.URL + "/", "follow_redirects": true})
	res, _ := tool.Call(context.Background(), input, nil)
	var out map[string]any
	json.Unmarshal([]byte(res.Flatten()), &out)
	if int(out["status"].(float64)) != 200 {
		t.Errorf("expected 200 after redirect, got %v", out["status"])
	}
}

func TestHttpRequest_RedirectNotFollowed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/final", http.StatusFound)
	}))
	defer srv.Close()

	tool := NewHttpRequest()
	follow := false
	input, _ := json.Marshal(map[string]any{"url": srv.URL + "/", "follow_redirects": follow})
	res, _ := tool.Call(context.Background(), input, nil)
	var out map[string]any
	json.Unmarshal([]byte(res.Flatten()), &out)
	if int(out["status"].(float64)) != 302 {
		t.Errorf("expected 302 when not following, got %v", out["status"])
	}
}

func TestHttpRequest_Timeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// block until the client disconnects
		<-r.Context().Done()
	}))
	defer srv.Close()

	tool := NewHttpRequest()
	input, _ := json.Marshal(map[string]any{"url": srv.URL, "timeout_ms": 150})
	res, _ := tool.Call(context.Background(), input, nil)
	if !res.IsError {
		t.Error("expected timeout error")
	}
}

func TestHttpRequest_BodyTruncation(t *testing.T) {
	bigBody := strings.Repeat("x", httpBodyLimit+100)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.Write([]byte(bigBody))
	}))
	defer srv.Close()

	tool := NewHttpRequest()
	input, _ := json.Marshal(map[string]any{"url": srv.URL})
	res, _ := tool.Call(context.Background(), input, nil)
	var out map[string]any
	json.Unmarshal([]byte(res.Flatten()), &out)
	if out["body_truncated"] != true {
		t.Errorf("expected body_truncated=true, got %v", out["body_truncated"])
	}
	body := out["body"].(string)
	if len(body) > httpBodyLimit {
		t.Errorf("body exceeds limit: len=%d", len(body))
	}
}

func TestHttpRequest_GzipResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		w.WriteHeader(200)
		gz := gzip.NewWriter(w)
		gz.Write([]byte("compressed content"))
		gz.Close()
	}))
	defer srv.Close()

	tool := NewHttpRequest()
	input, _ := json.Marshal(map[string]any{"url": srv.URL})
	res, _ := tool.Call(context.Background(), input, nil)
	var out map[string]any
	json.Unmarshal([]byte(res.Flatten()), &out)
	if !strings.Contains(fmt.Sprint(out["body"]), "compressed content") {
		t.Errorf("gzip body not decoded: %v", out["body"])
	}
}

func TestHttpRequest_UnknownUAPreset(t *testing.T) {
	tool := NewHttpRequest()
	input, _ := json.Marshal(map[string]any{"url": "http://example.com", "ua_preset": "netscape4"})
	res, _ := tool.Call(context.Background(), input, nil)
	if !res.IsError {
		t.Error("expected error for unknown ua_preset")
	}
}
