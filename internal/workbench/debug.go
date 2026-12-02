package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"time"
	"unicode/utf8"

	"gmeter/internal/httpclient"
)

// BodyKind is the presentation kind of a response body.
type BodyKind string

const (
	BodyText   BodyKind = "text"
	BodyJSON   BodyKind = "json"
	BodyBinary BodyKind = "binary"
)

// DebugPresentation is the display form of a response body.
type DebugPresentation struct {
	Kind          BodyKind
	Text          string
	FormattedJSON string
	JSONValid     bool
	Truncated     bool
	Note          string
}

// DebugResponse is what a debug sender observed.
type DebugResponse struct {
	StatusCode          int
	StatusText          string
	Headers             []Header
	Body                []byte
	BodyTruncated       bool
	Duration            time.Duration
	FinalURL            string
	CrossOriginRedirect bool
	Error               string
}

// DebugSender sends one resolved request for debugging.
type DebugSender interface {
	Send(ctx context.Context, request ResolvedRequest) DebugResponse
}

// HTTPDebugSender adapts the shared HTTP transport for debug sends.
type HTTPDebugSender struct {
	Client *httpclient.DebugClient
}

// Send sends one resolved request.
func (s HTTPDebugSender) Send(ctx context.Context, request ResolvedRequest) DebugResponse {
	if s.Client == nil {
		return DebugResponse{Error: "debug client is not configured"}
	}
	headers := make([]httpclient.DebugHeader, 0, len(request.Headers))
	for _, header := range request.Headers {
		headers = append(headers, httpclient.DebugHeader{Name: header.Name, Value: header.Value})
	}
	response := s.Client.Do(ctx, httpclient.DebugRequest{
		Method:  request.Method,
		URL:     request.URL,
		Headers: headers,
		Body:    request.Body,
	})
	result := DebugResponse{
		StatusCode:          response.StatusCode,
		StatusText:          response.StatusText,
		Body:                response.Body,
		BodyTruncated:       response.BodyTruncated,
		Duration:            response.Duration,
		FinalURL:            response.FinalURL,
		CrossOriginRedirect: response.CrossOriginRedirect,
		Error:               response.Error,
	}
	result.Headers = make([]Header, 0, len(response.Headers))
	for _, header := range response.Headers {
		result.Headers = append(result.Headers, Header{Name: header.Name, Value: header.Value})
	}
	return result
}

// DebugResult is the observable result of one debug send.
type DebugResult struct {
	Request             ResolvedRequest
	StatusCode          int
	StatusText          string
	Headers             []Header
	Body                []byte
	BodyTruncated       bool
	Duration            time.Duration
	Target              string
	CrossOriginRedirect bool
	Error               string
	Presentation        DebugPresentation
}

// SendDebug sends one request and presents the response.
func SendDebug(ctx context.Context, request ResolvedRequest, sender DebugSender) DebugResult {
	if ctx == nil {
		ctx = context.Background()
	}
	result := DebugResult{Request: request, Target: request.URL}
	if sender == nil {
		result.Error = "debug sender is not configured"
		result.Presentation = presentDebugBody(nil, false)
		return result
	}

	response := sender.Send(ctx, request)
	result.StatusCode = response.StatusCode
	result.StatusText = response.StatusText
	result.Headers = response.Headers
	result.Body = response.Body
	result.BodyTruncated = response.BodyTruncated
	result.Duration = response.Duration
	result.Target = request.URL
	if response.FinalURL != "" {
		result.Target = response.FinalURL
	}
	result.CrossOriginRedirect = response.CrossOriginRedirect
	result.Error = response.Error
	result.Presentation = presentDebugBody(response.Body, response.BodyTruncated)
	return result
}

func presentDebugBody(body []byte, truncated bool) DebugPresentation {
	presentation := DebugPresentation{Truncated: truncated}
	if !utf8.Valid(body) {
		presentation.Kind = BodyBinary
		presentation.Note = "response body is not valid UTF-8"
		if truncated {
			presentation.Note += "; response body was truncated"
		}
		return presentation
	}

	presentation.Text = string(body)
	if len(body) > 0 && json.Valid(body) {
		presentation.Kind = BodyJSON
		presentation.JSONValid = true
		var formatted bytes.Buffer
		if err := json.Indent(&formatted, body, "", "  "); err == nil {
			presentation.FormattedJSON = formatted.String()
		} else {
			presentation.FormattedJSON = string(body)
		}
	} else {
		presentation.Kind = BodyText
	}
	if truncated {
		presentation.Note = "response body was truncated"
	}
	return presentation
}
