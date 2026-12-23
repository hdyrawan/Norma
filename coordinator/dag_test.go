package coordinator

import (
	"context"
	"fmt"
	"iter"
	"strings"
	"testing"

	"github.com/Autumn-27/norma/llm"
	"github.com/Autumn-27/norma/permission"
	"github.com/Autumn-27/norma/tool"
)

// selectiveProvider wraps echoProvider but returns a stream error for prompts
// containing the failOn substring.
type selectiveProvider struct {
	echo   echoProvider
	failOn string
}

func (p *selectiveProvider) Stream(_ context.Context, req llm.CompletionRequest) iter.Seq2[llm.StreamEvent, error] {
	last := ""
	if n := len(req.Messages); n > 0 {
		last = req.Messages[n-1].Text()
	}
	if p.failOn != "" && strings.Contains(last, p.failOn) {
		return func(yield func(llm.StreamEvent, error) bool) {
			yield(llm.StreamEvent{}, fmt.Errorf("simulated failure for %q", p.failOn))
		}
	}
	return p.echo.Stream(context.Background(), req)
}

func (p *selectiveProvider) Complete(ctx context.Context, req llm.CompletionRequest) (llm.Message, string, llm.Usage, error) {
	return accumulateStream(ctx, p, req)
}

func newDAGConfig(prov llm.Provider) *Config {
	return &Config{
		Provider:       prov,
		WorkerTools:    tool.NewRegistry(tool.DefaultTools()...),
		PermissionMode: permission.ModeBypass,
		MaxParallel:    4,
	}
}

func TestValidateDAG(t *testing.T) {
	tests := []struct {
		name    string
		tasks   []TaskDef
		wantErr string
	}{
		{"empty", nil, ""},
		{"valid chain", []TaskDef{
			{Name: "a", Prompt: "a"},
			{Name: "b", Prompt: "b", Deps: []string{"a"}},
		}, ""},
		{"empty name", []TaskDef{{Name: "", Prompt: "x"}}, "empty name"},
		{"duplicate", []TaskDef{
			{Name: "a", Prompt: "a"},
			{Name: "a", Prompt: "b"},
		}, "duplicate"},
		{"unknown dep", []TaskDef{
			{Name: "a", Prompt: "a", Deps: []string{"z"}},
		}, "unknown"},
		{"self dep", []TaskDef{
			{Name: "a", Prompt: "a", Deps: []string{"a"}},
		}, "itself"},
		{"cycle", []TaskDef{
			{Name: "a", Prompt: "a", Deps: []string{"b"}},
			{Name: "b", Prompt: "b", Deps: []string{"a"}},
		}, "cycle"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateDAG(tt.tasks)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("want error containing %q, got %v", tt.wantErr, err)
			}
		})
	}
}

func TestRunDAGLinearChain(t *testing.T) {
	tasks := []TaskDef{
		{Name: "a", Prompt: "step-a"},
		{Name: "b", Prompt: "step-b", Deps: []string{"a"}},
		{Name: "c", Prompt: "step-c", Deps: []string{"b"}},
	}
	results, err := newDAGConfig(&echoProvider{}).RunDAG(context.Background(), tasks)
	if err != nil {
		t.Fatalf("RunDAG err: %v", err)
	}
	if len(results) != 3 {
		t.Fatalf("want 3 results, got %d", len(results))
	}
	for i, r := range results {
		if r.Err != nil || r.Skipped {
			t.Fatalf("task %q: err=%v skipped=%v", r.Task, r.Err, r.Skipped)
		}
		if !strings.Contains(r.Output, tasks[i].Prompt) {
			t.Fatalf("task %q output missing prompt %q: %q", r.Task, tasks[i].Prompt, r.Output)
		}
	}
}

func TestRunDAGDiamond(t *testing.T) {
	// A → {B, C} → D
	tasks := []TaskDef{
		{Name: "a", Prompt: "recon"},
		{Name: "b", Prompt: "scan-ports", Deps: []string{"a"}},
		{Name: "c", Prompt: "scan-web", Deps: []string{"a"}},
		{Name: "d", Prompt: "report", Deps: []string{"b", "c"}},
	}
	results, err := newDAGConfig(&echoProvider{}).RunDAG(context.Background(), tasks)
	if err != nil {
		t.Fatalf("RunDAG err: %v", err)
	}
	for _, r := range results {
		if r.Err != nil || r.Skipped {
			t.Fatalf("task %q: err=%v skipped=%v", r.Task, r.Err, r.Skipped)
		}
	}
}

func TestRunDAGSkipOnFailure(t *testing.T) {
	// A (fails) → B → C; D (independent, succeeds)
	tasks := []TaskDef{
		{Name: "a", Prompt: "step-a"},
		{Name: "b", Prompt: "step-b", Deps: []string{"a"}},
		{Name: "c", Prompt: "step-c", Deps: []string{"b"}},
		{Name: "d", Prompt: "step-d"},
	}
	results, err := newDAGConfig(&selectiveProvider{failOn: "step-a"}).RunDAG(context.Background(), tasks)
	if err != nil {
		t.Fatalf("RunDAG err: %v", err)
	}
	byName := make(map[string]DAGResult, len(results))
	for _, r := range results {
		byName[r.Task] = r
	}
	if byName["a"].Err == nil {
		t.Fatal("expected task a to fail")
	}
	if !byName["b"].Skipped {
		t.Fatal("expected task b to be skipped")
	}
	if !byName["c"].Skipped {
		t.Fatal("expected task c to be skipped (transitive)")
	}
	if byName["d"].Err != nil || byName["d"].Skipped {
		t.Fatalf("task d should succeed independently: err=%v skipped=%v", byName["d"].Err, byName["d"].Skipped)
	}
}

func TestRunDAGResultOrder(t *testing.T) {
	tasks := []TaskDef{
		{Name: "x", Prompt: "px"},
		{Name: "y", Prompt: "py"},
		{Name: "z", Prompt: "pz", Deps: []string{"x", "y"}},
	}
	results, err := newDAGConfig(&echoProvider{}).RunDAG(context.Background(), tasks)
	if err != nil {
		t.Fatalf("RunDAG err: %v", err)
	}
	want := []string{"x", "y", "z"}
	for i, r := range results {
		if r.Task != want[i] {
			t.Fatalf("result[%d]: want task=%q got=%q", i, want[i], r.Task)
		}
	}
}
