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

// RemoveGroup removes a group from the tree, keeping at least one top-level
// group. Nested groups are removed from their parent.
func (w *Workspace) RemoveGroup(id string) bool {
	for i := range w.Groups {
		if w.Groups[i].ID == id {
			if len(w.Groups) <= 1 {
				return false
			}
			w.Groups = append(w.Groups[:i], w.Groups[i+1:]...)
			return true
		}
	}
	for i := range w.Groups {
		children, removed := removeGroupFrom(w.Groups[i].Groups, id)
		if removed {
			w.Groups[i].Groups = children
			return true
		}
	}
	return false
}

func removeGroupFrom(groups []Group, id string) ([]Group, bool) {
	for i := range groups {
		if groups[i].ID == id {
			return append(groups[:i], groups[i+1:]...), true
		}
	}
	for i := range groups {
		children, removed := removeGroupFrom(groups[i].Groups, id)
		if removed {
			groups[i].Groups = children
			return groups, true
		}
	}
	return groups, false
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

// CloneItem returns a deep copy of item with a new ID.
func CloneItem(source Item, idFactory func() string) Item {
	cloned := Item{
		ID:        generateID(idFactory),
		Name:      source.Name,
		Execution: cloneOverrides(source.Execution),
		Request: Request{
			URL:     source.Request.URL,
			Method:  source.Request.Method,
			Headers: cloneStringMap(source.Request.Headers),
			Body:    source.Request.Body,
		},
		Users: make([]User, 0, len(source.Users)),
	}
	for _, user := range source.Users {
		cloned.Users = append(cloned.Users, User{Headers: cloneStringMap(user.Headers)})
	}
	return cloned
}

func cloneOverrides(source ExecutionOverrides) ExecutionOverrides {
	cloned := ExecutionOverrides{}
	if source.Threads != nil {
		value := *source.Threads
		cloned.Threads = &value
	}
	if source.RampUpSeconds != nil {
		value := *source.RampUpSeconds
		cloned.RampUpSeconds = &value
	}
	if source.Loops != nil {
		value := *source.Loops
		cloned.Loops = &value
	}
	if source.RequestTimeoutMs != nil {
		value := *source.RequestTimeoutMs
		cloned.RequestTimeoutMs = &value
	}
	if source.DryRun != nil {
		value := *source.DryRun
		cloned.DryRun = &value
	}
	return cloned
}

func cloneStringMap(source map[string]string) map[string]string {
	cloned := make(map[string]string, len(source))
	for key, value := range source {
		cloned[key] = value
	}
	return cloned
}

// HasOverrides reports whether any execution value is overridden.
func (o ExecutionOverrides) HasOverrides() bool {
	return o != ExecutionOverrides{}
}

// FindGroupByName returns the first group with the given name.
func (w *Workspace) FindGroupByName(name string) *Group {
	for i := range w.Groups {
		if found := findGroupByName(&w.Groups[i], name); found != nil {
			return found
		}
	}
	return nil
}

// GroupNames returns the names of every group in tree order.
func (w *Workspace) GroupNames() []string {
	names := make([]string, 0, len(w.Groups))
	var walk func(groups []Group)
	walk = func(groups []Group) {
		for i := range groups {
			names = append(names, groups[i].Name)
			walk(groups[i].Groups)
		}
	}
	walk(w.Groups)
	return names
}

func findGroupByName(group *Group, name string) *Group {
	if group.Name == name {
		return group
	}
	for i := range group.Groups {
		if found := findGroupByName(&group.Groups[i], name); found != nil {
			return found
		}
	}
	return nil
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
