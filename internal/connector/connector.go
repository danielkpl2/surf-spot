// Package connector defines the protocol-neutral interface the provisioning
// engine uses to manage accounts in a target application.
package connector

import (
	"context"
	"errors"
)

var (
	ErrNotFound = errors.New("target account not found")
	ErrConflict = errors.New("target account already exists")
)

// Account is a user account as seen by the target application.
type Account struct {
	TargetID     string   `json:"targetId"`
	ExternalID   string   `json:"externalId"`
	UserName     string   `json:"userName"`
	GivenName    string   `json:"givenName"`
	FamilyName   string   `json:"familyName"`
	Email        string   `json:"email"`
	Title        string   `json:"title"`
	Active       bool     `json:"active"`
	Entitlements []string `json:"entitlements"`
}

// Changes lists attributes to replace; nil fields are left unchanged.
type Changes struct {
	UserName     *string   `json:"userName,omitempty"`
	GivenName    *string   `json:"givenName,omitempty"`
	FamilyName   *string   `json:"familyName,omitempty"`
	Email        *string   `json:"email,omitempty"`
	Title        *string   `json:"title,omitempty"`
	Active       *bool     `json:"active,omitempty"`
	Entitlements *[]string `json:"entitlements,omitempty"`
}

func (c Changes) Empty() bool {
	return c == Changes{}
}

type Connector interface {
	CreateUser(ctx context.Context, a Account) (Account, error)
	GetUser(ctx context.Context, targetID string) (Account, error)
	// FindUserByExternalID returns ErrNotFound if no account matches.
	FindUserByExternalID(ctx context.Context, externalID string) (Account, error)
	UpdateUser(ctx context.Context, targetID string, c Changes) (Account, error)
}
