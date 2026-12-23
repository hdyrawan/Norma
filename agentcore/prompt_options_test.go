package agentcore

import (
	"context"
	"iter"
	"sync/atomic"
	"testing"
	"unsafe"

	"github.com/Autumn-27/norma/harness"
	"github.com/Autumn-27/norma/llm"
)

// storePtr atomically stores a pointer via unsafe so we can capture *float64.
func storePtr[T any](dst **T, v *T) { atomic.StorePointer((*unsafe.Pointer)(unsafe.Pointer(dst)), unsafe.Pointer(v)) }
func loadPtr[T any](src **T) *T     { return (*T)(atomic.LoadPointer((*unsafe.Pointer)(unsafe.Pointer(src)))) }

func makeCapturingCallModel(captureMaxTokens *int, captureTemp **float64) func(context.Context, llm.CompletionRequest) iter.Seq2[llm.StreamEvent, error] {
	return func(_ context.Context, req llm.CompletionRequest) iter.Seq2[llm.StreamEvent, error] {
		atomic.StoreInt32((*int32)(unsafe.Pointer(captureMaxTokens)), int32(req.MaxTokens))
		storePtr(captureTemp, req.Temperature)
		return func(yield func(llm.StreamEvent, error) bool) {
			for _, ev := range textTurn("ok") {
				if !yield(ev, nil) {
					return
				}
			}
		}
	}
}

func TestPromptOptionWithMaxTokens(t *testing.T) {
	var capturedMaxTokens int
	var capturedTemp *float64
	callModel := makeCapturingCallModel(&capturedMaxTokens, &capturedTemp)

	sess := NewSession(Options{
		MaxTokens: 1000,
		Deps:      harness.QueryDeps{CallModel: callModel},
	})
	defer sess.Close()

	for _, err := range sess.Prompt(context.Background(), "hi", WithMaxTokens(512)) {
		if err != nil {
			t.Fatal(err)
		}
	}
	if capturedMaxTokens != 512 {
		t.Errorf("expected MaxTokens 512, got %d", capturedMaxTokens)
	}
}

func TestPromptOptionWithTemperature(t *testing.T) {
	var capturedMaxTokens int
	var capturedTemp *float64
	callModel := makeCapturingCallModel(&capturedMaxTokens, &capturedTemp)

	sess := NewSession(Options{
		Deps: harness.QueryDeps{CallModel: callModel},
	})
	defer sess.Close()

	for _, err := range sess.Prompt(context.Background(), "hi", WithTemperature(0.9)) {
		if err != nil {
			t.Fatal(err)
		}
	}
	got := loadPtr(&capturedTemp)
	if got == nil || *got != 0.9 {
		t.Errorf("expected Temperature 0.9, got %v", got)
	}
}

func TestPromptOptionDoesNotPersist(t *testing.T) {
	var capturedMaxTokens int
	var capturedTemp *float64
	callModel := makeCapturingCallModel(&capturedMaxTokens, &capturedTemp)

	sess := NewSession(Options{
		MaxTokens: 1000,
		Deps:      harness.QueryDeps{CallModel: callModel},
	})
	defer sess.Close()

	// First call with override.
	for _, err := range sess.Prompt(context.Background(), "turn1", WithMaxTokens(256)) {
		if err != nil {
			t.Fatal(err)
		}
	}

	// Second call without override — must revert to session default.
	for _, err := range sess.Prompt(context.Background(), "turn2") {
		if err != nil {
			t.Fatal(err)
		}
	}
	if capturedMaxTokens != 1000 {
		t.Errorf("override persisted: expected 1000, got %d", capturedMaxTokens)
	}
}

func TestPromptOptionBackwardCompat(t *testing.T) {
	var capturedMaxTokens int
	var capturedTemp *float64
	callModel := makeCapturingCallModel(&capturedMaxTokens, &capturedTemp)

	sess := NewSession(Options{
		MaxTokens: 2000,
		Deps:      harness.QueryDeps{CallModel: callModel},
	})
	defer sess.Close()

	var got string
	for ev, err := range sess.Prompt(context.Background(), "hi") {
		if err != nil {
			t.Fatal(err)
		}
		if ev.Kind == harness.KindResult && ev.Terminal != nil {
			got = ev.Terminal.Text
		}
	}
	if got == "" {
		t.Error("expected non-empty result")
	}
	if capturedMaxTokens != 2000 {
		t.Errorf("expected session MaxTokens 2000, got %d", capturedMaxTokens)
	}
}
