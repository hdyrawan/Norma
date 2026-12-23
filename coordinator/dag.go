package coordinator

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/Autumn-27/norma/subagent"
)

// TaskDef defines one node in a DAG execution plan.
type TaskDef struct {
	// Name is the unique identifier for this task within the DAG.
	Name string
	// Prompt is sent to the worker agent as the task description.
	Prompt string
	// Deps lists names of tasks that must complete before this one starts.
	Deps []string
}

// DAGResult is the outcome of one task in a RunDAG call.
type DAGResult struct {
	Task    string
	Output  string
	Err     error
	Skipped bool // true when a dependency failed or was itself skipped
}

// RunDAG executes tasks in dependency order, running independent tasks in
// parallel (bounded by MaxParallel). When a task fails, all tasks that
// transitively depend on it are skipped rather than run.
//
// A non-nil error is returned only for structural problems in the task graph:
// duplicate names, unknown dependency references, or a dependency cycle.
// Individual task failures are reported in the returned slice via DAGResult.Err.
// Results are returned in the same order as the input tasks slice.
func (c *Config) RunDAG(ctx context.Context, tasks []TaskDef) ([]DAGResult, error) {
	if err := validateDAG(tasks); err != nil {
		return nil, err
	}
	if len(tasks) == 0 {
		return nil, nil
	}

	cfg := c.subagentConfig()
	limit := c.MaxParallel
	if limit <= 0 {
		limit = 4
	}
	sem := make(chan struct{}, limit)

	type node struct {
		def     TaskDef
		pending int32 // countdown of unfinished deps (atomic)
	}

	nodes := make(map[string]*node, len(tasks))
	revDeps := make(map[string][]string, len(tasks))
	order := make([]string, len(tasks))
	for i, t := range tasks {
		nodes[t.Name] = &node{def: t, pending: int32(len(t.Deps))}
		order[i] = t.Name
		for _, dep := range t.Deps {
			revDeps[dep] = append(revDeps[dep], t.Name)
		}
	}

	results := make(map[string]DAGResult, len(tasks))
	var mu sync.Mutex
	var wg sync.WaitGroup

	var finish func(name string)
	var runTask func(name string)

	// finish is called after a task settles (ran or was skipped). It evaluates
	// each reverse dep: when all deps are done and none failed/skipped, the dep
	// is launched; otherwise it is marked skipped and finish is called on it too
	// so the skip propagates transitively.
	finish = func(name string) {
		for _, child := range revDeps[name] {
			if atomic.AddInt32(&nodes[child].pending, -1) != 0 {
				continue
			}
			skip := false
			mu.Lock()
			for _, dep := range nodes[child].def.Deps {
				r := results[dep]
				if r.Err != nil || r.Skipped {
					skip = true
					break
				}
			}
			if skip {
				results[child] = DAGResult{Task: child, Skipped: true}
			}
			mu.Unlock()

			if skip {
				wg.Add(1)
				go func(n string) {
					defer wg.Done()
					finish(n)
				}(child)
			} else {
				runTask(child)
			}
		}
	}

	runTask = func(name string) {
		n := nodes[name]
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			out, err := subagent.Run(ctx, cfg, "worker", n.def.Prompt, c.WorkingDir)

			mu.Lock()
			results[name] = DAGResult{Task: name, Output: out, Err: err}
			mu.Unlock()

			finish(name)
		}()
	}

	// Seed: tasks with no dependencies run immediately.
	for _, t := range tasks {
		if len(t.Deps) == 0 {
			runTask(t.Name)
		}
	}

	wg.Wait()

	out := make([]DAGResult, len(tasks))
	mu.Lock()
	for i, name := range order {
		out[i] = results[name]
	}
	mu.Unlock()
	return out, nil
}

// validateDAG checks for duplicate names, unknown dep references, and cycles.
func validateDAG(tasks []TaskDef) error {
	known := make(map[string]bool, len(tasks))
	for _, t := range tasks {
		if t.Name == "" {
			return fmt.Errorf("coordinator: task has empty name")
		}
		if known[t.Name] {
			return fmt.Errorf("coordinator: duplicate task name %q", t.Name)
		}
		known[t.Name] = true
	}
	for _, t := range tasks {
		for _, dep := range t.Deps {
			if dep == t.Name {
				return fmt.Errorf("coordinator: task %q depends on itself", t.Name)
			}
			if !known[dep] {
				return fmt.Errorf("coordinator: task %q depends on unknown task %q", t.Name, dep)
			}
		}
	}
	// Kahn's algorithm for cycle detection.
	inDegree := make(map[string]int, len(tasks))
	adj := make(map[string][]string, len(tasks))
	for _, t := range tasks {
		inDegree[t.Name] = len(t.Deps)
		for _, dep := range t.Deps {
			adj[dep] = append(adj[dep], t.Name)
		}
	}
	queue := make([]string, 0, len(tasks))
	for _, t := range tasks {
		if inDegree[t.Name] == 0 {
			queue = append(queue, t.Name)
		}
	}
	visited := 0
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		visited++
		for _, child := range adj[n] {
			inDegree[child]--
			if inDegree[child] == 0 {
				queue = append(queue, child)
			}
		}
	}
	if visited != len(tasks) {
		return fmt.Errorf("coordinator: dependency cycle detected")
	}
	return nil
}
