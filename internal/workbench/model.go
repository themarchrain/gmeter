package workbench

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

// Version is the current workbench workspace format version.
const Version = 3

// DefaultExecutionConfig is the workspace load baseline.
var DefaultExecutionConfig = ExecutionConfig{
	Threads:          10,
	RampUpSeconds:    0,
	Loops:            1,
	RequestTimeoutMs: 5000,
	DryRun:           false,
}

// ExecutionConfig is a fully resolved load configuration.
type ExecutionConfig struct {
	Threads          int  `json:"threads"`
	RampUpSeconds    int  `json:"rampUpSeconds"`
	Loops            int  `json:"loops"`
	RequestTimeoutMs int  `json:"requestTimeoutMs"`
	DryRun           bool `json:"dryRun"`
}

// ExecutionProfile is the effective load configuration for one plan.
type ExecutionProfile struct {
	Threads          int
	RampUpSeconds    int
	Loops            int
	RequestTimeoutMs int
	DryRun           bool
}

// ExecutionOverrides override individual load values. Nil fields inherit.
type ExecutionOverrides struct {
	Threads          *int  `json:"threads,omitempty"`
	RampUpSeconds    *int  `json:"rampUpSeconds,omitempty"`
	Loops            *int  `json:"loops,omitempty"`
	RequestTimeoutMs *int  `json:"requestTimeoutMs,omitempty"`
	DryRun           *bool `json:"dryRun,omitempty"`
}

// Apply returns cfg with every set override applied.
func (o ExecutionOverrides) Apply(cfg ExecutionConfig) ExecutionConfig {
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

// Profile converts the resolved config into the per-plan profile.
func (c ExecutionConfig) Profile() ExecutionProfile {
	return ExecutionProfile{
		Threads:          c.Threads,
		RampUpSeconds:    c.RampUpSeconds,
		Loops:            c.Loops,
		RequestTimeoutMs: c.RequestTimeoutMs,
		DryRun:           c.DryRun,
	}
}

// Workspace is the version 3 shared workbench workspace.
type Workspace struct {
	Version       int             `json:"version"`
	ID            string          `json:"id"`
	Name          string          `json:"name"`
	Requests      []Request       `json:"requests"`
	RequestGroups []RequestGroup  `json:"requestGroups"`
	Environments  []Environment   `json:"environments"`
	LoadDefaults  ExecutionConfig `json:"loadDefaults"`
	LoadGroups    []LoadGroup     `json:"loadGroups"`
	LoadPlans     []LoadPlan      `json:"loadPlans"`
}

// Request is one saved HTTP request.
type Request struct {
	ID            string       `json:"id"`
	Name          string       `json:"name"`
	Method        string       `json:"method"`
	URL           string       `json:"url"`
	Query         []QueryParam `json:"query,omitempty"`
	Headers       []Header     `json:"headers,omitempty"`
	Body          string       `json:"body,omitempty"`
	MissingFields []string     `json:"-"`
}

// QueryParam is one ordered query parameter. Repeated names are allowed.
type QueryParam struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Header is one request header with either a literal value or a local
// credential reference.
type Header struct {
	Name       string `json:"name"`
	Value      string `json:"value,omitempty"`
	Credential string `json:"credential,omitempty"`
	Protected  bool   `json:"-"`
}

// RequestGroup organizes requests. Groups may nest.
type RequestGroup struct {
	ID         string         `json:"id"`
	Name       string         `json:"name"`
	RequestIDs []string       `json:"requestIds"`
	Groups     []RequestGroup `json:"groups,omitempty"`
}

// Environment provides a base address and named variables.
type Environment struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	BaseURL   string            `json:"baseUrl"`
	Variables map[string]string `json:"variables,omitempty"`
}

// LoadGroup holds defaults and an ordered list of direct plans.
type LoadGroup struct {
	ID       string             `json:"id"`
	Name     string             `json:"name"`
	Defaults ExecutionOverrides `json:"defaults"`
	PlanIDs  []string           `json:"planIds"`
	Groups   []LoadGroup        `json:"groups,omitempty"`
}

// LoadPlan references a saved request and environment with its own load
// overrides, user header overrides, and optional business condition.
type LoadPlan struct {
	ID            string             `json:"id"`
	Name          string             `json:"name"`
	RequestID     string             `json:"requestId"`
	EnvironmentID string             `json:"environmentId,omitempty"`
	Overrides     ExecutionOverrides `json:"overrides"`
	Users         []User             `json:"users,omitempty"`
	Condition     *BusinessCondition `json:"condition,omitempty"`
	Details       DetailPolicy       `json:"details,omitempty"`
}

// User is a per-thread header override.
type User struct {
	Headers []Header `json:"headers,omitempty"`
}

// BusinessCondition compares one top-level JSON field with a JSON scalar.
type BusinessCondition struct {
	Field string `json:"field"`
	Value any    `json:"value"`
}

// DetailPolicy controls per-run failure detail collection.
type DetailPolicy struct {
	RecordAllFailures bool `json:"recordAllFailures"`
}

var (
	// ErrPlanNotFound reports a plan ID that is not in the workspace.
	ErrPlanNotFound = errors.New("load plan not found")
	// ErrRequestMissing reports a plan whose request reference is gone.
	ErrRequestMissing = errors.New("load plan request is missing")
)

// NewID returns a random stable identifier.
func NewID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

// NewWorkspace returns an empty workspace with default load settings.
func NewWorkspace() *Workspace {
	return &Workspace{
		Version:      Version,
		ID:           NewID(),
		Name:         "GMeter Workspace",
		Requests:     []Request{},
		RequestGroups: []RequestGroup{},
		Environments: []Environment{},
		LoadDefaults: DefaultExecutionConfig,
		LoadGroups:   []LoadGroup{},
		LoadPlans:    []LoadPlan{},
	}
}

// ResolveProfile resolves workspace defaults, the plan's direct load group,
// and the plan's own overrides. Ancestor group defaults are not inherited.
func (w *Workspace) ResolveProfile(planID string) (ExecutionProfile, error) {
	plan := w.FindLoadPlan(planID)
	if plan == nil {
		return ExecutionProfile{}, fmt.Errorf("%w: %s", ErrPlanNotFound, planID)
	}
	if w.FindRequest(plan.RequestID) == nil {
		return ExecutionProfile{}, fmt.Errorf("%w: plan %q references request %q", ErrRequestMissing, plan.ID, plan.RequestID)
	}

	cfg := w.LoadDefaults
	if group := w.loadGroupForPlan(planID); group != nil {
		cfg = group.Defaults.Apply(cfg)
	}
	cfg = plan.Overrides.Apply(cfg)
	return cfg.Profile(), nil
}

// FindRequest returns the request with the given ID.
func (w *Workspace) FindRequest(id string) *Request {
	for i := range w.Requests {
		if w.Requests[i].ID == id {
			return &w.Requests[i]
		}
	}
	return nil
}

// FindEnvironment returns the environment with the given ID.
func (w *Workspace) FindEnvironment(id string) *Environment {
	for i := range w.Environments {
		if w.Environments[i].ID == id {
			return &w.Environments[i]
		}
	}
	return nil
}

// FindLoadPlan returns the load plan with the given ID.
func (w *Workspace) FindLoadPlan(id string) *LoadPlan {
	for i := range w.LoadPlans {
		if w.LoadPlans[i].ID == id {
			return &w.LoadPlans[i]
		}
	}
	return nil
}

// MoveRequest moves a request to the target request group by ID. All other
// group listings are cleared first, so the request has one location.
func (w *Workspace) MoveRequest(requestID, groupID string) error {
	if w.FindRequest(requestID) == nil {
		return fmt.Errorf("request not found: %s", requestID)
	}
	target := w.findRequestGroup(groupID)
	if target == nil {
		return fmt.Errorf("request group not found: %s", groupID)
	}
	removeRequestFromGroups(w.RequestGroups, requestID)
	target.RequestIDs = append(target.RequestIDs, requestID)
	return nil
}

// DeleteRequest removes a request and its group listings. Plans that
// reference the request stay in place and remain blocked until repaired.
func (w *Workspace) DeleteRequest(id string) bool {
	found := false
	kept := make([]Request, 0, len(w.Requests))
	for _, request := range w.Requests {
		if request.ID == id {
			found = true
			continue
		}
		kept = append(kept, request)
	}
	if !found {
		return false
	}
	w.Requests = kept
	removeRequestFromGroups(w.RequestGroups, id)
	return true
}

// Validate rejects duplicate IDs and ambiguous group references.
func (w *Workspace) Validate() error {
	requestIDs := make(map[string]bool, len(w.Requests))
	for _, request := range w.Requests {
		if request.ID == "" {
			return errors.New("request id is empty")
		}
		if requestIDs[request.ID] {
			return fmt.Errorf("duplicate request id: %s", request.ID)
		}
		requestIDs[request.ID] = true
	}

	environmentIDs := make(map[string]bool, len(w.Environments))
	for _, environment := range w.Environments {
		if environment.ID == "" {
			return errors.New("environment id is empty")
		}
		if environmentIDs[environment.ID] {
			return fmt.Errorf("duplicate environment id: %s", environment.ID)
		}
		environmentIDs[environment.ID] = true
	}

	groupIDs := make(map[string]bool)
	groupedRequests := make(map[string]bool)
	for i := range w.RequestGroups {
		if err := validateRequestGroup(&w.RequestGroups[i], requestIDs, groupIDs, groupedRequests); err != nil {
			return err
		}
	}

	planIDs := make(map[string]bool, len(w.LoadPlans))
	for _, plan := range w.LoadPlans {
		if plan.ID == "" {
			return errors.New("load plan id is empty")
		}
		if planIDs[plan.ID] {
			return fmt.Errorf("duplicate load plan id: %s", plan.ID)
		}
		planIDs[plan.ID] = true
	}

	loadGroupIDs := make(map[string]bool)
	groupedPlans := make(map[string]bool)
	for i := range w.LoadGroups {
		if err := validateLoadGroup(&w.LoadGroups[i], planIDs, loadGroupIDs, groupedPlans); err != nil {
			return err
		}
	}
	return nil
}

// Clone returns a deep copy of the request.
func (r Request) Clone() Request {
	return Request{
		ID:            r.ID,
		Name:          r.Name,
		Method:        r.Method,
		URL:           r.URL,
		Query:         cloneQuery(r.Query),
		Headers:       cloneHeaders(r.Headers),
		Body:          r.Body,
		MissingFields: append([]string(nil), r.MissingFields...),
	}
}

func (w *Workspace) loadGroupForPlan(planID string) *LoadGroup {
	var walk func(groups []LoadGroup) *LoadGroup
	walk = func(groups []LoadGroup) *LoadGroup {
		for i := range groups {
			for _, id := range groups[i].PlanIDs {
				if id == planID {
					return &groups[i]
				}
			}
		}
		for i := range groups {
			if found := walk(groups[i].Groups); found != nil {
				return found
			}
		}
		return nil
	}
	return walk(w.LoadGroups)
}

func (w *Workspace) findRequestGroup(id string) *RequestGroup {
	var walk func(groups []RequestGroup) *RequestGroup
	walk = func(groups []RequestGroup) *RequestGroup {
		for i := range groups {
			if groups[i].ID == id {
				return &groups[i]
			}
		}
		for i := range groups {
			if found := walk(groups[i].Groups); found != nil {
				return found
			}
		}
		return nil
	}
	return walk(w.RequestGroups)
}

func removeRequestFromGroups(groups []RequestGroup, requestID string) {
	for i := range groups {
		kept := groups[i].RequestIDs[:0]
		for _, id := range groups[i].RequestIDs {
			if id != requestID {
				kept = append(kept, id)
			}
		}
		groups[i].RequestIDs = kept
		removeRequestFromGroups(groups[i].Groups, requestID)
	}
}

func validateRequestGroup(group *RequestGroup, requestIDs map[string]bool, groupIDs map[string]bool, groupedRequests map[string]bool) error {
	if group.ID == "" {
		return errors.New("request group id is empty")
	}
	if groupIDs[group.ID] {
		return fmt.Errorf("duplicate request group id: %s", group.ID)
	}
	groupIDs[group.ID] = true

	for _, id := range group.RequestIDs {
		if !requestIDs[id] {
			return fmt.Errorf("request group %q references unknown request %q", group.ID, id)
		}
		if groupedRequests[id] {
			return fmt.Errorf("request %q is listed in more than one request group", id)
		}
		groupedRequests[id] = true
	}
	for i := range group.Groups {
		if err := validateRequestGroup(&group.Groups[i], requestIDs, groupIDs, groupedRequests); err != nil {
			return err
		}
	}
	return nil
}

func validateLoadGroup(group *LoadGroup, planIDs map[string]bool, groupIDs map[string]bool, groupedPlans map[string]bool) error {
	if group.ID == "" {
		return errors.New("load group id is empty")
	}
	if groupIDs[group.ID] {
		return fmt.Errorf("duplicate load group id: %s", group.ID)
	}
	groupIDs[group.ID] = true

	for _, id := range group.PlanIDs {
		if !planIDs[id] {
			return fmt.Errorf("load group %q references unknown plan %q", group.ID, id)
		}
		if groupedPlans[id] {
			return fmt.Errorf("load plan %q is listed in more than one load group", id)
		}
		groupedPlans[id] = true
	}
	for i := range group.Groups {
		if err := validateLoadGroup(&group.Groups[i], planIDs, groupIDs, groupedPlans); err != nil {
			return err
		}
	}
	return nil
}

func cloneQuery(source []QueryParam) []QueryParam {
	if source == nil {
		return nil
	}
	cloned := make([]QueryParam, len(source))
	copy(cloned, source)
	return cloned
}

func cloneHeaders(source []Header) []Header {
	if source == nil {
		return nil
	}
	cloned := make([]Header, len(source))
	copy(cloned, source)
	return cloned
}
