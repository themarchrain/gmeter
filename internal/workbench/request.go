package workbench

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

var variablePattern = regexp.MustCompile(`\{\{([A-Za-z_][A-Za-z0-9_]*)\}\}`)

var schemePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)

// ResolvedRequest is a request with its final target and header values.
type ResolvedRequest struct {
	Method  string
	URL     string
	Headers []Header
	Body    string
}

// LoadSelection selects a single plan or the direct plans of a group.
type LoadSelection struct {
	PlanID  string
	GroupID string
}

// SnapshotUser is one fixed per-thread header set.
type SnapshotUser struct {
	Headers []Header
}

// SnapshotPlan is one plan fixed at the moment the run starts.
type SnapshotPlan struct {
	PlanID        string
	PlanName      string
	RequestID     string
	EnvironmentID string
	Method        string
	URL           string
	Headers       []Header
	Body          string
	Profile       ExecutionProfile
	Users         []SnapshotUser
	Condition     *BusinessCondition
	Details       DetailPolicy
}

// RunSnapshot is the immutable input of one single-plan or group run.
type RunSnapshot struct {
	WorkspaceID string
	GroupID     string
	GroupName   string
	Plans       []SnapshotPlan
}

// ResolveRequest resolves the target and header values of one request.
func ResolveRequest(ctx context.Context, request Request, env *Environment, lookup CredentialLookup) (ResolvedRequest, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return ResolvedRequest{}, err
	}

	method := strings.ToUpper(strings.TrimSpace(request.Method))
	if err := validateMethod(method); err != nil {
		return ResolvedRequest{}, err
	}
	variables := environmentVariables(env)
	target, err := buildTarget(request.URL, request.Query, env, variables)
	if err != nil {
		return ResolvedRequest{}, err
	}
	headers, err := resolveHeaders(ctx, request.Headers, variables, lookup)
	if err != nil {
		return ResolvedRequest{}, err
	}
	body, err := interpolate(request.Body, variables, "request body")
	if err != nil {
		return ResolvedRequest{}, err
	}
	return ResolvedRequest{Method: method, URL: target, Headers: headers, Body: body}, nil
}

// PrepareRun fixes every plan involved in a single-plan or group run.
func (w *Workspace) PrepareRun(ctx context.Context, selection LoadSelection, lookup CredentialLookup) (RunSnapshot, error) {
	if selection.PlanID != "" && selection.GroupID != "" {
		return RunSnapshot{}, fmt.Errorf("%w: choose a plan or a group", ErrNoSelection)
	}

	snapshot := RunSnapshot{WorkspaceID: w.ID}
	var planIDs []string
	switch {
	case selection.GroupID != "":
		group := w.findLoadGroup(selection.GroupID)
		if group == nil {
			return RunSnapshot{}, fmt.Errorf("%w: %s", ErrLoadGroupNotFound, selection.GroupID)
		}
		if len(group.PlanIDs) == 0 {
			return RunSnapshot{}, fmt.Errorf("%w: %s", ErrNoPlans, selection.GroupID)
		}
		snapshot.GroupID = group.ID
		snapshot.GroupName = group.Name
		planIDs = append(planIDs, group.PlanIDs...)
	case selection.PlanID != "":
		planIDs = []string{selection.PlanID}
	default:
		return RunSnapshot{}, ErrNoSelection
	}

	plans := make([]SnapshotPlan, 0, len(planIDs))
	for _, planID := range planIDs {
		plan := w.FindLoadPlan(planID)
		if plan == nil {
			return RunSnapshot{}, fmt.Errorf("%w: %s", ErrPlanNotFound, planID)
		}
		request := w.FindRequest(plan.RequestID)
		if request == nil {
			return RunSnapshot{}, fmt.Errorf("%w: plan %q references request %q", ErrRequestMissing, plan.ID, plan.RequestID)
		}
		profile, err := w.ResolveProfile(plan.ID)
		if err != nil {
			return RunSnapshot{}, err
		}
		if err := ensureNoLiteralSensitiveHeaders(request.Headers); err != nil {
			return RunSnapshot{}, fmt.Errorf("plan %q request: %w", plan.Name, err)
		}
		for _, user := range plan.Users {
			if err := ensureNoLiteralSensitiveHeaders(user.Headers); err != nil {
				return RunSnapshot{}, fmt.Errorf("plan %q user headers: %w", plan.Name, err)
			}
		}

		var env *Environment
		if plan.EnvironmentID != "" {
			env = w.FindEnvironment(plan.EnvironmentID)
			if env == nil {
				return RunSnapshot{}, fmt.Errorf("%w: plan %q references environment %q", ErrEnvironmentMissing, plan.ID, plan.EnvironmentID)
			}
		}
		resolved, err := ResolveRequest(ctx, *request, env, lookup)
		if err != nil {
			return RunSnapshot{}, fmt.Errorf("plan %q: %w", plan.Name, err)
		}

		variables := environmentVariables(env)
		users := make([]SnapshotUser, 0, len(plan.Users))
		for _, user := range plan.Users {
			headers, err := resolveHeaders(ctx, user.Headers, variables, lookup)
			if err != nil {
				return RunSnapshot{}, fmt.Errorf("plan %q user headers: %w", plan.Name, err)
			}
			users = append(users, SnapshotUser{Headers: headers})
		}

		plans = append(plans, SnapshotPlan{
			PlanID:        plan.ID,
			PlanName:      plan.Name,
			RequestID:     plan.RequestID,
			EnvironmentID: plan.EnvironmentID,
			Method:        resolved.Method,
			URL:           resolved.URL,
			Headers:       resolved.Headers,
			Body:          resolved.Body,
			Profile:       profile,
			Users:         users,
			Condition:     cloneCondition(plan.Condition),
			Details:       plan.Details,
		})
	}
	snapshot.Plans = plans
	return snapshot, nil
}

func (w *Workspace) findLoadGroup(id string) *LoadGroup {
	var walk func(groups []LoadGroup) *LoadGroup
	walk = func(groups []LoadGroup) *LoadGroup {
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
	return walk(w.LoadGroups)
}

func environmentVariables(env *Environment) map[string]string {
	if env == nil || len(env.Variables) == 0 {
		return nil
	}
	variables := make(map[string]string, len(env.Variables))
	for name, value := range env.Variables {
		variables[name] = value
	}
	return variables
}

func buildTarget(rawURL string, query []QueryParam, env *Environment, variables map[string]string) (string, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return "", fmt.Errorf("%w: url is empty", ErrInvalidTarget)
	}
	if strings.Contains(rawURL, "#") {
		return "", fmt.Errorf("%w: fragments are not allowed", ErrInvalidTarget)
	}
	encodedQuery, err := encodeQueryParameters(query, variables)
	if err != nil {
		return "", err
	}

	if strings.Contains(rawURL, "://") || schemePattern.MatchString(rawURL) {
		if err := validateAbsoluteTemplatePosition(rawURL); err != nil {
			return "", err
		}
		interpolated, err := interpolate(rawURL, variables, "url")
		if err != nil {
			return "", err
		}
		if err := validateAbsoluteTarget(interpolated); err != nil {
			return "", err
		}
		return appendQueryString(interpolated, encodedQuery), nil
	}

	if strings.HasPrefix(rawURL, "//") {
		return "", fmt.Errorf("%w: network-path references are not allowed", ErrInvalidTarget)
	}
	if env == nil {
		return "", fmt.Errorf("%w: relative url needs an environment", ErrEnvironmentRequired)
	}
	base, err := parseBaseURL(env.BaseURL)
	if err != nil {
		return "", err
	}

	interpolated, err := interpolate(rawURL, variables, "url")
	if err != nil {
		return "", err
	}
	if strings.Contains(interpolated, "#") {
		return "", fmt.Errorf("%w: fragments are not allowed", ErrInvalidTarget)
	}
	if strings.HasPrefix(interpolated, "//") || strings.Contains(interpolated, "://") || schemePattern.MatchString(interpolated) {
		return "", fmt.Errorf("%w: variables cannot change the protocol or host", ErrInvalidTarget)
	}

	referencePath := interpolated
	referenceQuery := ""
	if index := strings.Index(interpolated, "?"); index >= 0 {
		referencePath = interpolated[:index]
		referenceQuery = interpolated[index+1:]
	}
	mergedPath := resolveReferencePath(base.EscapedPath(), referencePath)
	target := base.Scheme + "://" + base.Host + mergedPath
	if referenceQuery != "" {
		target += "?" + referenceQuery
	}
	target = appendQueryString(target, encodedQuery)
	if err := validateAbsoluteTarget(target); err != nil {
		return "", err
	}
	return target, nil
}

func validateAbsoluteTemplatePosition(raw string) error {
	index := strings.Index(raw, "://")
	if index < 0 {
		return fmt.Errorf("%w: unsupported url scheme", ErrInvalidTarget)
	}
	scheme := raw[:index]
	if strings.Contains(scheme, "{{") || strings.Contains(scheme, "}}") {
		return fmt.Errorf("%w: variables are not allowed in the scheme", ErrInvalidTarget)
	}
	switch strings.ToLower(scheme) {
	case "http", "https":
	default:
		return fmt.Errorf("%w: unsupported url scheme", ErrInvalidTarget)
	}

	rest := raw[index+3:]
	authorityEnd := len(rest)
	for i := 0; i < len(rest); i++ {
		if rest[i] == '/' || rest[i] == '?' {
			authorityEnd = i
			break
		}
	}
	authority := rest[:authorityEnd]
	if strings.Contains(authority, "{{") || strings.Contains(authority, "}}") {
		return fmt.Errorf("%w: variables are not allowed in the host", ErrInvalidTarget)
	}
	return nil
}

func validateAbsoluteTarget(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidTarget, err)
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https":
	default:
		return fmt.Errorf("%w: unsupported url scheme", ErrInvalidTarget)
	}
	if parsed.Host == "" {
		return fmt.Errorf("%w: host is missing", ErrInvalidTarget)
	}
	if parsed.User != nil {
		return fmt.Errorf("%w: user information is not allowed", ErrInvalidTarget)
	}
	if parsed.Fragment != "" {
		return fmt.Errorf("%w: fragments are not allowed", ErrInvalidTarget)
	}
	return nil
}

func parseBaseURL(raw string) (*url.URL, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, fmt.Errorf("%w: base url is empty", ErrInvalidBaseURL)
	}
	if strings.Contains(raw, "{{") || strings.Contains(raw, "}}") {
		return nil, fmt.Errorf("%w: variables are not supported", ErrInvalidBaseURL)
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidBaseURL, err)
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https":
	default:
		return nil, fmt.Errorf("%w: unsupported scheme", ErrInvalidBaseURL)
	}
	if parsed.Host == "" {
		return nil, fmt.Errorf("%w: host is missing", ErrInvalidBaseURL)
	}
	if parsed.User != nil {
		return nil, fmt.Errorf("%w: user information is not allowed", ErrInvalidBaseURL)
	}
	if parsed.RawQuery != "" || parsed.ForceQuery {
		return nil, fmt.Errorf("%w: query is not allowed", ErrInvalidBaseURL)
	}
	if parsed.Fragment != "" {
		return nil, fmt.Errorf("%w: fragment is not allowed", ErrInvalidBaseURL)
	}
	return parsed, nil
}

func resolveReferencePath(basePath, referencePath string) string {
	if referencePath == "" {
		if basePath == "" {
			return "/"
		}
		return basePath
	}
	if strings.HasPrefix(referencePath, "/") {
		return referencePath
	}
	if basePath == "" {
		return "/" + referencePath
	}
	if strings.HasSuffix(basePath, "/") {
		return basePath + referencePath
	}
	index := strings.LastIndex(basePath, "/")
	if index < 0 {
		return "/" + referencePath
	}
	return basePath[:index+1] + referencePath
}

func encodeQueryParameters(query []QueryParam, variables map[string]string) (string, error) {
	if len(query) == 0 {
		return "", nil
	}
	parts := make([]string, 0, len(query))
	for _, parameter := range query {
		name, err := interpolate(parameter.Name, variables, "query parameter name")
		if err != nil {
			return "", err
		}
		value, err := interpolate(parameter.Value, variables, "query parameter value")
		if err != nil {
			return "", err
		}
		parts = append(parts, url.QueryEscape(name)+"="+url.QueryEscape(value))
	}
	return strings.Join(parts, "&"), nil
}

func appendQueryString(raw, encodedQuery string) string {
	if encodedQuery == "" {
		return raw
	}
	if strings.HasSuffix(raw, "?") || strings.HasSuffix(raw, "&") {
		return raw + encodedQuery
	}
	if strings.Contains(raw, "?") {
		return raw + "&" + encodedQuery
	}
	return raw + "?" + encodedQuery
}

func resolveHeaders(ctx context.Context, headers []Header, variables map[string]string, lookup CredentialLookup) ([]Header, error) {
	if len(headers) == 0 {
		return nil, nil
	}
	resolved := make([]Header, 0, len(headers))
	for _, header := range headers {
		name := strings.TrimSpace(header.Name)
		if name == "" {
			return nil, fmt.Errorf("%w: header name is empty", ErrInvalidHeader)
		}
		if header.Credential != "" && header.Value != "" {
			return nil, fmt.Errorf("%w: header %q has both a value and a credential", ErrInvalidHeader, name)
		}
		if header.Credential != "" {
			if lookup == nil {
				return nil, fmt.Errorf("%w: no backend for header %q", ErrCredentialUnavailable, name)
			}
			value, err := lookup.Lookup(ctx, header.Credential)
			if err != nil {
				return nil, fmt.Errorf("%w: header %q: %w", ErrCredentialUnavailable, name, err)
			}
			if value == "" {
				return nil, fmt.Errorf("%w: header %q credential %q is empty", ErrCredentialUnavailable, name, header.Credential)
			}
			resolved = append(resolved, Header{Name: name, Value: value, Protected: true})
			continue
		}
		value, err := interpolate(header.Value, variables, "header "+name)
		if err != nil {
			return nil, err
		}
		resolved = append(resolved, Header{Name: name, Value: value})
	}
	return resolved, nil
}

func interpolate(text string, variables map[string]string, location string) (string, error) {
	if text == "" {
		return "", nil
	}
	stripped := variablePattern.ReplaceAllString(text, "")
	if strings.Contains(stripped, "{{") || strings.Contains(stripped, "}}") {
		return "", fmt.Errorf("%w: %s", ErrInvalidTemplate, location)
	}

	var missing []string
	result := variablePattern.ReplaceAllStringFunc(text, func(match string) string {
		name := match[2 : len(match)-2]
		value, ok := variables[name]
		if !ok {
			missing = append(missing, name)
			return match
		}
		return value
	})
	if len(missing) > 0 {
		return "", fmt.Errorf("%w: %s in %s", ErrMissingVariable, strings.Join(missing, ", "), location)
	}
	return result, nil
}

func validateMethod(method string) error {
	if method == "" {
		return fmt.Errorf("%w: method is required", ErrInvalidMethod)
	}
	for i := 0; i < len(method); i++ {
		if !isTokenCharacter(method[i]) {
			return fmt.Errorf("%w: %q", ErrInvalidMethod, method)
		}
	}
	return nil
}

func isTokenCharacter(c byte) bool {
	if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
		return true
	}
	switch c {
	case '!', '#', '$', '%', '&', '\'', '*', '+', '-', '.', '^', '_', '`', '|', '~':
		return true
	}
	return false
}

func cloneCondition(source *BusinessCondition) *BusinessCondition {
	if source == nil {
		return nil
	}
	cloned := *source
	cloned.Value = cloneJSONValue(source.Value)
	return &cloned
}

func cloneJSONValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		cloned := make(map[string]any, len(typed))
		for key, item := range typed {
			cloned[key] = cloneJSONValue(item)
		}
		return cloned
	case []any:
		cloned := make([]any, len(typed))
		for i, item := range typed {
			cloned[i] = cloneJSONValue(item)
		}
		return cloned
	default:
		return value
	}
}
