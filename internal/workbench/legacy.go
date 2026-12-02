package workbench

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

type legacyExecution struct {
	Threads          *int  `json:"threads"`
	RampUpSeconds    *int  `json:"rampUpSeconds"`
	Loops            *int  `json:"loops"`
	RequestTimeoutMs *int  `json:"requestTimeoutMs"`
	DryRun           *bool `json:"dryRun"`
}

type legacyRequest struct {
	URL     string            `json:"url"`
	Method  string            `json:"method"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
}

type legacyUser struct {
	Headers map[string]string `json:"headers"`
}

type legacyV2Workspace struct {
	Name             string            `json:"name"`
	DefaultExecution legacyExecution   `json:"defaultExecution"`
	Groups           []legacyV2Group   `json:"groups"`
}

type legacyV2Group struct {
	Name      string           `json:"name"`
	Execution legacyExecution  `json:"execution"`
	Items     []legacyV2Item   `json:"items"`
	Groups    []legacyV2Group  `json:"groups"`
}

type legacyV2Item struct {
	Name      string          `json:"name"`
	Execution legacyExecution `json:"execution"`
	Request   legacyRequest   `json:"request"`
	Users     []legacyUser    `json:"users"`
}

type legacyCLIConfig struct {
	Request legacyRequest `json:"request"`
	Users   []legacyUser  `json:"users"`
}

var (
	executionKeys  = []string{"threads", "rampUpSeconds", "loops", "requestTimeoutMs", "dryRun"}
	requestKeys    = []string{"url", "method", "headers", "body"}
	userKeys       = []string{"headers"}
	v2ItemKeys     = []string{"id", "name", "execution", "request", "users"}
	v2GroupKeys    = []string{"id", "name", "execution", "items", "groups"}
	v2TopKeys      = []string{"version", "name", "defaultExecution", "groups"}
	cliTopKeys     = []string{"request", "users"}
)

func migrateV2(data []byte, raw map[string]any) (*Workspace, []Diagnostic, error) {
	var legacy legacyV2Workspace
	if err := json.Unmarshal(data, &legacy); err != nil {
		return nil, nil, fmt.Errorf("invalid v2 workspace: %w", err)
	}

	diagnostics := collectV2Diagnostics(raw)
	ws := NewWorkspace()
	if name := strings.TrimSpace(legacy.Name); name != "" {
		ws.Name = legacy.Name
	}
	ws.LoadDefaults = executionFromLegacy(legacy.DefaultExecution, DefaultExecutionConfig, "defaultExecution", &diagnostics)
	for i := range legacy.Groups {
		requestGroup, loadGroup := migrateV2Group(&legacy.Groups[i], fmt.Sprintf("groups[%d]", i), ws, &diagnostics)
		ws.RequestGroups = append(ws.RequestGroups, requestGroup)
		ws.LoadGroups = append(ws.LoadGroups, loadGroup)
	}
	sortDiagnostics(diagnostics)
	return ws, diagnostics, nil
}

func migrateV2Group(source *legacyV2Group, path string, ws *Workspace, diagnostics *[]Diagnostic) (RequestGroup, LoadGroup) {
	name := strings.TrimSpace(source.Name)
	if name == "" {
		name = "Group"
	}
	requestGroup := RequestGroup{ID: NewID(), Name: name, RequestIDs: []string{}}
	loadGroup := LoadGroup{
		ID:       NewID(),
		Name:     name,
		Defaults: overridesFromLegacy(source.Execution, path+".execution", diagnostics),
		PlanIDs:  []string{},
	}

	for i := range source.Items {
		item := &source.Items[i]
		itemPath := fmt.Sprintf("%s.items[%d]", path, i)
		request := requestFromLegacy(item.Request)
		if itemName := strings.TrimSpace(item.Name); itemName != "" {
			request.Name = item.Name
		} else {
			request.Name = "Item"
		}
		planName := request.Name
		plan := LoadPlan{
			ID:        NewID(),
			Name:      planName,
			RequestID: request.ID,
			Overrides: overridesFromLegacy(item.Execution, itemPath+".execution", diagnostics),
			Users:     usersFromLegacy(item.Users),
		}
		ws.Requests = append(ws.Requests, request)
		ws.LoadPlans = append(ws.LoadPlans, plan)
		requestGroup.RequestIDs = append(requestGroup.RequestIDs, request.ID)
		loadGroup.PlanIDs = append(loadGroup.PlanIDs, plan.ID)
	}

	for i := range source.Groups {
		childRequestGroup, childLoadGroup := migrateV2Group(&source.Groups[i], fmt.Sprintf("%s.groups[%d]", path, i), ws, diagnostics)
		requestGroup.Groups = append(requestGroup.Groups, childRequestGroup)
		loadGroup.Groups = append(loadGroup.Groups, childLoadGroup)
	}
	return requestGroup, loadGroup
}

func importCLI(data []byte, raw map[string]any) (*Workspace, []Diagnostic, error) {
	var cfg legacyCLIConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, nil, fmt.Errorf("invalid CLI config: %w", err)
	}

	diagnostics := collectCLIDiagnostics(raw)
	ws := NewWorkspace()
	request := requestFromLegacy(cfg.Request)
	request.Name = "Imported Request"
	ws.Requests = append(ws.Requests, request)

	plan := LoadPlan{
		ID:        NewID(),
		Name:      "Imported Plan",
		RequestID: request.ID,
		Users:     usersFromLegacy(cfg.Users),
	}
	if len(cfg.Users) > 0 && len(cfg.Users) < DefaultExecutionConfig.Threads {
		threads := len(cfg.Users)
		plan.Overrides.Threads = &threads
	}
	ws.LoadPlans = append(ws.LoadPlans, plan)

	ws.RequestGroups = append(ws.RequestGroups, RequestGroup{
		ID:         NewID(),
		Name:       "Imported",
		RequestIDs: []string{request.ID},
	})
	ws.LoadGroups = append(ws.LoadGroups, LoadGroup{
		ID:      NewID(),
		Name:    "Imported",
		PlanIDs: []string{plan.ID},
	})
	sortDiagnostics(diagnostics)
	return ws, diagnostics, nil
}

func requestFromLegacy(source legacyRequest) Request {
	method := strings.TrimSpace(source.Method)
	if method == "" {
		method = "GET"
	}
	return Request{
		ID:      NewID(),
		Method:  method,
		URL:     source.URL,
		Headers: headersFromMap(source.Headers),
		Body:    source.Body,
	}
}

func usersFromLegacy(source []legacyUser) []User {
	users := make([]User, 0, len(source))
	for _, user := range source {
		users = append(users, User{Headers: headersFromMap(user.Headers)})
	}
	return users
}

func headersFromMap(source map[string]string) []Header {
	if len(source) == 0 {
		return nil
	}
	names := make([]string, 0, len(source))
	for name := range source {
		names = append(names, name)
	}
	sort.Strings(names)
	headers := make([]Header, 0, len(source))
	for _, name := range names {
		headers = append(headers, Header{Name: name, Value: source[name]})
	}
	return headers
}

func overridesFromLegacy(source legacyExecution, path string, diagnostics *[]Diagnostic) ExecutionOverrides {
	var overrides ExecutionOverrides
	if source.Threads != nil {
		if *source.Threads > 0 {
			overrides.Threads = intPointer(*source.Threads)
		} else {
			addDiagnostic(diagnostics, path+".threads", "legacy zero or negative value is treated as unset")
		}
	}
	if source.RampUpSeconds != nil {
		if *source.RampUpSeconds >= 0 {
			overrides.RampUpSeconds = intPointer(*source.RampUpSeconds)
		} else {
			addDiagnostic(diagnostics, path+".rampUpSeconds", "legacy negative value is treated as unset")
		}
	}
	if source.Loops != nil {
		if *source.Loops > 0 {
			overrides.Loops = intPointer(*source.Loops)
		} else {
			addDiagnostic(diagnostics, path+".loops", "legacy zero or negative value is treated as unset")
		}
	}
	if source.RequestTimeoutMs != nil {
		if *source.RequestTimeoutMs > 0 {
			overrides.RequestTimeoutMs = intPointer(*source.RequestTimeoutMs)
		} else {
			addDiagnostic(diagnostics, path+".requestTimeoutMs", "legacy zero or negative value is treated as unset")
		}
	}
	if source.DryRun != nil {
		value := *source.DryRun
		overrides.DryRun = &value
	}
	return overrides
}

func executionFromLegacy(source legacyExecution, base ExecutionConfig, path string, diagnostics *[]Diagnostic) ExecutionConfig {
	return overridesFromLegacy(source, path, diagnostics).Apply(base)
}

func collectV2Diagnostics(raw map[string]any) []Diagnostic {
	var diagnostics []Diagnostic
	checkKnownKeys(raw, v2TopKeys, "", &diagnostics)
	if object, ok := raw["defaultExecution"].(map[string]any); ok {
		checkKnownKeys(object, executionKeys, "defaultExecution", &diagnostics)
	}
	if groups, ok := raw["groups"].([]any); ok {
		for i, value := range groups {
			if group, ok := value.(map[string]any); ok {
				collectV2GroupDiagnostics(group, fmt.Sprintf("groups[%d]", i), &diagnostics)
			}
		}
	}
	return diagnostics
}

func collectV2GroupDiagnostics(group map[string]any, path string, diagnostics *[]Diagnostic) {
	checkKnownKeys(group, v2GroupKeys, path, diagnostics)
	if execution, ok := group["execution"].(map[string]any); ok {
		checkKnownKeys(execution, executionKeys, path+".execution", diagnostics)
	}
	if items, ok := group["items"].([]any); ok {
		for i, value := range items {
			item, ok := value.(map[string]any)
			if !ok {
				continue
			}
			itemPath := fmt.Sprintf("%s.items[%d]", path, i)
			checkKnownKeys(item, v2ItemKeys, itemPath, diagnostics)
			if execution, ok := item["execution"].(map[string]any); ok {
				checkKnownKeys(execution, executionKeys, itemPath+".execution", diagnostics)
			}
			if request, ok := item["request"].(map[string]any); ok {
				checkKnownKeys(request, requestKeys, itemPath+".request", diagnostics)
			}
			collectUserDiagnostics(item["users"], itemPath+".users", diagnostics)
		}
	}
	if groups, ok := group["groups"].([]any); ok {
		for i, value := range groups {
			if child, ok := value.(map[string]any); ok {
				collectV2GroupDiagnostics(child, fmt.Sprintf("%s.groups[%d]", path, i), diagnostics)
			}
		}
	}
}

func collectCLIDiagnostics(raw map[string]any) []Diagnostic {
	var diagnostics []Diagnostic
	checkKnownKeys(raw, cliTopKeys, "", &diagnostics)
	if request, ok := raw["request"].(map[string]any); ok {
		checkKnownKeys(request, requestKeys, "request", &diagnostics)
	}
	collectUserDiagnostics(raw["users"], "users", &diagnostics)
	return diagnostics
}

func collectUserDiagnostics(raw any, path string, diagnostics *[]Diagnostic) {
	users, ok := raw.([]any)
	if !ok {
		return
	}
	for i, value := range users {
		if user, ok := value.(map[string]any); ok {
			checkKnownKeys(user, userKeys, fmt.Sprintf("%s[%d]", path, i), diagnostics)
		}
	}
}

func checkKnownKeys(object map[string]any, known []string, prefix string, diagnostics *[]Diagnostic) {
	allowed := make(map[string]bool, len(known))
	for _, key := range known {
		allowed[key] = true
	}
	for key := range object {
		if allowed[key] {
			continue
		}
		path := key
		if prefix != "" {
			path = prefix + "." + key
		}
		addDiagnostic(diagnostics, path, "unsupported field")
	}
}

func addDiagnostic(diagnostics *[]Diagnostic, path, message string) {
	*diagnostics = append(*diagnostics, Diagnostic{Path: path, Message: message})
}

func sortDiagnostics(diagnostics []Diagnostic) {
	sort.Slice(diagnostics, func(i, j int) bool {
		if diagnostics[i].Path == diagnostics[j].Path {
			return diagnostics[i].Message < diagnostics[j].Message
		}
		return diagnostics[i].Path < diagnostics[j].Path
	})
}

func intPointer(value int) *int {
	return &value
}
