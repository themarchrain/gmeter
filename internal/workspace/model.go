package workspace

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"
)

// Version is the current workspace file format version.
const Version = 2

// ExecutionConfig is the fully resolved execution configuration.
type ExecutionConfig struct {
	Threads          int  `json:"threads"`
	RampUpSeconds    int  `json:"rampUpSeconds"`
	Loops            int  `json:"loops"`
	RequestTimeoutMs int  `json:"requestTimeoutMs"`
	DryRun           bool `json:"dryRun"`
}

// DefaultExecutionConfig is used when a workspace does not override a value.
var DefaultExecutionConfig = ExecutionConfig{
	Threads:          10,
	RampUpSeconds:    0,
	Loops:            1,
	RequestTimeoutMs: 5000,
	DryRun:           false,
}

// ExecutionOverrides override individual execution values. Nil fields inherit.
type ExecutionOverrides struct {
	Threads          *int  `json:"threads,omitempty"`
	RampUpSeconds    *int  `json:"rampUpSeconds,omitempty"`
	Loops            *int  `json:"loops,omitempty"`
	RequestTimeoutMs *int  `json:"requestTimeoutMs,omitempty"`
	DryRun           *bool `json:"dryRun,omitempty"`
}

func (o ExecutionOverrides) apply(cfg ExecutionConfig) ExecutionConfig {
	if o.Threads != nil {
		cfg.Threads = *o.Threads
	}
	if o.RampUpSeconds != nil {
		cfg.RampUpSeconds = *o.RampUpSeconds
	}
	if o.Loops != nil {
		cfg.Loops = *o.Loops
	}
	if o.RequestTimeoutMs != nil {
		cfg.RequestTimeoutMs = *o.RequestTimeoutMs
	}
	if o.DryRun != nil {
		cfg.DryRun = *o.DryRun
	}
	return cfg
}

// Workspace is a version 2 GUI workspace.
type Workspace struct {
	Version          int             `json:"version"`
	Name             string          `json:"name"`
	DefaultExecution ExecutionConfig `json:"defaultExecution"`
	Groups           []Group         `json:"groups"`
}

// Group is a node of the workspace tree. Groups may nest.
type Group struct {
	ID        string             `json:"id"`
	Name      string             `json:"name"`
	Execution ExecutionOverrides `json:"execution"`
	Items     []Item             `json:"items"`
	Groups    []Group            `json:"groups,omitempty"`
}

// Item is a runnable request inside a group.
type Item struct {
	ID        string             `json:"id"`
	Name      string             `json:"name"`
	Execution ExecutionOverrides `json:"execution"`
	Request   Request            `json:"request"`
	Users     []User             `json:"users"`
}

// Request is the HTTP request an item runs.
type Request struct {
	URL     string            `json:"url"`
	Method  string            `json:"method"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
}

// User is a per-thread header override.
type User struct {
	Headers map[string]string `json:"headers"`
}

// SelectionType distinguishes a selected group from a selected item.
type SelectionType string

const (
	SelectionGroup SelectionType = "group"
	SelectionItem  SelectionType = "item"
)

// Selection identifies the current workspace selection.
type Selection struct {
	Type    SelectionType
	GroupID string
	ItemID  string
}

// NewID returns a random identifier for a new group or item.
func NewID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

// Default returns a new workspace with one group and one item.
func Default() *Workspace {
	return defaultWorkspace(DefaultExecutionConfig, NewID)
}

// NewGroup returns a new empty group.
func NewGroup(idFactory func() string, name string) Group {
	return Group{
		ID:    generateID(idFactory),
		Name:  name,
		Items: []Item{},
	}
}

// NewItem returns a new empty request item.
func NewItem(idFactory func() string, name string) Item {
	return Item{
		ID:   generateID(idFactory),
		Name: name,
		Request: Request{
			Method:  "GET",
			Headers: map[string]string{},
		},
		Users: []User{},
	}
}

// InitialSelection returns the item or group the workspace opens on.
func (w *Workspace) InitialSelection() Selection {
	firstGroup := w.firstGroup()
	if firstGroup == nil {
		return Selection{Type: SelectionGroup}
	}
	if len(firstGroup.Items) == 0 {
		return Selection{Type: SelectionGroup, GroupID: firstGroup.ID}
	}
	return Selection{Type: SelectionItem, GroupID: firstGroup.ID, ItemID: firstGroup.Items[0].ID}
}

// FindGroup returns the group with id anywhere in the tree.
func (w *Workspace) FindGroup(id string) *Group {
	for i := range w.Groups {
		if found := findGroupInTree(&w.Groups[i], id); found != nil {
			return found
		}
	}
	return nil
}

// FindItem returns the item within the group's subtree.
func (g *Group) FindItem(id string) *Item {
	for i := range g.Items {
		if g.Items[i].ID == id {
			return &g.Items[i]
		}
	}
	for i := range g.Groups {
		if found := g.Groups[i].FindItem(id); found != nil {
			return found
		}
	}
	return nil
}

// RemoveGroup removes a top-level group, keeping at least one group.
func (w *Workspace) RemoveGroup(id string) bool {
	if len(w.Groups) <= 1 {
		return false
	}
	for i := range w.Groups {
		if w.Groups[i].ID == id {
			w.Groups = append(w.Groups[:i], w.Groups[i+1:]...)
			return true
		}
	}
	return false
}

// RemoveItem removes a direct item from the group.
func (g *Group) RemoveItem(id string) bool {
	for i := range g.Items {
		if g.Items[i].ID == id {
			g.Items = append(g.Items[:i], g.Items[i+1:]...)
			return true
		}
	}
	return false
}

func (w *Workspace) firstGroup() *Group {
	if len(w.Groups) == 0 {
		return nil
	}
	return &w.Groups[0]
}

func findGroupInTree(group *Group, id string) *Group {
	if group.ID == id {
		return group
	}
	for i := range group.Groups {
		if found := findGroupInTree(&group.Groups[i], id); found != nil {
			return found
		}
	}
	return nil
}

func generateID(idFactory func() string) string {
	if idFactory == nil {
		return NewID()
	}
	return idFactory()
}

func defaultWorkspace(fallback ExecutionConfig, idFactory func() string) *Workspace {
	return &Workspace{
		Version:          Version,
		Name:             "GMeter Workspace",
		DefaultExecution: fallback,
		Groups: []Group{{
			ID:   generateID(idFactory),
			Name: "Default Group",
			Items: []Item{{
				ID:      generateID(idFactory),
				Name:    "Desktop Run",
				Request: defaultRequest(),
				Users:   []User{},
			}},
		}},
	}
}

func defaultRequest() Request {
	return Request{
		URL:    "https://example.com/api",
		Method: "POST",
		Headers: map[string]string{
			"Content-Type": "application/json",
		},
		Body: "{}",
	}
}
