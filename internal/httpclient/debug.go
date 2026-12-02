package httpclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// DefaultDebugBodyLimit is the default display and presentation body limit.
const DefaultDebugBodyLimit int64 = 1 << 20

// DebugHeader is one header value in wire order.
type DebugHeader struct {
	Name  string
	Value string
}

// DebugRequest is one HTTP request sent by the debug client.
type DebugRequest struct {
	Method  string
	URL     string
	Headers []DebugHeader
	Body    string
}

// DebugResponse is one observed HTTP response or transport failure.
type DebugResponse struct {
	StatusCode          int
	StatusText          string
	Headers             []DebugHeader
	Body                []byte
	BodyTruncated       bool
	Duration            time.Duration
	FinalURL            string
	CrossOriginRedirect bool
	Error               string
}

// DebugClient sends desktop debug requests with a bounded body.
type DebugClient struct {
	timeout time.Duration
	maxBody int64
}

// NewDebugClient returns a debug client with a per-request timeout.
func NewDebugClient(timeoutMs int, maxBodyBytes int64) *DebugClient {
	if maxBodyBytes <= 0 {
		maxBodyBytes = DefaultDebugBodyLimit
	}
	return &DebugClient{
		timeout: time.Duration(timeoutMs) * time.Millisecond,
		maxBody: maxBodyBytes,
	}
}

// Do sends one request and returns the observed response.
func (c *DebugClient) Do(ctx context.Context, request DebugRequest) DebugResponse {
	start := time.Now()
	response := DebugResponse{}
	if ctx == nil {
		ctx = context.Background()
	}

	var body io.Reader
	if request.Body != "" {
		body = strings.NewReader(request.Body)
	}
	httpRequest, err := http.NewRequestWithContext(ctx, request.Method, request.URL, body)
	if err != nil {
		response.Error = sanitizeTransportError(err)
		response.Duration = time.Since(start)
		return response
	}
	for _, header := range request.Headers {
		httpRequest.Header.Add(header.Name, header.Value)
	}

	client := &http.Client{Timeout: c.timeout}
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) == 0 {
			return nil
		}
		if !sameOrigin(via[0].URL, next.URL) {
			return http.ErrUseLastResponse
		}
		if len(via) >= 10 {
			return errors.New("too many redirects")
		}
		return nil
	}

	httpResponse, err := client.Do(httpRequest)
	if err != nil {
		response.Error = sanitizeTransportError(err)
		response.Duration = time.Since(start)
		return response
	}
	defer httpResponse.Body.Close()

	response.StatusCode = httpResponse.StatusCode
	response.StatusText = httpResponse.Status
	response.FinalURL = httpResponse.Request.URL.String()
	response.Headers = flattenDebugHeaders(httpResponse.Header)

	if httpResponse.StatusCode >= 300 && httpResponse.StatusCode < 400 {
		if location := httpResponse.Header.Get("Location"); location != "" {
			target, parseErr := httpResponse.Request.URL.Parse(location)
			if parseErr != nil || !sameOrigin(httpResponse.Request.URL, target) {
				response.CrossOriginRedirect = true
				response.Error = "cross-origin redirect was not followed"
			}
		}
	}

	limited := io.LimitReader(httpResponse.Body, c.maxBody+1)
	data, readErr := io.ReadAll(limited)
	if readErr != nil {
		response.Error = "failed to read response body"
		response.Duration = time.Since(start)
		return response
	}
	if int64(len(data)) > c.maxBody {
		response.BodyTruncated = true
		data = data[:c.maxBody]
		response.Body = data
		if _, drainErr := io.Copy(io.Discard, httpResponse.Body); drainErr != nil {
			response.Error = "failed to read response body"
			response.Duration = time.Since(start)
			return response
		}
	}
	response.Body = data
	response.Duration = time.Since(start)
	return response
}

func flattenDebugHeaders(headers http.Header) []DebugHeader {
	names := make([]string, 0, len(headers))
	for name := range headers {
		names = append(names, name)
	}
	sort.Strings(names)
	flattened := make([]DebugHeader, 0, len(headers))
	for _, name := range names {
		for _, value := range headers[name] {
			flattened = append(flattened, DebugHeader{Name: name, Value: value})
		}
	}
	return flattened
}

func sameOrigin(first, second *url.URL) bool {
	return strings.EqualFold(originOf(first), originOf(second))
}

func originOf(target *url.URL) string {
	if target == nil {
		return ""
	}
	return strings.ToLower(target.Scheme) + "://" + strings.ToLower(target.Host)
}

func sanitizeTransportError(err error) string {
	var urlError *url.Error
	if errors.As(err, &urlError) {
		if urlError.Err != nil {
			return fmt.Sprintf("request failed: %v", urlError.Err)
		}
		return "request failed"
	}
	if err == nil {
		return ""
	}
	return "request failed"
}
