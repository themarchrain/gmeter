package workbench

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"gmeter/internal/httpclient"
)

type staticDebugSender struct {
	response DebugResponse
}

func (s staticDebugSender) Send(ctx context.Context, request ResolvedRequest) DebugResponse {
	return s.response
}

func debugHeaderValues(headers []Header, name string) []string {
	var values []string
	for _, header := range headers {
		if strings.EqualFold(header.Name, name) {
			values = append(values, header.Value)
		}
	}
	return values
}

func TestSendDebugShowsActualRequestAndResponse(t *testing.T) {
	var (
		mu       sync.Mutex
		gotQuery string
		gotMulti []string
		gotBody  string
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		gotQuery = r.URL.RawQuery
		gotMulti = r.Header.Values("X-Multi")
		gotBody = string(body)
		mu.Unlock()

		w.Header().Set("X-Server", "one")
		w.Header().Add("X-Multi", "a")
		w.Header().Add("X-Multi", "b")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()

	request := ResolvedRequest{
		Method: "POST",
		URL:    server.URL + "/debug?tag=one&tag=two",
		Headers: []Header{
			{Name: "X-Multi", Value: "first"},
			{Name: "X-Multi", Value: "second"},
			{Name: "Content-Type", Value: "application/json"},
		},
		Body: `{"in":1}`,
	}
	sender := HTTPDebugSender{Client: httpclient.NewDebugClient(5000, httpclient.DefaultDebugBodyLimit)}

	result := SendDebug(context.Background(), request, sender)
	if result.Error != "" {
		t.Fatalf("SendDebug() error = %q", result.Error)
	}
	if result.StatusCode != http.StatusCreated {
		t.Errorf("StatusCode = %d, want 201", result.StatusCode)
	}
	if result.Target != request.URL {
		t.Errorf("Target = %q, want %q", result.Target, request.URL)
	}
	if result.Duration <= 0 {
		t.Errorf("Duration = %v, want a measured duration", result.Duration)
	}
	if got := debugHeaderValues(result.Headers, "X-Server"); len(got) != 1 || got[0] != "one" {
		t.Errorf("X-Server values = %v, want [one]", got)
	}
	if got := debugHeaderValues(result.Headers, "X-Multi"); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Errorf("X-Multi values = %v, want [a b]", got)
	}
	if string(result.Body) != `{"ok":true}` {
		t.Errorf("Body = %q", result.Body)
	}
	if result.Presentation.Kind != BodyJSON || !result.Presentation.JSONValid {
		t.Errorf("presentation = %+v, want formatted JSON", result.Presentation)
	}
	if result.Presentation.FormattedJSON == "" || !strings.Contains(result.Presentation.FormattedJSON, "\n") {
		t.Errorf("FormattedJSON = %q, want indented JSON", result.Presentation.FormattedJSON)
	}
	if result.Request.URL != request.URL || result.Request.Method != request.Method {
		t.Errorf("result request = %+v, want the request that was sent", result.Request)
	}

	mu.Lock()
	defer mu.Unlock()
	if gotQuery != "tag=one&tag=two" {
		t.Errorf("server query = %q, want tag=one&tag=two", gotQuery)
	}
	if len(gotMulti) != 2 || gotMulti[0] != "first" || gotMulti[1] != "second" {
		t.Errorf("server X-Multi = %v, want [first second]", gotMulti)
	}
	if gotBody != `{"in":1}` {
		t.Errorf("server body = %q", gotBody)
	}
}

func TestSendDebugShowsFailureReasonWithoutSecrets(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	failureURL := server.URL + "/fail?token=super-secret-token"
	server.Close()

	request := ResolvedRequest{
		Method:  "GET",
		URL:     failureURL,
		Headers: []Header{{Name: "Authorization", Value: "Bearer header-secret"}},
	}
	sender := HTTPDebugSender{Client: httpclient.NewDebugClient(5000, httpclient.DefaultDebugBodyLimit)}

	result := SendDebug(context.Background(), request, sender)
	if result.Error == "" {
		t.Fatal("Error = empty, want a transport failure reason")
	}
	if result.StatusCode != 0 {
		t.Errorf("StatusCode = %d, want 0", result.StatusCode)
	}
	if strings.Contains(result.Error, "super-secret-token") || strings.Contains(result.Error, "header-secret") {
		t.Errorf("failure reason leaked a secret: %q", result.Error)
	}
}

func TestDebugResponsePresentation(t *testing.T) {
	tests := []struct {
		name          string
		body          []byte
		truncated     bool
		wantKind      BodyKind
		wantJSONValid bool
		wantNote      bool
	}{
		{name: "json", body: []byte(`{"b":1,"a":2}`), wantKind: BodyJSON, wantJSONValid: true},
		{name: "plain text", body: []byte("hello"), wantKind: BodyText},
		{name: "invalid json text", body: []byte(`{"a":`), wantKind: BodyText},
		{name: "non utf8", body: []byte{'a', 0xff, 0xfe, 'b'}, wantKind: BodyBinary, wantNote: true},
		{name: "truncated text", body: []byte("hello"), truncated: true, wantKind: BodyText, wantNote: true},
		{name: "truncated json", body: []byte(`{"a":1}`), truncated: true, wantKind: BodyJSON, wantJSONValid: true, wantNote: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sender := staticDebugSender{response: DebugResponse{StatusCode: 200, Body: tt.body, BodyTruncated: tt.truncated}}
			result := SendDebug(context.Background(), ResolvedRequest{Method: "GET", URL: "https://api.example.test"}, sender)
			if result.Presentation.Kind != tt.wantKind {
				t.Errorf("Kind = %q, want %q", result.Presentation.Kind, tt.wantKind)
			}
			if result.Presentation.JSONValid != tt.wantJSONValid {
				t.Errorf("JSONValid = %v, want %v", result.Presentation.JSONValid, tt.wantJSONValid)
			}
			if result.Presentation.Truncated != tt.truncated {
				t.Errorf("Truncated = %v, want %v", result.Presentation.Truncated, tt.truncated)
			}
			if tt.wantNote && result.Presentation.Note == "" {
				t.Error("Note = empty, want a truncation or unsupported-content note")
			}
			if !tt.wantNote && result.Presentation.Note != "" {
				t.Errorf("Note = %q, want empty", result.Presentation.Note)
			}
		})
	}
}

func TestDesktopRedirectStaysOnConfirmedOrigin(t *testing.T) {
	var crossHits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		crossHits.Add(1)
		_, _ = w.Write([]byte("cross target"))
	}))
	defer target.Close()

	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/same":
			http.Redirect(w, r, "/final", http.StatusFound)
		case "/final":
			w.Header().Set("X-Final", "yes")
			_, _ = w.Write([]byte("final body"))
		case "/cross":
			http.Redirect(w, r, target.URL+"/target", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer origin.Close()
	sender := HTTPDebugSender{Client: httpclient.NewDebugClient(5000, httpclient.DefaultDebugBodyLimit)}

	same := SendDebug(context.Background(), ResolvedRequest{Method: "GET", URL: origin.URL + "/same"}, sender)
	if same.Error != "" {
		t.Fatalf("same-origin redirect error = %q", same.Error)
	}
	if same.StatusCode != http.StatusOK || string(same.Body) != "final body" {
		t.Errorf("same-origin result = %d %q, want final response", same.StatusCode, same.Body)
	}
	if same.Target != origin.URL+"/final" {
		t.Errorf("same-origin target = %q, want final target", same.Target)
	}
	if same.CrossOriginRedirect {
		t.Error("same-origin redirect marked as cross-origin")
	}
	if same.Request.URL != origin.URL+"/same" {
		t.Errorf("result request URL = %q, want the initiating target", same.Request.URL)
	}

	cross := SendDebug(context.Background(), ResolvedRequest{Method: "POST", URL: origin.URL + "/cross"}, sender)
	if !cross.CrossOriginRedirect {
		t.Error("cross-origin redirect was not reported")
	}
	if cross.Error == "" || !strings.Contains(cross.Error, "cross-origin") {
		t.Errorf("cross-origin error = %q", cross.Error)
	}
	if strings.Contains(cross.Error, target.URL) {
		t.Errorf("cross-origin error leaked the redirect target: %q", cross.Error)
	}
	if cross.StatusCode != http.StatusFound {
		t.Errorf("cross-origin status = %d, want the blocked redirect status 302", cross.StatusCode)
	}
	if cross.Target != origin.URL+"/cross" {
		t.Errorf("cross-origin target = %q, want the initiating target", cross.Target)
	}
	if cross.Request.Method != "POST" || cross.Request.URL != origin.URL+"/cross" {
		t.Errorf("cross-origin draft request = %+v, want the initiating request", cross.Request)
	}
	if hits := crossHits.Load(); hits != 0 {
		t.Errorf("cross-origin target received %d requests, want 0", hits)
	}
}
