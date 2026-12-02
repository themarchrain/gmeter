package workspace

import (
	"encoding/json"
	"strings"
)

// NormalizeOptions controls normalization defaults.
type NormalizeOptions struct {
	DefaultExecution *ExecutionConfig
	IDFactory        func() string
}

// Normalize parses a workspace file, a legacy req.json, or anything else into
// a version 2 workspace. Invalid JSON is an error; any valid JSON value is
// accepted and falls back to a default workspace.
func Normalize(data []byte, opts NormalizeOptions) (*Workspace, error) {
	var raw any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	return normalizeValue(raw, opts), nil
}

func normalizeValue(raw any, opts NormalizeOptions) *Workspace {
	fallback := DefaultExecutionConfig
	if opts.DefaultExecution != nil {
		fallback = *opts.DefaultExecution
	}
	idFactory := opts.IDFactory
	if idFactory == nil {
		idFactory = NewID
	}

	obj, ok := raw.(map[string]any)
	if !ok {
		return defaultWorkspace(fallback, idFactory)
	}

	if version, ok := obj["version"].(float64); ok && version == float64(Version) {
		if groupsRaw, ok := obj["groups"].([]any); ok {
			groups := make([]Group, 0, len(groupsRaw))
			for _, rawGroup := range groupsRaw {
				groups = append(groups, normalizeGroup(rawGroup, idFactory))
			}
			if len(groups) == 0 {
				groups = defaultWorkspace(fallback, idFactory).Groups
			}
			return &Workspace{
				Version:          Version,
				Name:             readString(obj["name"], "GMeter Workspace"),
				DefaultExecution: normalizeExecution(obj["defaultExecution"], fallback),
				Groups:           groups,
			}
		}
	}

	if request, ok := obj["request"].(map[string]any); ok {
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
					Request: normalizeRequest(request),
					Users:   normalizeUsers(obj["users"]),
				}},
			}},
		}
	}

	return defaultWorkspace(fallback, idFactory)
}

func normalizeGroup(raw any, idFactory func() string) Group {
	obj, ok := raw.(map[string]any)
	if !ok {
		return Group{
			ID:    generateID(idFactory),
			Name:  "Group",
			Items: []Item{},
		}
	}

	group := Group{
		ID:        readString(obj["id"], generateID(idFactory)),
		Name:      readString(obj["name"], "Group"),
		Execution: normalizeExecutionOverrides(obj["execution"]),
		Items:     []Item{},
	}
	if itemsRaw, ok := obj["items"].([]any); ok {
		group.Items = make([]Item, 0, len(itemsRaw))
		for _, rawItem := range itemsRaw {
			group.Items = append(group.Items, normalizeItem(rawItem, idFactory))
		}
	}
	if groupsRaw, ok := obj["groups"].([]any); ok {
		group.Groups = make([]Group, 0, len(groupsRaw))
		for _, rawChild := range groupsRaw {
			group.Groups = append(group.Groups, normalizeGroup(rawChild, idFactory))
		}
	}
	return group
}

func normalizeItem(raw any, idFactory func() string) Item {
	obj, ok := raw.(map[string]any)
	if !ok {
		return Item{
			ID:      generateID(idFactory),
			Name:    "Test Item",
			Request: defaultRequest(),
			Users:   []User{},
		}
	}
	return Item{
		ID:        readString(obj["id"], generateID(idFactory)),
		Name:      readString(obj["name"], "Test Item"),
		Execution: normalizeExecutionOverrides(obj["execution"]),
		Request:   normalizeRequest(obj["request"]),
		Users:     normalizeUsers(obj["users"]),
	}
}

func normalizeExecution(raw any, fallback ExecutionConfig) ExecutionConfig {
	return normalizeExecutionOverrides(raw).apply(fallback)
}

func normalizeExecutionOverrides(raw any) ExecutionOverrides {
	obj, ok := raw.(map[string]any)
	if !ok {
		return ExecutionOverrides{}
	}
	return ExecutionOverrides{
		Threads:          readPositiveInteger(obj["threads"]),
		RampUpSeconds:    readNonNegativeInteger(obj["rampUpSeconds"]),
		Loops:            readPositiveInteger(obj["loops"]),
		RequestTimeoutMs: readPositiveInteger(obj["requestTimeoutMs"]),
		DryRun:           readBool(obj["dryRun"]),
	}
}

func normalizeRequest(raw any) Request {
	obj, ok := raw.(map[string]any)
	if !ok {
		return defaultRequest()
	}
	request := Request{
		URL:     readString(obj["url"], ""),
		Method:  readString(obj["method"], "GET"),
		Headers: map[string]string{},
		Body:    readString(obj["body"], ""),
	}
	if headers, ok := readStringMap(obj["headers"]); ok {
		request.Headers = headers
	}
	return request
}

func normalizeUsers(raw any) []User {
	arr, ok := raw.([]any)
	if !ok {
		return []User{}
	}
	users := make([]User, 0, len(arr))
	for _, rawUser := range arr {
		user := User{Headers: map[string]string{}}
		if obj, ok := rawUser.(map[string]any); ok {
			if headers, ok := readStringMap(obj["headers"]); ok {
				user.Headers = headers
			}
		}
		users = append(users, user)
	}
	return users
}

func readString(raw any, fallback string) string {
	if s, ok := raw.(string); ok && strings.TrimSpace(s) != "" {
		return s
	}
	return fallback
}

func readBool(raw any) *bool {
	if b, ok := raw.(bool); ok {
		return &b
	}
	return nil
}

func readPositiveInteger(raw any) *int {
	if f, ok := raw.(float64); ok && f > 0 {
		v := int(f)
		return &v
	}
	return nil
}

func readNonNegativeInteger(raw any) *int {
	if f, ok := raw.(float64); ok && f >= 0 {
		v := int(f)
		return &v
	}
	return nil
}

func readStringMap(raw any) (map[string]string, bool) {
	obj, ok := raw.(map[string]any)
	if !ok {
		return nil, false
	}
	headers := make(map[string]string, len(obj))
	for key, value := range obj {
		s, ok := value.(string)
		if !ok {
			return nil, false
		}
		headers[key] = s
	}
	return headers, true
}
