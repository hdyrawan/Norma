package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/Autumn-27/norma/permission"
)

// NewWebhookListen builds the WebhookListen tool: spin up an ephemeral HTTP
// listener, capture one inbound request, then shut down.
func NewWebhookListen() CoreTool {
	return Build(Spec{
		Name:        "WebhookListen",
		Description: "Start a temporary HTTP server on a local port, wait for one incoming request, return its method, path, headers, and body. The server shuts down after the first request or the timeout.",
		Schema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"port":            map[string]any{"type": "integer", "description": "TCP port to listen on. Use 0 to let the OS pick a free port (recommended)."},
				"path":            map[string]any{"type": "string", "description": "URL path to match, e.g. '/callback'. Default '/' (match any path)."},
				"timeout_seconds": map[string]any{"type": "integer", "description": "Seconds to wait for a request before giving up. Default 30, max 300."},
				"max_body_bytes":  map[string]any{"type": "integer", "description": "Max request body bytes to capture. Default 65536 (64 KB)."},
			},
		},
		Permissions: func(_ context.Context, _ json.RawMessage, _ permission.Context) permission.Decision {
			return permission.AskUser("listen for inbound HTTP request")
		},
		Run: runWebhookListen,
	})
}

type webhookResult struct {
	Port     int                 `json:"port"`
	Method   string              `json:"method,omitempty"`
	Path     string              `json:"path,omitempty"`
	Headers  map[string][]string `json:"headers,omitempty"`
	Body     string              `json:"body,omitempty"`
	TimedOut bool                `json:"timed_out"`
}

func runWebhookListen(ctx context.Context, input json.RawMessage, _ *ToolContext) (Result, error) {
	var in struct {
		Port           int    `json:"port"`
		Path           string `json:"path"`
		TimeoutSeconds int    `json:"timeout_seconds"`
		MaxBodyBytes   int    `json:"max_body_bytes"`
	}
	if err := json.Unmarshal(input, &in); err != nil {
		return Result{}, err
	}

	// Apply defaults.
	if in.Path == "" {
		in.Path = "/"
	}
	if in.TimeoutSeconds <= 0 {
		in.TimeoutSeconds = 30
	} else if in.TimeoutSeconds > 300 {
		in.TimeoutSeconds = 300
	}
	if in.MaxBodyBytes <= 0 {
		in.MaxBodyBytes = 65536
	}

	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", in.Port))
	if err != nil {
		return Errorf(fmt.Sprintf("Error: listen failed: %v", err)), nil
	}

	actualPort := ln.Addr().(*net.TCPAddr).Port

	type capture struct {
		method  string
		path    string
		headers map[string][]string
		body    string
	}
	done := make(chan capture, 1)

	mux := http.NewServeMux()
	mux.HandleFunc(in.Path, func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, _ := io.ReadAll(io.LimitReader(r.Body, int64(in.MaxBodyBytes)))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"received"}`))

		// Non-blocking send: first request wins.
		select {
		case done <- capture{
			method:  r.Method,
			path:    r.URL.RequestURI(),
			headers: map[string][]string(r.Header),
			body:    string(bodyBytes),
		}:
		default:
		}
	})

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		_ = srv.Serve(ln) // returns ErrServerClosed on Shutdown
	}()

	timeoutCtx, cancel := context.WithTimeout(ctx, time.Duration(in.TimeoutSeconds)*time.Second)
	defer cancel()

	var res webhookResult
	res.Port = actualPort

	select {
	case cap := <-done:
		res.Method = cap.method
		res.Path = cap.path
		res.Headers = cap.headers
		res.Body = cap.body
		res.TimedOut = false
	case <-timeoutCtx.Done():
		res.TimedOut = true
	}

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer shutdownCancel()
	_ = srv.Shutdown(shutdownCtx)

	b, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		return Result{}, err
	}
	return Text(string(b)), nil
}
