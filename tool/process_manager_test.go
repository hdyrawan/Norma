package tool

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestProcessManager_StartAndStatus(t *testing.T) {
	tool := NewProcessManager()

	// Start sleep 60
	input, _ := json.Marshal(map[string]any{"action": "start", "command": "sleep", "args": []string{"60"}})
	res, err := tool.Call(context.Background(), input, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		t.Fatal(res.Flatten())
	}
	var started map[string]any
	json.Unmarshal([]byte(res.Flatten()), &started)
	id := started["id"].(string)
	if id == "" {
		t.Fatal("expected id in start result")
	}

	// Status while running
	input, _ = json.Marshal(map[string]any{"action": "status", "id": id})
	res, _ = tool.Call(context.Background(), input, nil)
	var status map[string]any
	json.Unmarshal([]byte(res.Flatten()), &status)
	if status["running"] != true {
		t.Errorf("expected running=true, got %v", status["running"])
	}

	// Stop it
	input, _ = json.Marshal(map[string]any{"action": "stop", "id": id, "signal": "SIGKILL"})
	res, _ = tool.Call(context.Background(), input, nil)
	if res.IsError {
		t.Fatal("stop:", res.Flatten())
	}

	// Status after stop
	time.Sleep(100 * time.Millisecond)
	input, _ = json.Marshal(map[string]any{"action": "status", "id": id})
	res, _ = tool.Call(context.Background(), input, nil)
	json.Unmarshal([]byte(res.Flatten()), &status)
	if status["running"] != false {
		t.Errorf("expected running=false after stop, got %v", status["running"])
	}
}

func TestProcessManager_List(t *testing.T) {
	tool := NewProcessManager()
	res, _ := tool.Call(context.Background(), mustMarshal(map[string]any{"action": "list"}), nil)
	// Should return a JSON array (may be empty)
	if res.IsError {
		t.Fatal(res.Flatten())
	}
	out := strings.TrimSpace(res.Flatten())
	if !strings.HasPrefix(out, "[") {
		t.Errorf("expected JSON array, got %q", out)
	}
}

func TestProcessManager_UnknownID(t *testing.T) {
	tool := NewProcessManager()
	input, _ := json.Marshal(map[string]any{"action": "status", "id": "nonexistent-id-xyz"})
	res, _ := tool.Call(context.Background(), input, nil)
	if !res.IsError {
		t.Error("expected error for unknown id")
	}
}

func TestProcessManager_StartRequiresCommand(t *testing.T) {
	tool := NewProcessManager()
	input, _ := json.Marshal(map[string]any{"action": "start"})
	res, _ := tool.Call(context.Background(), input, nil)
	if !res.IsError {
		t.Error("expected error when command missing for start")
	}
}
