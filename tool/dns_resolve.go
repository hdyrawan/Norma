package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/Autumn-27/norma/permission"
)

// NewDnsResolve builds the DnsResolve tool: resolve DNS records without
// requiring dig/nslookup on the host.
func NewDnsResolve() CoreTool {
	return Build(Spec{
		Name:        "DnsResolve",
		Description: "Resolve DNS records (A, AAAA, MX, TXT, CNAME, NS, PTR, ALL) without dig/nslookup. Optionally uses a custom resolver address.",
		Schema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"host":        map[string]any{"type": "string", "description": "Hostname to resolve."},
				"type":        map[string]any{"type": "string", "enum": []any{"A", "AAAA", "MX", "TXT", "CNAME", "NS", "PTR", "ALL"}, "description": "Record type (default A)."},
				"resolver":    map[string]any{"type": "string", "description": "Optional custom resolver, e.g. '8.8.8.8:53'."},
				"timeout_ms":  map[string]any{"type": "integer", "description": "Timeout in ms (default 5000)."},
			},
			"required": []any{"host"},
		},
		ReadOnly:   always,
		Concurrent: always,
		Permissions: func(_ context.Context, input json.RawMessage, _ permission.Context) permission.Decision {
			var in struct {
				Host string `json:"host"`
				Type string `json:"type"`
			}
			_ = json.Unmarshal(input, &in)
			t := in.Type
			if t == "" {
				t = "A"
			}
			return permission.AskUser("DNS " + t + " " + in.Host)
		},
		Run: runDnsResolve,
	})
}

func makeResolver(resolverAddr string, timeout time.Duration) *net.Resolver {
	if resolverAddr == "" {
		return &net.Resolver{PreferGo: true}
	}
	addr := resolverAddr
	if !strings.Contains(addr, ":") {
		addr += ":53"
	}
	return &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			d := net.Dialer{Timeout: timeout}
			return d.DialContext(ctx, "udp", addr)
		},
	}
}

func runDnsResolve(ctx context.Context, input json.RawMessage, _ *ToolContext) (Result, error) {
	var in struct {
		Host       string `json:"host"`
		Type       string `json:"type"`
		Resolver   string `json:"resolver"`
		TimeoutMS  int    `json:"timeout_ms"`
	}
	if err := json.Unmarshal(input, &in); err != nil {
		return Result{}, err
	}
	if strings.TrimSpace(in.Host) == "" {
		return Errorf("Error: host is required"), nil
	}
	if in.Type == "" {
		in.Type = "A"
	}
	timeout := 5 * time.Second
	if in.TimeoutMS > 0 {
		timeout = time.Duration(in.TimeoutMS) * time.Millisecond
	}
	tctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	resolver := makeResolver(in.Resolver, timeout)
	resolverUsed := "system"
	if in.Resolver != "" {
		resolverUsed = in.Resolver
	}

	if in.Type == "ALL" {
		return runDnsAll(tctx, in.Host, resolver, resolverUsed)
	}

	records, err := lookupByType(tctx, resolver, in.Host, in.Type)
	if err != nil {
		return Errorf(fmt.Sprintf("Error: DNS %s %s: %v", in.Type, in.Host, err)), nil
	}
	out := map[string]any{
		"host":          in.Host,
		"type":          in.Type,
		"records":       records,
		"resolver_used": resolverUsed,
	}
	b, _ := json.Marshal(out)
	return Text(string(b)), nil
}

var dnsAllTypes = []string{"A", "AAAA", "MX", "TXT", "CNAME", "NS"}

func runDnsAll(ctx context.Context, host string, resolver *net.Resolver, resolverUsed string) (Result, error) {
	type typeResult struct {
		t       string
		records []string
		err     error
	}
	ch := make(chan typeResult, len(dnsAllTypes))
	var wg sync.WaitGroup
	for _, t := range dnsAllTypes {
		wg.Add(1)
		go func(recordType string) {
			defer wg.Done()
			recs, err := lookupByType(ctx, resolver, host, recordType)
			ch <- typeResult{t: recordType, records: recs, err: err}
		}(t)
	}
	go func() { wg.Wait(); close(ch) }()

	byType := make(map[string][]string)
	for r := range ch {
		if r.err == nil && len(r.records) > 0 {
			byType[r.t] = r.records
		}
	}
	out := map[string]any{
		"host":            host,
		"type":            "ALL",
		"records_by_type": byType,
		"resolver_used":   resolverUsed,
	}
	b, _ := json.Marshal(out)
	return Text(string(b)), nil
}

func lookupByType(ctx context.Context, r *net.Resolver, host, t string) ([]string, error) {
	switch t {
	case "A":
		addrs, err := r.LookupHost(ctx, host)
		if err != nil {
			return nil, err
		}
		var out []string
		for _, a := range addrs {
			ip := net.ParseIP(a)
			if ip != nil && ip.To4() != nil {
				out = append(out, a)
			}
		}
		return out, nil
	case "AAAA":
		addrs, err := r.LookupHost(ctx, host)
		if err != nil {
			return nil, err
		}
		var out []string
		for _, a := range addrs {
			ip := net.ParseIP(a)
			if ip != nil && ip.To4() == nil && ip.To16() != nil {
				out = append(out, a)
			}
		}
		return out, nil
	case "MX":
		records, err := r.LookupMX(ctx, host)
		if err != nil {
			return nil, err
		}
		var out []string
		for _, mx := range records {
			out = append(out, fmt.Sprintf("%d %s", mx.Pref, mx.Host))
		}
		return out, nil
	case "TXT":
		records, err := r.LookupTXT(ctx, host)
		if err != nil {
			return nil, err
		}
		return records, nil
	case "CNAME":
		cname, err := r.LookupCNAME(ctx, host)
		if err != nil {
			return nil, err
		}
		return []string{cname}, nil
	case "NS":
		records, err := r.LookupNS(ctx, host)
		if err != nil {
			return nil, err
		}
		var out []string
		for _, ns := range records {
			out = append(out, ns.Host)
		}
		return out, nil
	case "PTR":
		names, err := r.LookupAddr(ctx, host)
		if err != nil {
			return nil, err
		}
		return names, nil
	default:
		return nil, fmt.Errorf("unknown record type %q", t)
	}
}
