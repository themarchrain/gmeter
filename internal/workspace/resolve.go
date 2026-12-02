package workspace

import (
	"time"

	"gmeter/internal/engine"
)

// ResolveExecution merges default, direct group, and item overrides. Ancestor
// group overrides are not inherited, matching the desktop-wails behavior.
func (w *Workspace) ResolveExecution(group *Group, item *Item) ExecutionConfig {
	cfg := w.DefaultExecution
	if group != nil {
		cfg = group.Execution.apply(cfg)
	}
	if item != nil {
		cfg = item.Execution.apply(cfg)
	}
	return cfg
}

// RunOptions converts a resolved execution config into engine options.
func (e ExecutionConfig) RunOptions() engine.RunOptions {
	return engine.RunOptions{
		Threads:        e.Threads,
		Loops:          e.Loops,
		RampUp:         time.Duration(e.RampUpSeconds) * time.Second,
		RequestTimeout: time.Duration(e.RequestTimeoutMs) * time.Millisecond,
	}
}

// ResolvePlan converts an item into an engine plan. Shared and user headers
// are carried separately; the engine merges them per thread.
func (w *Workspace) ResolvePlan(group *Group, item *Item) engine.TestPlan {
	if item == nil {
		return engine.TestPlan{}
	}
	users := make([]engine.UserSpec, 0, len(item.Users))
	for _, user := range item.Users {
		users = append(users, engine.UserSpec{Headers: cloneHeaders(user.Headers)})
	}
	return engine.TestPlan{
		Name: item.Name,
		Request: engine.RequestSpec{
			Method:  item.Request.Method,
			URL:     item.Request.URL,
			Headers: cloneHeaders(item.Request.Headers),
			Body:    item.Request.Body,
		},
		Users: users,
	}
}

func cloneHeaders(headers map[string]string) map[string]string {
	cloned := make(map[string]string, len(headers))
	for key, value := range headers {
		cloned[key] = value
	}
	return cloned
}
