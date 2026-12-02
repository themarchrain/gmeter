package workbench

import (
	"net/url"
	"sort"
	"strings"
)

// Redactor removes known sensitive values before persistence and export.
type Redactor struct {
	secrets []string
}

// NewRedactor collects known secrets from load results.
func NewRedactor(results ...LoadResult) *Redactor {
	found := make(map[string]bool)
	add := func(value string) {
		value = strings.TrimSpace(value)
		if len(value) >= 3 {
			found[value] = true
		}
	}
	addURLSecrets := func(raw string) {
		parsed, err := url.Parse(strings.TrimSpace(raw))
		if err != nil {
			return
		}
		if parsed.User != nil {
			add(parsed.User.Username())
			if password, ok := parsed.User.Password(); ok {
				add(password)
			}
		}
		for key, values := range parsed.Query() {
			if !isSensitiveQueryKey(key) {
				continue
			}
			for _, value := range values {
				add(value)
			}
		}
	}

	for _, result := range results {
		for _, plan := range result.Snapshot.Plans {
			addURLSecrets(plan.URL)
			for _, header := range plan.Headers {
				if header.Protected || isSensitiveHeaderName(header.Name) {
					add(header.Value)
				}
			}
			for _, user := range plan.Users {
				for _, header := range user.Headers {
					if header.Protected || isSensitiveHeaderName(header.Name) {
						add(header.Value)
					}
				}
			}
		}
		for _, detail := range result.Details {
			addURLSecrets(detail.URL)
			addURLSecrets(detail.FinalURL)
			for _, header := range detail.RequestHeaders {
				if header.Protected || isSensitiveHeaderName(header.Name) {
					add(header.Value)
				}
			}
			for _, header := range detail.ResponseHeaders {
				if isSensitiveHeaderName(header.Name) {
					add(header.Value)
				}
			}
		}
	}

	secrets := make([]string, 0, len(found))
	for secret := range found {
		secrets = append(secrets, secret)
	}
	sort.Slice(secrets, func(i, j int) bool {
		if len(secrets[i]) == len(secrets[j]) {
			return secrets[i] < secrets[j]
		}
		return len(secrets[i]) > len(secrets[j])
	})
	return &Redactor{secrets: secrets}
}

// Text redacts known secrets from a string.
func (r *Redactor) Text(value string) string {
	value = redactURLValues(value)
	for _, secret := range r.secrets {
		value = strings.ReplaceAll(value, secret, "[REDACTED]")
	}
	return value
}

// Bytes redacts known secrets from bytes.
func (r *Redactor) Bytes(value []byte) []byte {
	return []byte(r.Text(string(value)))
}

// Headers redacts sensitive header values.
func (r *Redactor) Headers(headers []Header) []Header {
	redacted := make([]Header, len(headers))
	for i, header := range headers {
		redacted[i] = header
		if header.Protected || isSensitiveHeaderName(header.Name) {
			if redacted[i].Value != "" {
				redacted[i].Value = "[REDACTED]"
			}
		}
		redacted[i].Protected = false
		redacted[i].Credential = ""
	}
	return redacted
}

// URL redacts user information and sensitive query values.
func (r *Redactor) URL(raw string) string {
	value := redactURLValues(raw)
	for _, secret := range r.secrets {
		value = strings.ReplaceAll(value, secret, "[REDACTED]")
	}
	return value
}

func redactURLValues(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return raw
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return raw
	}
	if strings.ToLower(parsed.Scheme) != "http" && strings.ToLower(parsed.Scheme) != "https" {
		return raw
	}
	if parsed.Host == "" {
		return raw
	}
	changed := false
	if parsed.User != nil {
		parsed.User = url.User("[REDACTED]")
		changed = true
	}
	query := parsed.Query()
	for key := range query {
		if isSensitiveQueryKey(key) {
			query.Set(key, "[REDACTED]")
			changed = true
		}
	}
	if !changed {
		return raw
	}
	parsed.RawQuery = query.Encode()
	return parsed.String()
}

func isSensitiveQueryKey(key string) bool {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "token", "access_token", "access-token", "api_key", "apikey", "api-key",
		"password", "passwd", "secret", "signature", "sig", "auth", "authorization", "key":
		return true
	}
	return false
}
