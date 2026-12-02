package requestimport

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	"gmeter/internal/workbench"
)

// Dialect selects the command-line quoting rules of a pasted cURL command.
type Dialect string

const (
	DialectBash       Dialect = "bash"
	DialectPowerShell Dialect = "powershell"
)

// ParseCurl parses one static cURL command into an unsaved request draft.
func ParseCurl(input string, dialect Dialect) (workbench.Request, error) {
	var (
		tokens []string
		err    error
	)
	switch dialect {
	case DialectBash:
		tokens, err = lexBash(input)
	case DialectPowerShell:
		tokens, err = lexPowerShell(input)
	default:
		return workbench.Request{}, fmt.Errorf("unsupported dialect %q", dialect)
	}
	if err != nil {
		return workbench.Request{}, err
	}
	if len(tokens) == 0 {
		return workbench.Request{}, errors.New("command is empty")
	}
	if err := validateCommand(tokens[0], dialect); err != nil {
		return workbench.Request{}, err
	}
	return parseCurlArguments(tokens[1:])
}

func validateCommand(command string, dialect Dialect) error {
	switch dialect {
	case DialectBash:
		if command != "curl" {
			return fmt.Errorf("unsupported command %q", command)
		}
	case DialectPowerShell:
		if !strings.EqualFold(command, "curl") && !strings.EqualFold(command, "curl.exe") {
			return fmt.Errorf("unsupported command %q", command)
		}
	}
	return nil
}

func parseCurlArguments(args []string) (workbench.Request, error) {
	var (
		rawURL  string
		method  string
		body    string
		headers []workbench.Header
		hasURL  bool
		hasData bool
	)

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--url":
			value, next, err := optionValue(args, i, arg)
			if err != nil {
				return workbench.Request{}, err
			}
			if hasURL {
				return workbench.Request{}, errors.New("only one url is supported")
			}
			rawURL = value
			hasURL = true
			i = next
		case strings.HasPrefix(arg, "--url="):
			if hasURL {
				return workbench.Request{}, errors.New("only one url is supported")
			}
			rawURL = strings.TrimPrefix(arg, "--url=")
			hasURL = true
		case arg == "-X" || arg == "--request":
			value, next, err := optionValue(args, i, arg)
			if err != nil {
				return workbench.Request{}, err
			}
			method = value
			i = next
		case strings.HasPrefix(arg, "--request="):
			method = strings.TrimPrefix(arg, "--request=")
		case arg == "-H" || arg == "--header":
			value, next, err := optionValue(args, i, arg)
			if err != nil {
				return workbench.Request{}, err
			}
			header, err := parseCurlHeader(value)
			if err != nil {
				return workbench.Request{}, err
			}
			headers = append(headers, header)
			i = next
		case strings.HasPrefix(arg, "--header="):
			header, err := parseCurlHeader(strings.TrimPrefix(arg, "--header="))
			if err != nil {
				return workbench.Request{}, err
			}
			headers = append(headers, header)
		case arg == "-d" || arg == "--data" || arg == "--data-raw" || arg == "--data-binary":
			value, next, err := optionValue(args, i, arg)
			if err != nil {
				return workbench.Request{}, err
			}
			if hasData {
				return workbench.Request{}, errors.New("repeated data options are not supported")
			}
			if strings.HasPrefix(value, "@") {
				return workbench.Request{}, errors.New("reading data from a file or stdin is not supported")
			}
			body = value
			hasData = true
			i = next
		case strings.HasPrefix(arg, "--data-raw="):
			value := strings.TrimPrefix(arg, "--data-raw=")
			if hasData {
				return workbench.Request{}, errors.New("repeated data options are not supported")
			}
			if strings.HasPrefix(value, "@") {
				return workbench.Request{}, errors.New("reading data from a file or stdin is not supported")
			}
			body = value
			hasData = true
		case strings.HasPrefix(arg, "--data-binary="):
			value := strings.TrimPrefix(arg, "--data-binary=")
			if hasData {
				return workbench.Request{}, errors.New("repeated data options are not supported")
			}
			if strings.HasPrefix(value, "@") {
				return workbench.Request{}, errors.New("reading data from a file or stdin is not supported")
			}
			body = value
			hasData = true
		case strings.HasPrefix(arg, "--data="):
			value := strings.TrimPrefix(arg, "--data=")
			if hasData {
				return workbench.Request{}, errors.New("repeated data options are not supported")
			}
			if strings.HasPrefix(value, "@") {
				return workbench.Request{}, errors.New("reading data from a file or stdin is not supported")
			}
			body = value
			hasData = true
		case strings.HasPrefix(arg, "-"):
			return workbench.Request{}, fmt.Errorf("unsupported option %q", arg)
		default:
			if hasURL {
				return workbench.Request{}, errors.New("only one url is supported")
			}
			rawURL = arg
			hasURL = true
		}
	}

	if !hasURL || strings.TrimSpace(rawURL) == "" {
		return workbench.Request{}, errors.New("url is required")
	}

	parsed, err := url.Parse(rawURL)
	if err != nil {
		return workbench.Request{}, fmt.Errorf("invalid url: %w", err)
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https":
	default:
		return workbench.Request{}, errors.New("only http and https urls are supported")
	}
	if parsed.Host == "" {
		return workbench.Request{}, errors.New("url host is missing")
	}
	if parsed.User != nil {
		return workbench.Request{}, errors.New("url user information is not supported")
	}
	if parsed.Fragment != "" {
		return workbench.Request{}, errors.New("url fragments are not supported")
	}
	if hasURLGlob(parsed) {
		return workbench.Request{}, errors.New("url globs are not supported")
	}

	query := splitRawQuery(parsed.RawQuery)
	parsed.RawQuery = ""
	parsed.ForceQuery = false
	parsed.Fragment = ""

	method = strings.ToUpper(strings.TrimSpace(method))
	if method == "" {
		if hasData {
			method = "POST"
		} else {
			method = "GET"
		}
	}
	if strings.ContainsAny(method, " \t\r\n") {
		return workbench.Request{}, errors.New("request method is invalid")
	}
	if hasData && !hasHeader(headers, "Content-Type") {
		headers = append(headers, workbench.Header{Name: "Content-Type", Value: "application/x-www-form-urlencoded"})
	}

	return workbench.Request{
		ID:      workbench.NewID(),
		Name:    "cURL Request",
		Method:  method,
		URL:     parsed.String(),
		Query:   query,
		Headers: headers,
		Body:    body,
	}, nil
}

func optionValue(args []string, index int, option string) (string, int, error) {
	if index+1 >= len(args) {
		return "", index, fmt.Errorf("%s needs a value", option)
	}
	return args[index+1], index + 1, nil
}

func parseCurlHeader(raw string) (workbench.Header, error) {
	index := strings.Index(raw, ":")
	if index < 0 {
		return workbench.Header{}, fmt.Errorf("header %q is missing a colon", raw)
	}
	name := strings.TrimSpace(raw[:index])
	value := strings.TrimSpace(raw[index+1:])
	if name == "" {
		return workbench.Header{}, errors.New("header name is empty")
	}
	if value == "" {
		return workbench.Header{}, fmt.Errorf("header deletion is not supported: %q", name)
	}
	return workbench.Header{Name: name, Value: value}, nil
}

func hasHeader(headers []workbench.Header, name string) bool {
	for _, header := range headers {
		if strings.EqualFold(header.Name, name) {
			return true
		}
	}
	return false
}

func splitRawQuery(raw string) []workbench.QueryParam {
	if raw == "" {
		return nil
	}
	var query []workbench.QueryParam
	for _, pair := range strings.Split(raw, "&") {
		if pair == "" {
			continue
		}
		name, value := pair, ""
		if index := strings.Index(pair, "="); index >= 0 {
			name = pair[:index]
			value = pair[index+1:]
		}
		if decoded, err := url.QueryUnescape(name); err == nil {
			name = decoded
		}
		if decoded, err := url.QueryUnescape(value); err == nil {
			value = decoded
		}
		query = append(query, workbench.QueryParam{Name: name, Value: value})
	}
	return query
}

func hasURLGlob(parsed *url.URL) bool {
	return containsGlob(parsed.Host) || containsGlob(parsed.Path) || containsGlob(parsed.RawQuery)
}

func containsGlob(text string) bool {
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '{':
			end := strings.IndexByte(text[i+1:], '}')
			if end < 0 {
				continue
			}
			inner := text[i+1 : i+1+end]
			if strings.Contains(inner, ",") {
				return true
			}
			i += end + 1
		case '[':
			end := strings.IndexByte(text[i+1:], ']')
			if end < 0 {
				continue
			}
			inner := text[i+1 : i+1+end]
			if strings.Contains(inner, ",") || strings.Contains(inner, "-") {
				return true
			}
			i += end + 1
		}
	}
	return false
}
