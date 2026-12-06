package simclient

import (
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/danielkpl2/surf-spot/internal/scim"
)

const maxBody = 1 << 20

// Server is the simulated client's HTTP surface.
type Server struct {
	store   *store
	token   string
	baseURL string // public SCIM base URL, used for meta.location
	log     *slog.Logger

	mu         sync.Mutex
	failCount  int
	failStatus int
	failReads  bool
}

// New returns a server backed by db (already migrated with the client
// migrations). token is the required SCIM bearer token; baseURL is the public
// SCIM base, e.g. http://localhost:8081/scim/v2.
func New(db *sql.DB, token, baseURL string, log *slog.Logger) *Server {
	return &Server{store: &store{db: db}, token: token, baseURL: strings.TrimSuffix(baseURL, "/"), log: log}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /scim/v2/Users", s.scimOnly(s.createUser))
	mux.HandleFunc("GET /scim/v2/Users", s.scimOnly(s.listUsers))
	mux.HandleFunc("GET /scim/v2/Users/{id}", s.scimOnly(s.getUser))
	mux.HandleFunc("PATCH /scim/v2/Users/{id}", s.scimOnly(s.patchUser))
	mux.HandleFunc("/scim/v2/", s.scimOnly(func(w http.ResponseWriter, r *http.Request) {
		scim.WriteError(w, http.StatusNotFound, "", "endpoint not supported by this service")
	}))
	mux.HandleFunc("GET /{$}", s.page)
	mux.HandleFunc("POST /admin/fail-next", s.failNext)
	mux.HandleFunc("POST /admin/reset", s.reset)
	return mux
}

// scimOnly enforces the bearer token and applies any injected failure.
func (s *Server) scimOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="simulated-client"`)
			scim.WriteError(w, http.StatusUnauthorized, "", "missing or invalid bearer token")
			return
		}
		if status := s.takeFailure(r.Method); status != 0 {
			s.log.Info("injected failure", "method", r.Method, "path", r.URL.Path, "status", status)
			scim.WriteError(w, status, "", "injected failure (demo): the simulated client is unavailable")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		next(w, r)
	}
}

// takeFailure consumes one injected failure. By default only writes (POST,
// PATCH) fail, so read-only views such as the platform's live access check
// don't use up a failure meant for a provisioning change.
func (s *Server) takeFailure(method string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failCount == 0 || (method == http.MethodGet && !s.failReads) {
		return 0
	}
	s.failCount--
	return s.failStatus
}

func (s *Server) pendingFailures() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.failCount
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	var in scim.User
	if err := decode(r.Body, &in); err != nil {
		scim.WriteError(w, http.StatusBadRequest, "invalidSyntax", err.Error())
		return
	}
	if in.UserName = strings.TrimSpace(in.UserName); in.UserName == "" {
		scim.WriteError(w, http.StatusBadRequest, "invalidValue", "userName is required")
		return
	}
	u := user{
		ExternalID: in.ExternalID, UserName: in.UserName, Email: in.PrimaryEmail(), Title: in.Title,
		Active: in.Active == nil || *in.Active, Entitlements: normaliseValues(scim.Values(in.Entitlements)),
	}
	if in.Name != nil {
		u.GivenName, u.FamilyName = in.Name.GivenName, in.Name.FamilyName
	}
	created, err := s.store.create(r.Context(), u)
	if errors.Is(err, errConflict) {
		scim.WriteError(w, http.StatusConflict, "uniqueness", "a user with this userName or externalId already exists")
		return
	}
	if err != nil {
		s.internalError(w, err)
		return
	}
	s.log.Info("user created", "id", created.ID, "externalId", created.ExternalID)
	w.Header().Set("Location", s.baseURL+"/Users/"+created.ID)
	scim.WriteJSON(w, http.StatusCreated, created.toSCIM(s.baseURL))
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	var f *scim.Filter
	if raw := r.URL.Query().Get("filter"); raw != "" {
		parsed, err := scim.ParseFilter(raw)
		if err != nil {
			scim.WriteError(w, http.StatusBadRequest, "invalidFilter", err.Error())
			return
		}
		f = &parsed
	}
	users, err := s.store.list(r.Context(), f)
	if err != nil {
		s.internalError(w, err)
		return
	}
	resp := scim.ListResponse{Schemas: []string{scim.SchemaListResponse}, TotalResults: len(users), StartIndex: 1, ItemsPerPage: len(users), Resources: []scim.User{}}
	for _, u := range users {
		resp.Resources = append(resp.Resources, u.toSCIM(s.baseURL))
	}
	scim.WriteJSON(w, http.StatusOK, resp)
}

func (s *Server) getUser(w http.ResponseWriter, r *http.Request) {
	u, err := s.store.get(r.Context(), r.PathValue("id"))
	if errors.Is(err, errNotFound) {
		scim.WriteError(w, http.StatusNotFound, "", "user not found")
		return
	}
	if err != nil {
		s.internalError(w, err)
		return
	}
	scim.WriteJSON(w, http.StatusOK, u.toSCIM(s.baseURL))
}

func (s *Server) patchUser(w http.ResponseWriter, r *http.Request) {
	var req scim.PatchRequest
	if err := decode(r.Body, &req); err != nil {
		scim.WriteError(w, http.StatusBadRequest, "invalidSyntax", err.Error())
		return
	}
	if len(req.Operations) == 0 {
		scim.WriteError(w, http.StatusBadRequest, "invalidValue", "Operations is required")
		return
	}
	u, err := s.store.get(r.Context(), r.PathValue("id"))
	if errors.Is(err, errNotFound) {
		scim.WriteError(w, http.StatusNotFound, "", "user not found")
		return
	}
	if err != nil {
		s.internalError(w, err)
		return
	}
	for _, op := range req.Operations {
		if !strings.EqualFold(op.Op, "replace") {
			scim.WriteError(w, http.StatusBadRequest, "invalidValue", "only the replace operation is supported")
			return
		}
		if err := applyReplace(&u, op.Path, op.Value); err != nil {
			scim.WriteError(w, http.StatusBadRequest, err.scimType, err.detail)
			return
		}
	}
	updated, err := s.store.update(r.Context(), u)
	if errors.Is(err, errConflict) {
		scim.WriteError(w, http.StatusConflict, "uniqueness", "userName already in use")
		return
	}
	if err != nil {
		s.internalError(w, err)
		return
	}
	s.log.Info("user patched", "id", updated.ID, "active", updated.Active, "entitlements", updated.Entitlements)
	scim.WriteJSON(w, http.StatusOK, updated.toSCIM(s.baseURL))
}

type patchError struct{ scimType, detail string }

// applyReplace applies one replace operation. An empty path means value is a
// partial User object whose attributes are each replaced.
func applyReplace(u *user, path string, value json.RawMessage) *patchError {
	invalid := func(detail string) *patchError { return &patchError{"invalidValue", detail} }
	str := func(dst *string) *patchError {
		if err := json.Unmarshal(value, dst); err != nil {
			return invalid(path + " must be a string")
		}
		return nil
	}
	switch strings.ToLower(path) {
	case "":
		var attrs map[string]json.RawMessage
		if err := json.Unmarshal(value, &attrs); err != nil {
			return invalid("value must be an object when path is omitted")
		}
		keys := make([]string, 0, len(attrs))
		for k := range attrs {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if k == "schemas" {
				continue
			}
			if err := applyReplace(u, k, attrs[k]); err != nil {
				return err
			}
		}
		return nil
	case "active":
		if err := json.Unmarshal(value, &u.Active); err != nil {
			return invalid("active must be a boolean")
		}
	case "entitlements":
		var vs []scim.MultiValue
		if err := json.Unmarshal(value, &vs); err != nil {
			return invalid("entitlements must be an array of {value}")
		}
		u.Entitlements = normaliseValues(scim.Values(vs))
	case "emails":
		var vs []scim.MultiValue
		if err := json.Unmarshal(value, &vs); err != nil {
			return invalid("emails must be an array of {value}")
		}
		u.Email = scim.User{Emails: vs}.PrimaryEmail()
	case "name":
		var n scim.Name
		if err := json.Unmarshal(value, &n); err != nil {
			return invalid("name must be an object")
		}
		u.GivenName, u.FamilyName = n.GivenName, n.FamilyName
	case "username":
		if err := str(&u.UserName); err != nil {
			return err
		}
		if u.UserName = strings.TrimSpace(u.UserName); u.UserName == "" {
			return invalid("userName must not be empty")
		}
	case "name.givenname":
		return str(&u.GivenName)
	case "name.familyname":
		return str(&u.FamilyName)
	case "title":
		return str(&u.Title)
	default:
		return &patchError{"invalidPath", "unsupported path " + strconv.Quote(path)}
	}
	return nil
}

func normaliseValues(vs []string) []string {
	set := map[string]bool{}
	out := []string{}
	for _, v := range vs {
		if v = strings.TrimSpace(v); v != "" && !set[v] {
			set[v] = true
			out = append(out, v)
		}
	}
	sort.Strings(out)
	return out
}

func (s *Server) failNext(w http.ResponseWriter, r *http.Request) {
	in := struct {
		Count        int  `json:"count"`
		Status       int  `json:"status"`
		IncludeReads bool `json:"includeReads"`
	}{Count: 1, Status: http.StatusServiceUnavailable}
	if r.ContentLength != 0 {
		if err := decode(http.MaxBytesReader(w, r.Body, maxBody), &in); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
	}
	if in.Count < 1 || in.Count > 100 || in.Status < 400 || in.Status > 599 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "count must be 1-100 and status 400-599"})
		return
	}
	s.mu.Lock()
	s.failCount, s.failStatus, s.failReads = in.Count, in.Status, in.IncludeReads
	s.mu.Unlock()
	s.log.Info("failure injection armed", "count", in.Count, "status", in.Status, "includeReads", in.IncludeReads)
	writeJSON(w, http.StatusOK, map[string]any{"pendingFailures": in.Count, "status": in.Status, "includeReads": in.IncludeReads})
}

func (s *Server) reset(w http.ResponseWriter, r *http.Request) {
	if err := s.store.reset(r.Context()); err != nil {
		s.internalError(w, err)
		return
	}
	s.mu.Lock()
	s.failCount = 0
	s.mu.Unlock()
	s.log.Info("client reset")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) internalError(w http.ResponseWriter, err error) {
	s.log.Error("request failed", "err", err)
	scim.WriteError(w, http.StatusInternalServerError, "", "internal error")
}

func decode(body io.Reader, v any) error {
	dec := json.NewDecoder(body)
	if err := dec.Decode(v); err != nil {
		return errors.New("invalid JSON: " + err.Error())
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func itoa(i int) string { return strconv.Itoa(i) }
