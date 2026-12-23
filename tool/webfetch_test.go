package tool

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestWebFetchHTML(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<html><head><title>Test</title></head><body>
<h1>Hello World</h1>
<p>Some text here.</p>
<script>alert(1); var secret="xss";</script>
</body></html>`))
	}))
	defer srv.Close()

	tool := NewWebFetch(WebFetchConfig{})
	input, _ := json.Marshal(map[string]any{"url": srv.URL})
	res, err := tool.Call(context.Background(), input, nil)
	if err != nil {
		t.Fatal(err)
	}
	out := res.Flatten()
	if strings.Contains(out, "<") && strings.Contains(out, ">") {
		t.Errorf("HTML tags still present in output: %q", out)
	}
	if strings.Contains(out, "alert(1)") || strings.Contains(out, "xss") {
		t.Errorf("script content leaked into output: %q", out)
	}
	if !strings.Contains(out, "Hello World") {
		t.Errorf("heading text missing from output: %q", out)
	}
}

func TestWebFetchUA(t *testing.T) {
	var gotUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Get("User-Agent")
		w.Header().Set("Content-Type", "text/plain")
		w.Write([]byte("ok"))
	}))
	defer srv.Close()

	tool := NewWebFetch(WebFetchConfig{})
	input, _ := json.Marshal(map[string]any{"url": srv.URL})
	_, err := tool.Call(context.Background(), input, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(gotUA, "Chrome") {
		t.Errorf("expected Chrome browser UA, got %q", gotUA)
	}
}

func TestWebFetchPlainText(t *testing.T) {
	body := "plain text content here"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Write([]byte(body))
	}))
	defer srv.Close()

	tool := NewWebFetch(WebFetchConfig{})
	input, _ := json.Marshal(map[string]any{"url": srv.URL})
	res, err := tool.Call(context.Background(), input, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Flatten(), body) {
		t.Errorf("expected plain text %q in output %q", body, res.Flatten())
	}
}

func TestWebFetchJSON(t *testing.T) {
	body := `{"key":"value","num":42}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(body))
	}))
	defer srv.Close()

	tool := NewWebFetch(WebFetchConfig{})
	input, _ := json.Marshal(map[string]any{"url": srv.URL})
	res, err := tool.Call(context.Background(), input, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Flatten(), `"key"`) {
		t.Errorf("expected JSON content in output, got %q", res.Flatten())
	}
}

func TestWebFetchHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(404)
		w.Write([]byte(`<html><body><h1>Not Found</h1></body></html>`))
	}))
	defer srv.Close()

	tool := NewWebFetch(WebFetchConfig{})
	input, _ := json.Marshal(map[string]any{"url": srv.URL})
	res, err := tool.Call(context.Background(), input, nil)
	if err != nil {
		t.Fatal(err)
	}
	out := res.Flatten()
	if !strings.Contains(out, "404") {
		t.Errorf("expected 404 in output, got %q", out)
	}
}

func TestWebFetchRedirect(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/final", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Write([]byte("redirect target content"))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/final", http.StatusFound)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	tool := NewWebFetch(WebFetchConfig{})
	input, _ := json.Marshal(map[string]any{"url": srv.URL + "/"})
	res, err := tool.Call(context.Background(), input, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Flatten(), "redirect target content") {
		t.Errorf("expected redirect target content in output, got %q", res.Flatten())
	}
}

func TestWebFetchInvalidURL(t *testing.T) {
	tool := NewWebFetch(WebFetchConfig{})
	input, _ := json.Marshal(map[string]any{"url": "not-a-url"})
	res, err := tool.Call(context.Background(), input, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(res.Flatten(), "Error") {
		t.Errorf("expected Error prefix, got %q", res.Flatten())
	}
}

func TestWebFetchTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(5 * time.Second)
		w.Write([]byte("too late"))
	}))
	defer srv.Close()

	tool := NewWebFetch(WebFetchConfig{})
	// Use a context with tight deadline rather than timeout_seconds (existing webfetch uses ctx timeout internally)
	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
	defer cancel()
	input, _ := json.Marshal(map[string]any{"url": srv.URL})
	res, err := tool.Call(ctx, input, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(res.Flatten(), "Error") {
		t.Errorf("expected Error on timeout, got %q", res.Flatten())
	}
}
