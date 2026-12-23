package tool

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Autumn-27/norma/permission"
)

// processEntry tracks a managed background process.
type processEntry struct {
	mu       sync.Mutex
	id       string
	pid      int
	cmd      *exec.Cmd
	running  bool
	exitCode *int
	buf      *cappedBuffer
	done     chan struct{}
}

// cappedBuffer is a ring-style buffer capped at maxSize bytes.
type cappedBuffer struct {
	mu      sync.Mutex
	data    []byte
	maxSize int
}

func newCappedBuffer(maxSize int) *cappedBuffer { return &cappedBuffer{maxSize: maxSize} }

func (b *cappedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.data = append(b.data, p...)
	if len(b.data) > b.maxSize {
		b.data = b.data[len(b.data)-b.maxSize:]
	}
	return len(p), nil
}

func (b *cappedBuffer) Tail() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.data)
}

// processRegistry is a package-level store for managed processes.
var processRegistry sync.Map // map[string]*processEntry

// NewProcessManager builds the ProcessManager tool: start, stop, signal,
// and query status of background processes without shell gymnastics.
func NewProcessManager() CoreTool {
	return Build(Spec{
		Name:        "ProcessManager",
		Description: "Start, stop, signal, and query status of background processes. Process IDs persist across tool calls within a session.",
		Schema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"action":  map[string]any{"type": "string", "enum": []any{"start", "stop", "signal", "status", "list"}, "description": "Action to perform."},
				"id":      map[string]any{"type": "string", "description": "Process ID (UUID assigned at start). Required for stop/signal/status."},
				"command": map[string]any{"type": "string", "description": "Command to run. Required for start."},
				"args":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Command arguments."},
				"env":     map[string]any{"type": "object", "description": "Extra env vars for start."},
				"signal":  map[string]any{"type": "string", "enum": []any{"SIGTERM", "SIGKILL", "SIGHUP", "SIGINT"}, "description": "Signal to send (default SIGTERM)."},
			},
			"required": []any{"action"},
		},
		Permissions: func(_ context.Context, input json.RawMessage, _ permission.Context) permission.Decision {
			var in struct {
				Action  string `json:"action"`
				Command string `json:"command"`
				ID      string `json:"id"`
			}
			_ = json.Unmarshal(input, &in)
			target := in.Command
			if target == "" {
				target = in.ID
			}
			return permission.AskUser("process " + in.Action + ": " + target)
		},
		Run: runProcessManager,
	})
}

func runProcessManager(ctx context.Context, input json.RawMessage, _ *ToolContext) (Result, error) {
	var in struct {
		Action  string            `json:"action"`
		ID      string            `json:"id"`
		Command string            `json:"command"`
		Args    []string          `json:"args"`
		Env     map[string]string `json:"env"`
		Signal  string            `json:"signal"`
	}
	if err := json.Unmarshal(input, &in); err != nil {
		return Result{}, err
	}
	switch in.Action {
	case "start":
		return pmStart(ctx, in.Command, in.Args, in.Env)
	case "stop":
		return pmStop(in.ID, in.Signal)
	case "signal":
		return pmSignal(in.ID, in.Signal)
	case "status":
		return pmStatus(in.ID)
	case "list":
		return pmList()
	default:
		return Errorf(fmt.Sprintf("Error: unknown action %q", in.Action)), nil
	}
}

func pmStart(_ context.Context, command string, args []string, env map[string]string) (Result, error) {
	if strings.TrimSpace(command) == "" {
		return Errorf("Error: command is required for start"), nil
	}
	id := generateID()
	buf := newCappedBuffer(64 * 1024)
	cmd := exec.Command(command, args...)
	cmd.Stdout = buf
	cmd.Stderr = buf
	for k, v := range env {
		cmd.Env = append(os.Environ(), k+"="+v)
	}
	if err := cmd.Start(); err != nil {
		return Errorf(fmt.Sprintf("Error starting process: %v", err)), nil
	}
	entry := &processEntry{
		id:      id,
		pid:     cmd.Process.Pid,
		cmd:     cmd,
		running: true,
		buf:     buf,
		done:    make(chan struct{}),
	}
	processRegistry.Store(id, entry)
	go func() {
		err := cmd.Wait()
		entry.mu.Lock()
		entry.running = false
		code := 0
		if err != nil {
			if exitErr, ok := err.(*exec.ExitError); ok {
				code = exitErr.ExitCode()
			}
		}
		entry.exitCode = &code
		entry.mu.Unlock()
		close(entry.done)
	}()
	out := map[string]any{"id": id, "pid": cmd.Process.Pid}
	b, _ := json.Marshal(out)
	return Text(string(b)), nil
}

func pmStop(id, signal string) (Result, error) {
	entry, ok := lookupProcess(id)
	if !ok {
		return Errorf(fmt.Sprintf("Error: unknown process id %q", id)), nil
	}
	entry.mu.Lock()
	running := entry.running
	entry.mu.Unlock()
	if !running {
		return Text(fmt.Sprintf("Process %s already stopped", id)), nil
	}
	if signal == "" {
		signal = "SIGTERM"
	}
	sig := parseSignal(signal)
	_ = entry.cmd.Process.Signal(sig)
	select {
	case <-entry.done:
	case <-time.After(5 * time.Second):
		_ = entry.cmd.Process.Kill()
		<-entry.done
	}
	entry.mu.Lock()
	code := -1
	if entry.exitCode != nil {
		code = *entry.exitCode
	}
	entry.mu.Unlock()
	out := map[string]any{"id": id, "stopped": true, "exit_code": code}
	b, _ := json.Marshal(out)
	return Text(string(b)), nil
}

func pmSignal(id, signal string) (Result, error) {
	entry, ok := lookupProcess(id)
	if !ok {
		return Errorf(fmt.Sprintf("Error: unknown process id %q", id)), nil
	}
	if signal == "" {
		signal = "SIGTERM"
	}
	sig := parseSignal(signal)
	if err := entry.cmd.Process.Signal(sig); err != nil {
		return Errorf(fmt.Sprintf("Error sending signal: %v", err)), nil
	}
	return Text(fmt.Sprintf("Sent %s to process %s (pid %d)", signal, id, entry.pid)), nil
}

func pmStatus(id string) (Result, error) {
	entry, ok := lookupProcess(id)
	if !ok {
		return Errorf(fmt.Sprintf("Error: unknown process id %q", id)), nil
	}
	entry.mu.Lock()
	running := entry.running
	code := entry.exitCode
	pid := entry.pid
	entry.mu.Unlock()

	var exitCodeVal any = nil
	if code != nil {
		exitCodeVal = *code
	}
	out := map[string]any{
		"id":        id,
		"pid":       pid,
		"running":   running,
		"exit_code": exitCodeVal,
		"tail":      entry.buf.Tail(),
	}
	b, _ := json.Marshal(out)
	return Text(string(b)), nil
}

func pmList() (Result, error) {
	var statuses []map[string]any
	processRegistry.Range(func(key, val any) bool {
		entry := val.(*processEntry)
		entry.mu.Lock()
		running := entry.running
		code := entry.exitCode
		pid := entry.pid
		id := entry.id
		entry.mu.Unlock()
		var exitCodeVal any = nil
		if code != nil {
			exitCodeVal = *code
		}
		statuses = append(statuses, map[string]any{
			"id":        id,
			"pid":       pid,
			"running":   running,
			"exit_code": exitCodeVal,
		})
		return true
	})
	if statuses == nil {
		statuses = []map[string]any{}
	}
	b, _ := json.Marshal(statuses)
	return Text(string(b)), nil
}

func lookupProcess(id string) (*processEntry, bool) {
	v, ok := processRegistry.Load(id)
	if !ok {
		return nil, false
	}
	return v.(*processEntry), true
}

func parseSignal(s string) os.Signal {
	switch s {
	case "SIGKILL":
		return syscall.SIGKILL
	case "SIGHUP":
		return syscall.SIGHUP
	case "SIGINT":
		return syscall.SIGINT
	default:
		return syscall.SIGTERM
	}
}

// generateID creates a short unique ID using time + a counter.
var pmIDCounter uint64
var pmIDMu sync.Mutex

func generateID() string {
	pmIDMu.Lock()
	pmIDCounter++
	n := pmIDCounter
	pmIDMu.Unlock()
	return fmt.Sprintf("proc-%d-%d", time.Now().UnixNano(), n)
}

// silence unused imports
var _ = bytes.NewBuffer
var _ = io.EOF
