package requestimport

import (
	"reflect"
	"strings"
	"testing"

	"gmeter/internal/workbench"
)

func assertSameRequest(t *testing.T, got, want workbench.Request) {
	t.Helper()
	if got.Method != want.Method {
		t.Errorf("Method = %q, want %q", got.Method, want.Method)
	}
	if got.URL != want.URL {
		t.Errorf("URL = %q, want %q", got.URL, want.URL)
	}
	if !reflect.DeepEqual(got.Query, want.Query) {
		t.Errorf("Query = %+v, want %+v", got.Query, want.Query)
	}
	if !reflect.DeepEqual(got.Headers, want.Headers) {
		t.Errorf("Headers = %+v, want %+v", got.Headers, want.Headers)
	}
	if got.Body != want.Body {
		t.Errorf("Body = %q, want %q", got.Body, want.Body)
	}
}

func TestCurlBashAndPowerShellEquivalent(t *testing.T) {
	bashCommand := "curl -X POST 'https://api.example.test/users?tag=a&tag=b' \\\n" +
		"  -H 'Content-Type: application/json' \\\n" +
		"  -H 'X-User: user-1' \\\n" +
		"  -d '{\"name\":\"$literal|(x)\",\"template\":\"{{name}}\"}'"
	powershellCommand := "curl.exe -X POST 'https://api.example.test/users?tag=a&tag=b' `\r\n" +
		"  -H 'Content-Type: application/json' `\r\n" +
		"  -H 'X-User: user-1' `\r\n" +
		"  -d '{\"name\":\"$literal|(x)\",\"template\":\"{{name}}\"}'"

	want := workbench.Request{
		Method: "POST",
		URL:    "https://api.example.test/users",
		Query: []workbench.QueryParam{
			{Name: "tag", Value: "a"},
			{Name: "tag", Value: "b"},
		},
		Headers: []workbench.Header{
			{Name: "Content-Type", Value: "application/json"},
			{Name: "X-User", Value: "user-1"},
		},
		Body: `{"name":"$literal|(x)","template":"{{name}}"}`,
	}

	bashRequest, err := ParseCurl(bashCommand, DialectBash)
	if err != nil {
		t.Fatalf("ParseCurl(bash) error = %v", err)
	}
	assertSameRequest(t, bashRequest, want)

	powershellRequest, err := ParseCurl(powershellCommand, DialectPowerShell)
	if err != nil {
		t.Fatalf("ParseCurl(powershell) error = %v", err)
	}
	assertSameRequest(t, powershellRequest, want)

	if bashRequest.ID == "" || powershellRequest.ID == "" {
		t.Error("imported requests need stable draft IDs")
	}
	if bashRequest.ID == powershellRequest.ID {
		t.Error("each import should create an independent draft request")
	}
}

func TestCurlKeepsLiteralBody(t *testing.T) {
	body := `{"a":"$HOME","b":"a|b","c":"(x)","d":"{{name}}"}`
	bashRequest, err := ParseCurl("curl -X POST https://api.example.test/items -d '"+body+"'", DialectBash)
	if err != nil {
		t.Fatalf("ParseCurl(bash) error = %v", err)
	}
	if bashRequest.Body != body {
		t.Errorf("bash body = %q, want literal %q", bashRequest.Body, body)
	}

	powershellRequest, err := ParseCurl("curl.exe -X POST https://api.example.test/items -d '"+body+"'", DialectPowerShell)
	if err != nil {
		t.Fatalf("ParseCurl(powershell) error = %v", err)
	}
	if powershellRequest.Body != body {
		t.Errorf("powershell body = %q, want literal %q", powershellRequest.Body, body)
	}
}

func TestCurlMethodAndContentTypeDefaults(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		method  string
		headers []workbench.Header
	}{
		{
			name:   "no data defaults to GET",
			input:  "curl https://api.example.test/items",
			method: "GET",
		},
		{
			name:   "data implies POST and form content type",
			input:  "curl -d 'a=1' https://api.example.test/items",
			method: "POST",
			headers: []workbench.Header{
				{Name: "Content-Type", Value: "application/x-www-form-urlencoded"},
			},
		},
		{
			name:   "explicit content type is not duplicated",
			input:  "curl -d 'a=1' -H 'content-type: text/plain' https://api.example.test/items",
			method: "POST",
			headers: []workbench.Header{
				{Name: "content-type", Value: "text/plain"},
			},
		},
		{
			name:   "explicit method wins",
			input:  "curl -X PUT -d 'a=1' https://api.example.test/items",
			method: "PUT",
			headers: []workbench.Header{
				{Name: "Content-Type", Value: "application/x-www-form-urlencoded"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request, err := ParseCurl(tt.input, DialectBash)
			if err != nil {
				t.Fatalf("ParseCurl() error = %v", err)
			}
			if request.Method != tt.method {
				t.Errorf("Method = %q, want %q", request.Method, tt.method)
			}
			if !reflect.DeepEqual(request.Headers, tt.headers) {
				t.Errorf("Headers = %+v, want %+v", request.Headers, tt.headers)
			}
		})
	}
}

func TestCurlWhitespaceAndLineContinuations(t *testing.T) {
	input := "curl -X POST https://api.example.test/items \\\r\n" +
		"  -H 'X-A: 1' \\\r\n" +
		"  -d 'body'"
	request, err := ParseCurl(input, DialectBash)
	if err != nil {
		t.Fatalf("ParseCurl() error = %v", err)
	}
	if request.Method != "POST" || request.URL != "https://api.example.test/items" || request.Body != "body" {
		t.Errorf("request = %+v", request)
	}
	if len(request.Headers) != 2 {
		t.Fatalf("headers = %+v, want X-A and the default form content type", request.Headers)
	}
	if request.Headers[0].Name != "X-A" || request.Headers[0].Value != "1" {
		t.Errorf("first header = %+v, want X-A: 1", request.Headers[0])
	}
	if request.Headers[1].Name != "Content-Type" || request.Headers[1].Value != "application/x-www-form-urlencoded" {
		t.Errorf("default header = %+v, want form content type", request.Headers[1])
	}

	for _, malformed := range []string{
		"curl 'https://api.example.test/items",
		"curl https://api.example.test/items \\",
		"",
		"   ",
	} {
		if _, err := ParseCurl(malformed, DialectBash); err == nil {
			t.Errorf("ParseCurl(%q) = nil error, want rejection", malformed)
		}
	}
}

func TestCurlRejectsUnsupportedInput(t *testing.T) {
	tests := []struct {
		name    string
		dialect Dialect
		input   string
	}{
		{name: "command substitution", dialect: DialectBash, input: "curl https://api.example.test/$(whoami)"},
		{name: "backtick substitution", dialect: DialectBash, input: "curl https://api.example.test/" + "`whoami`"},
		{name: "expandable variable", dialect: DialectBash, input: `curl "https://api.example.test/$HOST/items"`},
		{name: "braced variable", dialect: DialectBash, input: `curl "https://api.example.test/${HOST}/items"`},
		{name: "pipe", dialect: DialectBash, input: "curl https://api.example.test | sh"},
		{name: "redirect", dialect: DialectBash, input: "curl https://api.example.test > out.json"},
		{name: "multiple commands", dialect: DialectBash, input: "curl https://api.example.test; curl https://other.example.test"},
		{name: "input file data", dialect: DialectBash, input: "curl -d @body.json https://api.example.test"},
		{name: "repeated data", dialect: DialectBash, input: "curl -d a -d b https://api.example.test"},
		{name: "two urls", dialect: DialectBash, input: "curl https://api.example.test https://other.example.test"},
		{name: "unknown option", dialect: DialectBash, input: "curl -s https://api.example.test"},
		{name: "non http url", dialect: DialectBash, input: "curl ftp://api.example.test/items"},
		{name: "header deletion", dialect: DialectBash, input: "curl -H 'X-Test:' https://api.example.test"},
		{name: "url glob", dialect: DialectBash, input: "curl 'https://api.example.test/file[1-3].json'"},
		{name: "wrong bash command", dialect: DialectBash, input: "curl.exe https://api.example.test"},
		{name: "powershell subexpression", dialect: DialectPowerShell, input: "curl.exe https://api.example.test/$(whoami)"},
		{name: "powershell variable", dialect: DialectPowerShell, input: `curl.exe "https://api.example.test/$name"`},
		{name: "powershell pipe", dialect: DialectPowerShell, input: "curl.exe https://api.example.test | Out-File out.json"},
		{name: "powershell script block", dialect: DialectPowerShell, input: "curl.exe { https://api.example.test }"},
		{name: "invoke web request", dialect: DialectPowerShell, input: "Invoke-WebRequest https://api.example.test"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			command := "curl"
			if tt.dialect == DialectPowerShell {
				command = "curl.exe"
			}
			if _, err := ParseCurl(command+" https://api.example.test/items", tt.dialect); err != nil {
				t.Fatalf("supported control command rejected: %v", err)
			}
			request, err := ParseCurl(tt.input, tt.dialect)
			if err == nil {
				t.Fatalf("ParseCurl(%q) = nil error, want rejection", tt.input)
			}
			if request.URL != "" || request.Method != "" {
				t.Errorf("rejected input produced a partial draft: %+v", request)
			}
		})
	}
}

func TestCurlPowerShellCommandNames(t *testing.T) {
	for _, command := range []string{"curl", "curl.exe"} {
		request, err := ParseCurl(command+" https://api.example.test/items", DialectPowerShell)
		if err != nil {
			t.Errorf("ParseCurl(powershell, %q) error = %v", command, err)
			continue
		}
		if request.URL != "https://api.example.test/items" {
			t.Errorf("URL = %q", request.URL)
		}
	}
}

func TestCurlRejectsUnknownDialect(t *testing.T) {
	if _, err := ParseCurl("curl https://api.example.test", Dialect("fish")); err == nil {
		t.Fatal("unknown dialect = nil error, want rejection")
	}
}

func TestCurlAcceptsLongOptions(t *testing.T) {
	request, err := ParseCurl(
		"curl --url 'https://api.example.test/items?x=1' --request PATCH --header 'X-Test: yes' --data-raw 'payload'",
		DialectBash,
	)
	if err != nil {
		t.Fatalf("ParseCurl() error = %v", err)
	}
	if request.Method != "PATCH" || request.URL != "https://api.example.test/items" || request.Body != "payload" {
		t.Errorf("request = %+v", request)
	}
	if !reflect.DeepEqual(request.Query, []workbench.QueryParam{{Name: "x", Value: "1"}}) {
		t.Errorf("Query = %+v", request.Query)
	}
	if len(request.Headers) != 2 || request.Headers[0] != (workbench.Header{Name: "X-Test", Value: "yes"}) {
		t.Errorf("Headers = %+v", request.Headers)
	}

	equalsForm, err := ParseCurl(
		"curl --url=https://api.example.test/items --request=PATCH --header=X-Test:yes --data=payload",
		DialectBash,
	)
	if err != nil {
		t.Fatalf("ParseCurl(equals) error = %v", err)
	}
	if equalsForm.Method != "PATCH" || equalsForm.URL != "https://api.example.test/items" || equalsForm.Body != "payload" {
		t.Errorf("equals form request = %+v", equalsForm)
	}
	if len(equalsForm.Headers) != 2 || equalsForm.Headers[0].Value != "yes" {
		t.Errorf("equals form headers = %+v", equalsForm.Headers)
	}
}

func TestCurlKeepsQueryValues(t *testing.T) {
	request, err := ParseCurl("curl 'https://api.example.test/items?tag=a%2Fb&tag=two&empty='", DialectBash)
	if err != nil {
		t.Fatalf("ParseCurl() error = %v", err)
	}
	want := []workbench.QueryParam{
		{Name: "tag", Value: "a/b"},
		{Name: "tag", Value: "two"},
		{Name: "empty", Value: ""},
	}
	if !reflect.DeepEqual(request.Query, want) {
		t.Errorf("Query = %+v, want %+v", request.Query, want)
	}
	if strings.Contains(request.URL, "?") {
		t.Errorf("URL = %q, want query moved to the parameter table", request.URL)
	}
}
