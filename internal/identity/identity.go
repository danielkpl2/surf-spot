// Package identity manages the platform's directory of people.
package identity

import (
	"context"
	"errors"
	"net/mail"
	"strings"
	"time"

	"github.com/danielkpl2/surf-spot/internal/apperr"
	"github.com/danielkpl2/surf-spot/internal/audit"
)

type Status string

const (
	StatusActive     Status = "active"
	StatusInactive   Status = "inactive"
	StatusTerminated Status = "terminated"
)

func (s Status) Valid() bool {
	return s == StatusActive || s == StatusInactive || s == StatusTerminated
}

// Kind distinguishes people from non-human identities. Non-human identities
// (service accounts, AI agents) must have a human owner and only receive
// access while that owner is active.
type Kind string

const (
	KindHuman   Kind = "human"
	KindService Kind = "service"
	KindAgent   Kind = "agent"
)

func (k Kind) Valid() bool { return k == KindHuman || k == KindService || k == KindAgent }

// Effective returns id as the policy engine should see it: a non-human
// identity whose owner is missing or not active is treated as inactive.
func Effective(id Identity, owner *Identity) Identity {
	if id.Kind != KindHuman && id.Kind != "" && (owner == nil || owner.EmploymentStatus != StatusActive) {
		id.EmploymentStatus = StatusInactive
	}
	return id
}

type Identity struct {
	ID               string    `json:"id"`
	ExternalID       string    `json:"externalId,omitempty"`
	UserName         string    `json:"userName"`
	GivenName        string    `json:"givenName"`
	FamilyName       string    `json:"familyName"`
	Email            string    `json:"email"`
	Department       string    `json:"department"`
	JobTitle         string    `json:"jobTitle"`
	EmploymentStatus Status    `json:"employmentStatus"`
	Kind             Kind      `json:"kind"`
	OwnerID          string    `json:"ownerId,omitempty"`
	CreatedAt        time.Time `json:"createdAt"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

// Input holds the editable attributes of an identity.
type Input struct {
	ExternalID       string `json:"externalId"`
	UserName         string `json:"userName"`
	GivenName        string `json:"givenName"`
	FamilyName       string `json:"familyName"`
	Email            string `json:"email"`
	Department       string `json:"department"`
	JobTitle         string `json:"jobTitle"`
	EmploymentStatus Status `json:"employmentStatus"`
	Kind             Kind   `json:"kind"`
	OwnerID          string `json:"ownerId"`
}

func (in *Input) normalise() {
	for _, p := range []*string{&in.ExternalID, &in.UserName, &in.GivenName, &in.FamilyName, &in.Email, &in.Department, &in.JobTitle, &in.OwnerID} {
		*p = strings.TrimSpace(*p)
	}
	in.Email = strings.ToLower(in.Email)
	if in.UserName == "" {
		in.UserName = in.Email
	}
	if in.EmploymentStatus == "" {
		in.EmploymentStatus = StatusActive
	}
	if in.Kind == "" {
		in.Kind = KindHuman
	}
}

func (in Input) validate() error {
	v := apperr.Validation{}
	if in.GivenName == "" {
		v["givenName"] = "required"
	}
	if in.FamilyName == "" {
		v["familyName"] = "required"
	}
	if in.Email == "" {
		v["email"] = "required"
	} else if a, err := mail.ParseAddress(in.Email); err != nil || a.Address != in.Email {
		v["email"] = "must be a plain email address"
	}
	if !in.EmploymentStatus.Valid() {
		v["employmentStatus"] = "must be active, inactive or terminated"
	}
	switch {
	case !in.Kind.Valid():
		v["kind"] = "must be human, service or agent"
	case in.Kind == KindHuman && in.OwnerID != "":
		v["ownerId"] = "only non-human identities have an owner"
	case in.Kind != KindHuman && in.OwnerID == "":
		v["ownerId"] = "required for service and agent identities"
	}
	return v.Err()
}

// checkOwner verifies the owner exists, is human, and is not the identity itself.
func (s *Service) checkOwner(ctx context.Context, selfID string, in Input) error {
	if in.OwnerID == "" {
		return nil
	}
	if in.OwnerID == selfID {
		return apperr.Validation{"ownerId": "an identity cannot own itself"}
	}
	owner, err := s.store.GetIdentity(ctx, in.OwnerID)
	if errors.Is(err, apperr.ErrNotFound) {
		return apperr.Validation{"ownerId": "unknown identity"}
	}
	if err != nil {
		return err
	}
	if owner.Kind != KindHuman {
		return apperr.Validation{"ownerId": "owner must be a human identity"}
	}
	return nil
}

func (in Input) apply(i *Identity) {
	i.ExternalID, i.UserName, i.GivenName, i.FamilyName = in.ExternalID, in.UserName, in.GivenName, in.FamilyName
	i.Email, i.Department, i.JobTitle, i.EmploymentStatus = in.Email, in.Department, in.JobTitle, in.EmploymentStatus
	i.Kind, i.OwnerID = in.Kind, in.OwnerID
}

type Store interface {
	CreateIdentity(ctx context.Context, i Identity) (Identity, error)
	UpdateIdentity(ctx context.Context, i Identity) (Identity, error)
	GetIdentity(ctx context.Context, id string) (Identity, error)
	ListIdentities(ctx context.Context) ([]Identity, error)
	audit.Recorder
}

type Service struct {
	store Store
}

func NewService(s Store) *Service { return &Service{store: s} }

func (s *Service) Get(ctx context.Context, id string) (Identity, error) {
	return s.store.GetIdentity(ctx, id)
}

func (s *Service) List(ctx context.Context) ([]Identity, error) {
	return s.store.ListIdentities(ctx)
}

func (s *Service) Create(ctx context.Context, actor string, in Input) (Identity, error) {
	in.normalise()
	if err := in.validate(); err != nil {
		return Identity{}, err
	}
	if err := s.checkOwner(ctx, "", in); err != nil {
		return Identity{}, err
	}
	var i Identity
	in.apply(&i)
	created, err := s.store.CreateIdentity(ctx, i)
	if err != nil {
		return Identity{}, err
	}
	err = s.store.RecordAudit(ctx, audit.Event{
		Actor: actor, Action: "identity.created", EntityType: "identity", EntityID: created.ID,
		Details: audit.Details(created),
	})
	return created, err
}

func (s *Service) Update(ctx context.Context, actor, id string, in Input) (Identity, error) {
	in.normalise()
	if err := in.validate(); err != nil {
		return Identity{}, err
	}
	if err := s.checkOwner(ctx, id, in); err != nil {
		return Identity{}, err
	}
	current, err := s.store.GetIdentity(ctx, id)
	if err != nil {
		return Identity{}, err
	}
	next := current
	in.apply(&next)
	changes := diff(current, next)
	if len(changes) == 0 {
		return current, nil
	}
	updated, err := s.store.UpdateIdentity(ctx, next)
	if err != nil {
		return Identity{}, err
	}
	action := "identity.updated"
	if _, ok := changes["employmentStatus"]; ok {
		action = "identity.status_changed"
	}
	err = s.store.RecordAudit(ctx, audit.Event{
		Actor: actor, Action: action, EntityType: "identity", EntityID: id,
		Details: audit.Details(map[string]any{"changes": changes}),
	})
	return updated, err
}

type change struct {
	From string `json:"from"`
	To   string `json:"to"`
}

func diff(a, b Identity) map[string]change {
	out := map[string]change{}
	add := func(field, x, y string) {
		if x != y {
			out[field] = change{x, y}
		}
	}
	add("externalId", a.ExternalID, b.ExternalID)
	add("userName", a.UserName, b.UserName)
	add("givenName", a.GivenName, b.GivenName)
	add("familyName", a.FamilyName, b.FamilyName)
	add("email", a.Email, b.Email)
	add("department", a.Department, b.Department)
	add("jobTitle", a.JobTitle, b.JobTitle)
	add("employmentStatus", string(a.EmploymentStatus), string(b.EmploymentStatus))
	add("kind", string(a.Kind), string(b.Kind))
	add("ownerId", a.OwnerID, b.OwnerID)
	return out
}
