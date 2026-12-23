package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Autumn-27/norma/permission"
)

const portScanMaxPorts = 1024

// NewPortScan builds the PortScan tool: TCP connect scan without raw sockets.
// Host gates via CanUseTool.
func NewPortScan() CoreTool {
	return Build(Spec{
		Name:        "PortScan",
		Description: "TCP connect scan against one or more hosts/ports using net.DialTimeout. No raw sockets. Max 1024 ports per call.",
		Schema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"targets":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "List of 'host:port' or 'host:start-end' range strings."},
				"timeout_ms":  map[string]any{"type": "integer", "description": "Per-port timeout in ms (default 2000, max 10000)."},
				"concurrency": map[string]any{"type": "integer", "description": "Max concurrent probes (default 50, max 200)."},
			},
			"required": []any{"targets"},
		},
		Permissions: func(_ context.Context, input json.RawMessage, _ permission.Context) permission.Decision {
			var in struct {
				Targets []string `json:"targets"`
			}
			_ = json.Unmarshal(input, &in)
			return permission.AskUser("port scan: " + strings.Join(in.Targets, ", "))
		},
		Run: runPortScan,
	})
}

// expandTarget expands "host:port" or "host:start-end" into individual "host:port" strings.
func expandTarget(target string) ([]string, error) {
	lastColon := strings.LastIndex(target, ":")
	if lastColon < 0 {
		return nil, fmt.Errorf("invalid target %q: missing port", target)
	}
	host := target[:lastColon]
	portSpec := target[lastColon+1:]
	if idx := strings.Index(portSpec, "-"); idx >= 0 {
		startStr := portSpec[:idx]
		endStr := portSpec[idx+1:]
		start, err := strconv.Atoi(startStr)
		if err != nil {
			return nil, fmt.Errorf("invalid port range start %q in %q", startStr, target)
		}
		end, err := strconv.Atoi(endStr)
		if err != nil {
			return nil, fmt.Errorf("invalid port range end %q in %q", endStr, target)
		}
		if start > end || start < 1 || end > 65535 {
			return nil, fmt.Errorf("invalid port range %d-%d in %q", start, end, target)
		}
		var out []string
		for p := start; p <= end; p++ {
			out = append(out, fmt.Sprintf("%s:%d", host, p))
		}
		return out, nil
	}
	// single port
	p, err := strconv.Atoi(portSpec)
	if err != nil {
		return nil, fmt.Errorf("invalid port %q in %q", portSpec, target)
	}
	if p < 1 || p > 65535 {
		return nil, fmt.Errorf("port %d out of range in %q", p, target)
	}
	return []string{fmt.Sprintf("%s:%d", host, p)}, nil
}

func runPortScan(ctx context.Context, input json.RawMessage, _ *ToolContext) (Result, error) {
	var in struct {
		Targets     []string `json:"targets"`
		TimeoutMS   int      `json:"timeout_ms"`
		Concurrency int      `json:"concurrency"`
	}
	if err := json.Unmarshal(input, &in); err != nil {
		return Result{}, err
	}
	if len(in.Targets) == 0 {
		return Errorf("Error: targets is required"), nil
	}

	timeout := 2 * time.Second
	if in.TimeoutMS > 0 {
		timeout = time.Duration(in.TimeoutMS) * time.Millisecond
		if timeout > 10*time.Second {
			timeout = 10 * time.Second
		}
	}
	concurrency := 50
	if in.Concurrency > 0 {
		concurrency = in.Concurrency
		if concurrency > 200 {
			concurrency = 200
		}
	}

	// Expand all targets
	var allAddrs []string
	for _, t := range in.Targets {
		expanded, err := expandTarget(t)
		if err != nil {
			return Errorf(fmt.Sprintf("Error: %v", err)), nil
		}
		allAddrs = append(allAddrs, expanded...)
	}
	if len(allAddrs) > portScanMaxPorts {
		return Errorf(fmt.Sprintf("Error: too many ports (%d); max is %d per call", len(allAddrs), portScanMaxPorts)), nil
	}

	type scanResult struct {
		addr string
		open bool
		err  string
	}
	results := make([]scanResult, len(allAddrs))
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup

	for i, addr := range allAddrs {
		wg.Add(1)
		go func(idx int, a string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				results[idx] = scanResult{addr: a, err: "context cancelled"}
				return
			}
			defer func() { <-sem }()
			conn, err := net.DialTimeout("tcp", a, timeout)
			if err != nil {
				results[idx] = scanResult{addr: a, open: false}
			} else {
				conn.Close()
				results[idx] = scanResult{addr: a, open: true}
			}
		}(i, addr)
	}
	wg.Wait()

	var open, closed, errors []string
	for _, r := range results {
		if r.err != "" {
			errors = append(errors, r.addr+": "+r.err)
		} else if r.open {
			open = append(open, r.addr)
		} else {
			closed = append(closed, r.addr)
		}
	}

	out := map[string]any{
		"open":   open,
		"closed": closed,
		"errors": errors,
	}
	if open == nil {
		out["open"] = []string{}
	}
	if closed == nil {
		out["closed"] = []string{}
	}
	if errors == nil {
		out["errors"] = []string{}
	}
	b, _ := json.Marshal(out)
	return Text(string(b)), nil
}
