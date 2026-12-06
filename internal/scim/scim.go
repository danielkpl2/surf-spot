// Package scim holds the SCIM 2.0 wire types (RFC 7643/7644) for the subset
// SurfSpot supports. It is shared by the platform's SCIM connector and the
// simulated client so both sides speak the same JSON.
package scim

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

const (
	SchemaUser         = "urn:ietf:params:scim:schemas:core:2.0:User"
	SchemaListResponse = "urn:ietf:params:scim:api:messages:2.0:ListResponse"
	SchemaPatchOp      = "urn:ietf:params:scim:api:messages:2.0:PatchOp"
	SchemaError        = "urn:ietf:params:scim:api:messages:2.0:Error"
	ContentType        = "application/scim+json"
)

type Name struct {
	GivenName  string `json:"givenName,omitempty"`
	FamilyName string `json:"familyName,omitempty"`
	Formatted  string `json:"formatted,omitempty"`
}

type MultiValue struct {
	Value   string `json:"value"`
	Type    string `json:"type,omitempty"`
	Primary bool   `json:"primary,omitempty"`
}

type Meta struct {
	ResourceType string `json:"resourceType,omitempty"`
	Created      string `json:"created,omitempty"`
	LastModified string `json:"lastModified,omitempty"`
	Location     string `json:"location,omitempty"`
	Version      string `json:"version,omitempty"`
}

type User struct {
	Schemas      []string     `json:"schemas"`
	ID           string       `json:"id,omitempty"`
	ExternalID   string       `json:"externalId,omitempty"`
	UserName     string       `json:"userName"`
	Name         *Name        `json:"name,omitempty"`
	Emails       []MultiValue `json:"emails,omitempty"`
	Title        string       `json:"title,omitempty"`
	Active       *bool        `json:"active,omitempty"`
	Entitlements []MultiValue `json:"entitlements,omitempty"`
	Meta         *Meta        `json:"meta,omitempty"`
}

// PrimaryEmail returns the primary email, or the first one.
func (u User) PrimaryEmail() string {
	for _, e := range u.Emails {
		if e.Primary {
			return e.Value
		}
	}
	if len(u.Emails) > 0 {
		return u.Emails[0].Value
	}
	return ""
}

func Values(vs []MultiValue) []string {
	out := make([]string, 0, len(vs))
	for _, v := range vs {
		out = append(out, v.Value)
	}
	return out
}

func MultiValues(vs []string) []MultiValue {
	out := make([]MultiValue, 0, len(vs))
	for _, v := range vs {
		out = append(out, MultiValue{Value: v})
	}
	return out
}

func WorkEmail(email string) []MultiValue {
	if email == "" {
		return nil
	}
	return []MultiValue{{Value: email, Type: "work", Primary: true}}
}

type ListResponse struct {
	Schemas      []string `json:"schemas"`
	TotalResults int      `json:"totalResults"`
	StartIndex   int      `json:"startIndex"`
	ItemsPerPage int      `json:"itemsPerPage"`
	Resources    []User   `json:"Resources"`
}

type PatchOperation struct {
	Op    string          `json:"op"`
	Path  string          `json:"path,omitempty"`
	Value json.RawMessage `json:"value,omitempty"`
}

type PatchRequest struct {
	Schemas    []string         `json:"schemas"`
	Operations []PatchOperation `json:"Operations"`
}

// Replace builds a PatchOp "replace" operation for path.
func Replace(path string, value any) PatchOperation {
	b, _ := json.Marshal(value)
	return PatchOperation{Op: "replace", Path: path, Value: b}
}

// Error is the SCIM error response body. Status is a string per RFC 7644 §3.12.
type Error struct {
	Schemas  []string `json:"schemas"`
	Status   string   `json:"status"`
	ScimType string   `json:"scimType,omitempty"`
	Detail   string   `json:"detail,omitempty"`
}

func (e *Error) Error() string {
	if e.ScimType != "" {
		return fmt.Sprintf("scim error %s (%s): %s", e.Status, e.ScimType, e.Detail)
	}
	return fmt.Sprintf("scim error %s: %s", e.Status, e.Detail)
}

// WriteJSON writes v as a SCIM JSON response.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", ContentType)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// WriteError writes a SCIM error response.
func WriteError(w http.ResponseWriter, status int, scimType, detail string) {
	WriteJSON(w, status, Error{Schemas: []string{SchemaError}, Status: strconv.Itoa(status), ScimType: scimType, Detail: detail})
}

// Filter is the single supported filter form: <attribute> eq "<value>".
type Filter struct {
	Attribute string
	Value     string
}

var filterRE = regexp.MustCompile(`(?i)^\s*(externalId|userName)\s+eq\s+"((?:[^"\\]|\\.)*)"\s*$`)

// ParseFilter parses `externalId eq "x"` or `userName eq "x"`.
func ParseFilter(s string) (Filter, error) {
	m := filterRE.FindStringSubmatch(s)
	if m == nil {
		return Filter{}, fmt.Errorf("unsupported filter %q: only externalId eq \"...\" and userName eq \"...\" are supported", s)
	}
	value, err := strconv.Unquote(`"` + m[2] + `"`)
	if err != nil {
		return Filter{}, fmt.Errorf("invalid filter value: %w", err)
	}
	attr := "externalId"
	if strings.EqualFold(m[1], "userName") {
		attr = "userName"
	}
	return Filter{Attribute: attr, Value: value}, nil
}

// EqFilter builds a filter string for attribute eq value.
func EqFilter(attribute, value string) string {
	return attribute + " eq " + strconv.Quote(value)
}
