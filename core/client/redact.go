package client

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

var (
	jwtPattern       = regexp.MustCompile(`eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+`)
	chemTokenPattern = regexp.MustCompile(`chemtoken_[A-Za-z0-9_-]+`)
)

// RedactSecrets masks explicit secrets (including URL-escaped forms) as well as
// any embedded JWT or chemtoken_ strings so credentials never leak into logs.
func RedactSecrets(s string, secrets ...string) string {
	for _, secret := range secrets {
		if secret == "" {
			continue
		}
		forms := []string{secret}
		if escaped := url.PathEscape(secret); escaped != secret {
			forms = append(forms, escaped)
		}
		if qEscaped := url.QueryEscape(secret); qEscaped != secret {
			forms = append(forms, qEscaped)
		}
		for _, f := range forms {
			s = strings.ReplaceAll(s, f, "***")
		}
	}
	s = jwtPattern.ReplaceAllString(s, "***")
	s = chemTokenPattern.ReplaceAllString(s, "chemtoken_***")
	return s
}

// RedactError returns an error with any embedded secret or JWT masked.
func RedactError(err error, secrets ...string) error {
	if err == nil {
		return nil
	}
	return errors.New(RedactSecrets(err.Error(), secrets...))
}
