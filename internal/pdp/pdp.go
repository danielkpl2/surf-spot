// Package pdp is the policy decision point as a separate, stateless HTTP
// service: the caller sends the policy catalog and the (effective) identities,
// the service returns roles, desired access and SoD violations. Because it
// holds no state it scales horizontally behind a load balancer.
package pdp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/danielkpl2/surf-spot/internal/access"
	"github.com/danielkpl2/surf-spot/internal/apperr"
	"github.com/danielkpl2/surf-spot/internal/identity"
	"github.com/danielkpl2/surf-spot/internal/obs"
	"github.com/danielkpl2/surf-spot/internal/provisioning"
)

type DecisionRequest struct {
	Catalog    access.Catalog      `json:"catalog"`
	Identities []identity.Identity `json:"identities"`
}

type DecisionResponse struct {
	Decisions []access.Decision `json:"decisions"`
}

// MaxIdentities bounds one request (larger batches are split by the client).
const MaxIdentities = 5000

// Handler serves POST /v1/decisions and GET /healthz.
func Handler(log *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("POST /v1/decisions", func(w http.ResponseWriter, r *http.Request) {
		var req DecisionRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<20)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body: " + err.Error()})
			return
		}
		if len(req.Identities) > MaxIdentities {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": fmt.Sprintf("at most %d identities per request", MaxIdentities)})
			return
		}
		start := time.Now()
		decisions := access.Decide(req.Catalog, req.Identities)
		log.Debug("decided", "request_id", obs.RequestID(r.Context()), "identities", len(req.Identities), "duration", time.Since(start))
		writeJSON(w, http.StatusOK, DecisionResponse{Decisions: decisions})
	})
	return mux
}

// Client calls a remote policy decision service; it implements
// provisioning.Decider. Any transport or server failure is reported as
// apperr.ErrUnavailable so callers fail clearly (HTTP 503, worker retry)
// rather than provisioning on stale or missing decisions.
type Client struct {
	baseURL string
	http    *http.Client
}

var _ provisioning.Decider = (*Client)(nil)

func NewClient(baseURL string, hc *http.Client) *Client {
	if hc == nil {
		hc = &http.Client{Timeout: 5 * time.Second}
	}
	return &Client{baseURL: strings.TrimSuffix(baseURL, "/"), http: hc}
}

func (c *Client) Decide(ctx context.Context, cat access.Catalog, idents []identity.Identity) ([]access.Decision, error) {
	out := make([]access.Decision, 0, len(idents))
	for start := 0; start < len(idents); start += MaxIdentities {
		end := min(start+MaxIdentities, len(idents))
		part, err := c.decide(ctx, DecisionRequest{Catalog: cat, Identities: idents[start:end]})
		if err != nil {
			return nil, err
		}
		out = append(out, part...)
	}
	return out, nil
}

func (c *Client) decide(ctx context.Context, body DecisionRequest) ([]access.Decision, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/decisions", bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if id := obs.RequestID(ctx); id != "" {
		req.Header.Set(obs.RequestIDHeader, id)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: policy engine: %v", apperr.ErrUnavailable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return nil, fmt.Errorf("%w: policy engine: HTTP %d: %s", apperr.ErrUnavailable, resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	var out DecisionResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("%w: policy engine: bad response: %v", apperr.ErrUnavailable, err)
	}
	return out.Decisions, nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
