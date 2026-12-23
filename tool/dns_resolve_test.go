package tool

import (
	"context"
	"encoding/json"
	"testing"
)

func TestDnsResolve_InvalidHost(t *testing.T) {
	tool := NewDnsResolve()
	input, _ := json.Marshal(map[string]any{"host": "this.host.does.not.exist.invalid.", "timeout_ms": 2000})
	res, err := tool.Call(context.Background(), input, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Should be an error result (DNS failure), not a Go error
	if !res.IsError {
		t.Errorf("expected error result for invalid host, got: %s", res.Flatten())
	}
}

func TestDnsResolve_EmptyHost(t *testing.T) {
	tool := NewDnsResolve()
	input, _ := json.Marshal(map[string]any{"host": ""})
	res, err := tool.Call(context.Background(), input, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError {
		t.Error("expected error for empty host")
	}
}

func TestDnsResolve_DefaultType(t *testing.T) {
	// Use localhost which is always resolvable
	tool := NewDnsResolve()
	input, _ := json.Marshal(map[string]any{"host": "localhost", "timeout_ms": 2000})
	res, err := tool.Call(context.Background(), input, nil)
	if err != nil {
		t.Fatal(err)
	}
	// localhost may or may not resolve depending on /etc/hosts, just check output is valid JSON
	if !res.IsError {
		var out map[string]any
		if err := json.Unmarshal([]byte(res.Flatten()), &out); err != nil {
			t.Fatalf("output not JSON: %v — output: %s", err, res.Flatten())
		}
		if out["type"] != "A" {
			t.Errorf("expected type=A, got %v", out["type"])
		}
	}
}

func TestDnsResolve_ALLType_OutputStructure(t *testing.T) {
	// Use a deliberately invalid host so the test is fast (all types fail),
	// but still exercises the ALL code path and output structure.
	tool := NewDnsResolve()
	input, _ := json.Marshal(map[string]any{"host": "localhost", "type": "ALL", "timeout_ms": 2000})
	res, err := tool.Call(context.Background(), input, nil)
	if err != nil {
		t.Fatal(err)
	}
	// ALL should always return JSON (even if records_by_type is empty)
	if !res.IsError {
		var out map[string]any
		if err := json.Unmarshal([]byte(res.Flatten()), &out); err != nil {
			t.Fatalf("ALL output not JSON: %v", err)
		}
		if out["type"] != "ALL" {
			t.Errorf("expected type=ALL, got %v", out["type"])
		}
		if _, ok := out["records_by_type"]; !ok {
			t.Error("missing records_by_type key")
		}
	}
}
