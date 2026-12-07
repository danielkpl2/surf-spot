// Package apperr defines error kinds shared by the platform's services, store
// and HTTP layer, so the HTTP layer can map them to status codes without
// depending on storage details.
package apperr

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

var (
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("conflict")
	// ErrUnavailable: a dependency (e.g. the policy decision service) is down.
	ErrUnavailable = errors.New("dependency unavailable")
)

// Validation reports invalid input, keyed by field name.
type Validation map[string]string

func (v Validation) Error() string {
	keys := make([]string, 0, len(v))
	for k := range v {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s: %s", k, v[k]))
	}
	return "invalid input: " + strings.Join(parts, "; ")
}

// Err returns v as an error, or nil if there are no problems.
func (v Validation) Err() error {
	if len(v) == 0 {
		return nil
	}
	return v
}
