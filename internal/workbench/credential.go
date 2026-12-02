package workbench

import (
	"context"
	"errors"
	"fmt"
)

// CredentialLookup resolves a local credential name to its full value.
type CredentialLookup interface {
	Lookup(ctx context.Context, name string) (string, error)
}

var (
	ErrInvalidTarget         = errors.New("request target is invalid")
	ErrInvalidBaseURL        = errors.New("environment base url is invalid")
	ErrEnvironmentRequired   = errors.New("relative request target needs an environment")
	ErrMissingVariable       = errors.New("variable value is missing")
	ErrInvalidTemplate       = errors.New("variable template is invalid")
	ErrInvalidMethod         = errors.New("request method is invalid")
	ErrInvalidHeader         = errors.New("request header is invalid")
	ErrCredentialUnavailable = errors.New("credential is unavailable")
	ErrEnvironmentMissing    = errors.New("load plan environment is missing")
	ErrNoSelection           = errors.New("no load plan or group selected")
	ErrLoadGroupNotFound     = errors.New("load group not found")
	ErrNoPlans               = errors.New("load group has no direct plans")
	ErrSensitiveHeader       = errors.New("sensitive header value must be a credential reference")
	ErrSensitiveURL          = errors.New("url contains a sensitive credential parameter")
)

func ensureNoLiteralSensitiveHeaders(headers []Header) error {
	for _, header := range headers {
		if header.Credential == "" && header.Value != "" && isSensitiveHeaderName(header.Name) {
			return fmt.Errorf("%w: header %q", ErrSensitiveHeader, header.Name)
		}
	}
	return nil
}
