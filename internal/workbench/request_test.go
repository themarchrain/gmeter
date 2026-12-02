package workbench

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type mapCredentialLookup struct {
	values map[string]string
	calls  []string
	err    error
}

func (l *mapCredentialLookup) Lookup(ctx context.Context, name string) (string, error) {
	l.calls = append(l.calls, name)
	if l.err != nil {
		return "", l.err
	}
	value, ok := l.values[name]
	if !ok {
		return "", errors.New("credential not found")
	}
	return value, nil
}

func TestResolveSameRequestInTwoEnvironments(t *testing.T) {
	request := Request{ID: "req-1", Name: "Users", Method: "GET", URL: "users"}
	dev := &Environment{ID: "env-dev", Name: "Development", BaseURL: "https://dev.example.test/v1/"}
	testEnv := &Environment{ID: "env-test", Name: "Test", BaseURL: "https://test.example.test/root/"}

	devResolved, err := ResolveRequest(context.Background(), request, dev, nil)
	if err != nil {
		t.Fatalf("ResolveRequest(dev) error = %v", err)
	}
	testResolved, err := ResolveRequest(context.Background(), request, testEnv, nil)
	if err != nil {
		t.Fatalf("ResolveRequest(test) error = %v", err)
	}
	if devResolved.URL != "https://dev.example.test/v1/users" {
		t.Errorf("dev URL = %q, want https://dev.example.test/v1/users", devResolved.URL)
	}
	if testResolved.URL != "https://test.example.test/root/users" {
		t.Errorf("test URL = %q, want https://test.example.test/root/users", testResolved.URL)
	}
	if request.URL != "users" {
		t.Errorf("request URL mutated to %q", request.URL)
	}
	if dev.BaseURL != "https://dev.example.test/v1/" || testEnv.BaseURL != "https://test.example.test/root/" {
		t.Error("environment mutated during resolution")
	}
}

func TestResolveRelativePathReferenceRules(t *testing.T) {
	tests := []struct {
		name    string
		baseURL string
		url     string
		want    string
	}{
		{name: "relative against directory base", baseURL: "https://api.example.test/v1/", url: "users", want: "https://api.example.test/v1/users"},
		{name: "absolute path against directory base", baseURL: "https://api.example.test/v1/", url: "/users", want: "https://api.example.test/users"},
		{name: "relative against file-like base", baseURL: "https://api.example.test/v1", url: "users", want: "https://api.example.test/users"},
		{name: "relative against host-only base", baseURL: "https://api.example.test", url: "users", want: "https://api.example.test/users"},
		{name: "query-only reference keeps base path", baseURL: "https://api.example.test/v1/", url: "?page=2", want: "https://api.example.test/v1/?page=2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := Request{Method: "GET", URL: tt.url}
			env := &Environment{BaseURL: tt.baseURL}
			resolved, err := ResolveRequest(context.Background(), request, env, nil)
			if err != nil {
				t.Fatalf("ResolveRequest() error = %v", err)
			}
			if resolved.URL != tt.want {
				t.Errorf("URL = %q, want %q", resolved.URL, tt.want)
			}
		})
	}
}

func TestResolveAbsoluteURLAndRepeatedQuery(t *testing.T) {
	request := Request{
		Method: "POST",
		URL:    "https://api.example.test/v1/items?tag=a%2Fb&tag=two",
		Query: []QueryParam{
			{Name: "tag", Value: "c d"},
			{Name: "tag", Value: "e"},
		},
	}
	env := &Environment{BaseURL: "https://other.example.test"}

	resolved, err := ResolveRequest(context.Background(), request, env, nil)
	if err != nil {
		t.Fatalf("ResolveRequest() error = %v", err)
	}
	want := "https://api.example.test/v1/items?tag=a%2Fb&tag=two&tag=c+d&tag=e"
	if resolved.URL != want {
		t.Errorf("URL = %q, want %q", resolved.URL, want)
	}

	withoutEnv, err := ResolveRequest(context.Background(), request, nil, nil)
	if err != nil {
		t.Fatalf("ResolveRequest() without env error = %v", err)
	}
	if withoutEnv.URL != want {
		t.Errorf("absolute URL changed with environment: %q", withoutEnv.URL)
	}
}

func TestResolveRejectsMissingVariablesAndCredentials(t *testing.T) {
	validEnv := &Environment{BaseURL: "https://api.example.test", Variables: map[string]string{"id": "42"}}

	t.Run("missing variable", func(t *testing.T) {
		request := Request{Method: "GET", URL: "users/{{userId}}"}
		resolved, err := ResolveRequest(context.Background(), request, &Environment{BaseURL: "https://api.example.test"}, nil)
		if !errors.Is(err, ErrMissingVariable) {
			t.Fatalf("error = %v, want ErrMissingVariable", err)
		}
		if resolved.URL != "" {
			t.Errorf("resolved URL = %q, want no executable request", resolved.URL)
		}
	})

	t.Run("malformed template", func(t *testing.T) {
		request := Request{Method: "GET", URL: "users/{{1bad}}"}
		_, err := ResolveRequest(context.Background(), request, validEnv, nil)
		if !errors.Is(err, ErrInvalidTemplate) {
			t.Fatalf("error = %v, want ErrInvalidTemplate", err)
		}
	})

	t.Run("template in host", func(t *testing.T) {
		request := Request{Method: "GET", URL: "https://{{host}}/users"}
		_, err := ResolveRequest(context.Background(), request, validEnv, nil)
		if !errors.Is(err, ErrInvalidTarget) {
			t.Fatalf("error = %v, want ErrInvalidTarget", err)
		}
	})

	t.Run("template in scheme", func(t *testing.T) {
		request := Request{Method: "GET", URL: "{{scheme}}://api.example.test/users"}
		_, err := ResolveRequest(context.Background(), request, validEnv, nil)
		if !errors.Is(err, ErrInvalidTarget) {
			t.Fatalf("error = %v, want ErrInvalidTarget", err)
		}
	})

	t.Run("protocol relative path", func(t *testing.T) {
		request := Request{Method: "GET", URL: "//evil.example.test/users"}
		_, err := ResolveRequest(context.Background(), request, validEnv, nil)
		if !errors.Is(err, ErrInvalidTarget) {
			t.Fatalf("error = %v, want ErrInvalidTarget", err)
		}
	})

	t.Run("substitution produces invalid url", func(t *testing.T) {
		env := &Environment{BaseURL: "https://api.example.test", Variables: map[string]string{"id": "%"}}
		request := Request{Method: "GET", URL: "users/{{id}}"}
		_, err := ResolveRequest(context.Background(), request, env, nil)
		if !errors.Is(err, ErrInvalidTarget) {
			t.Fatalf("error = %v, want ErrInvalidTarget", err)
		}
	})

	t.Run("missing credential", func(t *testing.T) {
		lookup := &mapCredentialLookup{values: map[string]string{}}
		request := Request{
			Method:  "GET",
			URL:     "users",
			Headers: []Header{{Name: "Authorization", Credential: "api-token"}},
		}
		resolved, err := ResolveRequest(context.Background(), request, validEnv, lookup)
		if !errors.Is(err, ErrCredentialUnavailable) {
			t.Fatalf("error = %v, want ErrCredentialUnavailable", err)
		}
		if len(resolved.Headers) != 0 {
			t.Errorf("resolved headers = %v, want no executable request", resolved.Headers)
		}
		if len(lookup.calls) != 1 || lookup.calls[0] != "api-token" {
			t.Errorf("credential lookup calls = %v, want [api-token]", lookup.calls)
		}
	})

	t.Run("empty credential value", func(t *testing.T) {
		lookup := &mapCredentialLookup{values: map[string]string{"api-token": ""}}
		request := Request{Method: "GET", URL: "users", Headers: []Header{{Name: "Authorization", Credential: "api-token"}}}
		_, err := ResolveRequest(context.Background(), request, validEnv, lookup)
		if !errors.Is(err, ErrCredentialUnavailable) {
			t.Fatalf("error = %v, want ErrCredentialUnavailable", err)
		}
	})

	t.Run("invalid target before credential lookup", func(t *testing.T) {
		lookup := &mapCredentialLookup{values: map[string]string{"api-token": "Bearer secret"}}
		request := Request{Method: "GET", URL: "users", Headers: []Header{{Name: "Authorization", Credential: "api-token"}}}
		_, err := ResolveRequest(context.Background(), request, nil, lookup)
		if !errors.Is(err, ErrEnvironmentRequired) {
			t.Fatalf("error = %v, want ErrEnvironmentRequired", err)
		}
		if len(lookup.calls) != 0 {
			t.Errorf("credential lookup ran before target validation: %v", lookup.calls)
		}
	})

	t.Run("header with value and credential", func(t *testing.T) {
		lookup := &mapCredentialLookup{values: map[string]string{"api-token": "Bearer secret"}}
		request := Request{Method: "GET", URL: "users", Headers: []Header{{Name: "Authorization", Value: "literal", Credential: "api-token"}}}
		_, err := ResolveRequest(context.Background(), request, validEnv, lookup)
		if !errors.Is(err, ErrInvalidHeader) {
			t.Fatalf("error = %v, want ErrInvalidHeader", err)
		}
	})
}

func TestResolveRejectsInvalidBaseURLs(t *testing.T) {
	tests := []struct {
		name    string
		baseURL string
	}{
		{name: "userinfo", baseURL: "https://user:pass@api.example.test"},
		{name: "query", baseURL: "https://api.example.test/?token=1"},
		{name: "fragment", baseURL: "https://api.example.test/#top"},
		{name: "unsupported scheme", baseURL: "ftp://api.example.test"},
		{name: "no host", baseURL: "https:///path"},
		{name: "template", baseURL: "https://{{host}}"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := Request{Method: "GET", URL: "users"}
			env := &Environment{BaseURL: tt.baseURL}
			_, err := ResolveRequest(context.Background(), request, env, nil)
			if !errors.Is(err, ErrInvalidBaseURL) {
				t.Fatalf("error = %v, want ErrInvalidBaseURL", err)
			}
		})
	}
}

func TestResolveVariablesReplaceOnlyOnce(t *testing.T) {
	env := &Environment{
		BaseURL:   "https://api.example.test",
		Variables: map[string]string{"name": "world", "nested": "{{name}}"},
	}
	request := Request{
		Method:  "POST",
		URL:     "greet/{{name}}?q={{nested}}",
		Headers: []Header{{Name: "X-Nested", Value: "{{nested}}"}},
		Body:    "hello {{name}}",
	}

	resolved, err := ResolveRequest(context.Background(), request, env, nil)
	if err != nil {
		t.Fatalf("ResolveRequest() error = %v", err)
	}
	if resolved.URL != "https://api.example.test/greet/world?q={{name}}" {
		t.Errorf("URL = %q, want one-pass substitution with the literal remaining template", resolved.URL)
	}
	if len(resolved.Headers) != 1 || resolved.Headers[0].Value != "{{name}}" {
		t.Errorf("header = %+v, want literal {{name}} after one pass", resolved.Headers)
	}
	if resolved.Body != "hello world" {
		t.Errorf("body = %q, want hello world", resolved.Body)
	}
}

func TestResolveMaterializesCredentialHeader(t *testing.T) {
	lookup := &mapCredentialLookup{values: map[string]string{"api-token": "Bearer resolved"}}
	request := Request{
		Method:  "GET",
		URL:     "users",
		Headers: []Header{{Name: "Authorization", Credential: "api-token"}, {Name: "Accept", Value: "application/json"}},
	}
	env := &Environment{BaseURL: "https://api.example.test"}

	resolved, err := ResolveRequest(context.Background(), request, env, lookup)
	if err != nil {
		t.Fatalf("ResolveRequest() error = %v", err)
	}
	if len(resolved.Headers) != 2 {
		t.Fatalf("resolved header count = %d, want 2", len(resolved.Headers))
	}
	authorization := resolved.Headers[0]
	if authorization.Name != "Authorization" || authorization.Value != "Bearer resolved" || authorization.Credential != "" {
		t.Errorf("authorization header = %+v, want materialized value without credential reference", authorization)
	}
	if strings.Contains(authorization.Value, "api-token") {
		t.Error("credential name leaked into header value")
	}
}
