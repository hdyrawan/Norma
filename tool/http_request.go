package tool

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Autumn-27/norma/permission"
)

const httpBodyLimit = 100 * 1024 // 100 KB

var uaPresets = map[string]string{
	"chrome":  "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36",
	"firefox": "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:132.0) Gecko/20100101 Firefox/132.0",
	"safari":  "Mozilla/5.0 (Macintosh; Intel Mac OS X 14_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15",
	"go":      "Go-http-client/1.1",
}

// NewHttpRequest builds the HttpRequest tool: make an HTTP request from inside
// the agent loop without spawning curl. Host can gate by domain, method, or URL
// pattern in CanUseTool.
func NewHttpRequest() CoreTool {
	return Build(Spec{
		Name:        "HttpRequest",
		Description: "Makes an HTTP request and returns status, headers, and body. Supports UA presets that look like a browser. Host can gate requests in CanUseTool.",
		Schema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"url":              map[string]any{"type": "string", "description": "Full URL including scheme."},
				"method":           map[string]any{"type": "string", "enum": []any{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"}, "description": "HTTP method (default GET)."},
				"headers":          map[string]any{"type": "object", "description": "Key-value header map merged on top of defaults."},
				"body":             map[string]any{"type": "string", "description": "Request body. Ignored for GET/HEAD."},
				"timeout_ms":       map[string]any{"type": "integer", "description": "Timeout in ms (default 15000, max 60000)."},
				"follow_redirects": map[string]any{"type": "boolean", "description": "Follow redirects (default true)."},
				"ua_preset":        map[string]any{"type": "string", "enum": []any{"chrome", "firefox", "safari", "go", "custom"}, "description": "UA preset (default chrome)."},
			},
			"required": []any{"url"},
		},
		Permissions: func(_ context.Context, input json.RawMessage, _ permission.Context) permission.Decision {
			var in struct {
				URL    string `json:"url"`
				Method string `json:"method"`
			}
			_ = json.Unmarshal(input, &in)
			method := in.Method
			if method == "" {
				method = "GET"
			}
			return permission.AskUser("HTTP " + method + " " + in.URL)
		},
		Run: runHttpRequest,
	})
}

func runHttpRequest(ctx context.Context, input json.RawMessage, tc *ToolContext) (Result, error) {
	var in struct {
		URL             string            `json:"url"`
		Method          string            `json:"method"`
		Headers         map[string]string `json:"headers"`
		Body            string            `json:"body"`
		TimeoutMS       int               `json:"timeout_ms"`
		FollowRedirects *bool             `json:"follow_redirects"`
		UAPreset        string            `json:"ua_preset"`
	}
	if err := json.Unmarshal(input, &in); err != nil {
		return Result{}, err
	}
	if strings.TrimSpace(in.URL) == "" {
		return Errorf("Error: url is required"), nil
	}
	if in.Method == "" {
		in.Method = "GET"
	}
	if in.UAPreset == "" {
		in.UAPreset = "chrome"
	}
	if in.UAPreset == "custom" {
		if _, ok := in.Headers["User-Agent"]; !ok {
			return Errorf("Error: ua_preset 'custom' requires headers[User-Agent]"), nil
		}
	} else if _, ok := uaPresets[in.UAPreset]; !ok {
		return Errorf(fmt.Sprintf("Error: unknown ua_preset %q", in.UAPreset)), nil
	}

	timeout := 15 * time.Second
	if in.TimeoutMS > 0 {
		timeout = time.Duration(in.TimeoutMS) * time.Millisecond
		if timeout > 60*time.Second {
			timeout = 60 * time.Second
		}
	}

	var redirects []string
	followRedirects := true
	if in.FollowRedirects != nil {
		followRedirects = *in.FollowRedirects
	}

	client := &http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if !followRedirects {
				return http.ErrUseLastResponse
			}
			redirects = append(redirects, req.URL.String())
			if len(via) >= 10 {
				return fmt.Errorf("too many redirects")
			}
			return nil
		},
	}

	var bodyReader io.Reader
	if in.Body != "" && in.Method != "GET" && in.Method != "HEAD" {
		bodyReader = strings.NewReader(in.Body)
	}

	req, err := http.NewRequestWithContext(ctx, in.Method, in.URL, bodyReader)
	if err != nil {
		return Errorf(fmt.Sprintf("Error building request: %v", err)), nil
	}

	// Default headers
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "en-US,en;q=0.5")
	req.Header.Set("Accept-Encoding", "gzip, deflate, br")
	if in.UAPreset != "custom" {
		req.Header.Set("User-Agent", uaPresets[in.UAPreset])
	}
	// User headers override defaults
	for k, v := range in.Headers {
		req.Header.Set(k, v)
	}

	resp, err := client.Do(req)
	if err != nil {
		if urlErr, ok := err.(*url.Error); ok && urlErr.Timeout() {
			return Errorf("Error: request timed out"), nil
		}
		return Errorf(fmt.Sprintf("Error: %v", err)), nil
	}
	defer resp.Body.Close()

	var bodyBytes []byte
	truncated := false

	var reader io.Reader = resp.Body
	if resp.Header.Get("Content-Encoding") == "gzip" {
		gr, gerr := gzip.NewReader(resp.Body)
		if gerr == nil {
			defer gr.Close()
			reader = gr
		}
	}
	limited := io.LimitReader(reader, int64(httpBodyLimit)+1)
	bodyBytes, err = io.ReadAll(limited)
	if err != nil {
		return Errorf(fmt.Sprintf("Error reading response body: %v", err)), nil
	}
	if len(bodyBytes) > httpBodyLimit {
		bodyBytes = bodyBytes[:httpBodyLimit]
		truncated = true
	}

	respHeaders := make(map[string]string)
	for k := range resp.Header {
		respHeaders[k] = resp.Header.Get(k)
	}

	out := map[string]any{
		"status":         resp.StatusCode,
		"status_text":    resp.Status,
		"headers":        respHeaders,
		"body":           string(bodyBytes),
		"body_truncated": truncated,
		"redirects":      redirects,
	}
	b, _ := json.Marshal(out)
	return Text(string(b)), nil
}
