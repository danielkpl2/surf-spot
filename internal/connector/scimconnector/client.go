// Package scimconnector implements connector.Connector over SCIM 2.0 HTTP.
package scimconnector

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/danielkpl2/surf-spot/internal/connector"
	"github.com/danielkpl2/surf-spot/internal/obs"
	"github.com/danielkpl2/surf-spot/internal/scim"
)

// DefaultTimeout bounds every outbound SCIM request.
const DefaultTimeout = 10 * time.Second

type Client struct {
	baseURL string
	token   string
	http    *http.Client
	metrics *obs.Registry
}

// MetricSCIMDuration records outbound SCIM latency by method and status.
const MetricSCIMDuration = "surfspot_scim_request_duration_seconds"

func RegisterMetrics(reg *obs.Registry) {
	reg.Histogram(MetricSCIMDuration, "Outbound SCIM request latency by HTTP method and status (\"error\" if no response).", obs.DefaultBuckets, "method", "status")
}

// WithMetrics records request latency in reg.
func (c *Client) WithMetrics(reg *obs.Registry) *Client {
	c.metrics = reg
	return c
}

// New returns a connector for the SCIM service at baseURL (e.g.
// http://localhost:8081/scim/v2). If hc is nil a client with DefaultTimeout
// is used.
func New(baseURL, token string, hc *http.Client) *Client {
	if hc == nil {
		hc = &http.Client{Timeout: DefaultTimeout}
	}
	return &Client{baseURL: strings.TrimSuffix(baseURL, "/"), token: token, http: hc}
}

var _ connector.Connector = (*Client)(nil)

func (c *Client) CreateUser(ctx context.Context, a connector.Account) (connector.Account, error) {
	active := a.Active
	u := scim.User{
		Schemas:      []string{scim.SchemaUser},
		ExternalID:   a.ExternalID,
		UserName:     a.UserName,
		Name:         &scim.Name{GivenName: a.GivenName, FamilyName: a.FamilyName},
		Emails:       scim.WorkEmail(a.Email),
		Title:        a.Title,
		Active:       &active,
		Entitlements: scim.MultiValues(a.Entitlements),
	}
	var out scim.User
	if err := c.do(ctx, http.MethodPost, "/Users", u, &out); err != nil {
		return connector.Account{}, err
	}
	return fromSCIM(out), nil
}

func (c *Client) GetUser(ctx context.Context, targetID string) (connector.Account, error) {
	var out scim.User
	if err := c.do(ctx, http.MethodGet, "/Users/"+url.PathEscape(targetID), nil, &out); err != nil {
		return connector.Account{}, err
	}
	return fromSCIM(out), nil
}

func (c *Client) FindUserByExternalID(ctx context.Context, externalID string) (connector.Account, error) {
	var out scim.ListResponse
	q := url.Values{"filter": {scim.EqFilter("externalId", externalID)}}
	if err := c.do(ctx, http.MethodGet, "/Users?"+q.Encode(), nil, &out); err != nil {
		return connector.Account{}, err
	}
	switch len(out.Resources) {
	case 0:
		return connector.Account{}, connector.ErrNotFound
	case 1:
		return fromSCIM(out.Resources[0]), nil
	default:
		return connector.Account{}, fmt.Errorf("scim: %d accounts share externalId %q", len(out.Resources), externalID)
	}
}

func (c *Client) UpdateUser(ctx context.Context, targetID string, ch connector.Changes) (connector.Account, error) {
	var ops []scim.PatchOperation
	if ch.UserName != nil {
		ops = append(ops, scim.Replace("userName", *ch.UserName))
	}
	if ch.GivenName != nil {
		ops = append(ops, scim.Replace("name.givenName", *ch.GivenName))
	}
	if ch.FamilyName != nil {
		ops = append(ops, scim.Replace("name.familyName", *ch.FamilyName))
	}
	if ch.Email != nil {
		ops = append(ops, scim.Replace("emails", scim.WorkEmail(*ch.Email)))
	}
	if ch.Title != nil {
		ops = append(ops, scim.Replace("title", *ch.Title))
	}
	if ch.Active != nil {
		ops = append(ops, scim.Replace("active", *ch.Active))
	}
	if ch.Entitlements != nil {
		ops = append(ops, scim.Replace("entitlements", scim.MultiValues(*ch.Entitlements)))
	}
	if len(ops) == 0 {
		return c.GetUser(ctx, targetID)
	}
	var out scim.User
	req := scim.PatchRequest{Schemas: []string{scim.SchemaPatchOp}, Operations: ops}
	if err := c.do(ctx, http.MethodPatch, "/Users/"+url.PathEscape(targetID), req, &out); err != nil {
		return connector.Account{}, err
	}
	return fromSCIM(out), nil
}

func fromSCIM(u scim.User) connector.Account {
	a := connector.Account{
		TargetID: u.ID, ExternalID: u.ExternalID, UserName: u.UserName, Email: u.PrimaryEmail(),
		Title: u.Title, Active: u.Active == nil || *u.Active, Entitlements: scim.Values(u.Entitlements),
	}
	if u.Name != nil {
		a.GivenName, a.FamilyName = u.Name.GivenName, u.Name.FamilyName
	}
	return a
}

// do sends a SCIM request and decodes a 2xx response into out. 404 and 409
// map to connector.ErrNotFound and connector.ErrConflict; other failures are
// returned with the SCIM error detail.
func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if id := obs.RequestID(ctx); id != "" {
		req.Header.Set(obs.RequestIDHeader, id)
	}
	req.Header.Set("Accept", scim.ContentType)
	if body != nil {
		req.Header.Set("Content-Type", scim.ContentType)
	}
	start := time.Now()
	resp, err := c.http.Do(req)
	if err != nil {
		c.metrics.Since(MetricSCIMDuration, start, method, "error")
		return fmt.Errorf("scim %s %s: %w", method, stripQuery(path), err)
	}
	c.metrics.Since(MetricSCIMDuration, start, method, strconv.Itoa(resp.StatusCode))
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("scim %s %s: reading response: %w", method, stripQuery(path), err)
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if out == nil || len(data) == 0 {
			return nil
		}
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("scim %s %s: decoding response: %w", method, stripQuery(path), err)
		}
		return nil
	}
	var se scim.Error
	if json.Unmarshal(data, &se) != nil || se.Detail == "" {
		se.Detail = strings.TrimSpace(string(data))
	}
	cause := fmt.Errorf("scim %s %s: HTTP %d: %s", method, stripQuery(path), resp.StatusCode, se.Detail)
	switch resp.StatusCode {
	case http.StatusNotFound:
		return errors.Join(connector.ErrNotFound, cause)
	case http.StatusConflict:
		return errors.Join(connector.ErrConflict, cause)
	}
	return cause
}

func stripQuery(p string) string {
	p, _, _ = strings.Cut(p, "?")
	return p
}
