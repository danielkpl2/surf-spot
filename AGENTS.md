# AGENTS.md

SurfSpot: a small Identity Governance and Administration (IGA) demo (play on SailPoint). Go backend + Angular UI, provisioning accounts into a separate simulated SCIM 2.0 client application.

## Spec and progress

- Design spec: `docs/surfspot-spec.md` is the source of truth for requirements. It is **gitignored** (local only); never commit it.
- Track progress in the spec as you go, so any fresh session can resume with no chat history:
  - the "Implementation progress" table, "Current phase" and "Next step" at the top,
  - checkboxes in §15 (Phase 1/2) and §18 (nice-to-have),
  - the "Decision log" for anything that refines or deviates from the spec,
  - "Known issues / open questions" for anything unfinished or broken.
- Update after each completed item (and before pausing), not in batches. Commit code at the same points so `git log` matches the progress table.
- Resuming: read the progress section, this file, `git log --oneline | head -20`, `git status`, then `make test`.
- Scope: stay within Phases 1–2. Phase 3 (§18) only after the demo runs from a clean reset. Don't expand scope without asking.

## Layout

- `cmd/platform/` — platform API (default `:8080`), serves the embedded Angular build at `/`.
- `cmd/simulated-client/` — separate process (default `:8081`): SCIM API, demo-only `/admin/*`, its own HTML page.
- `internal/`
  - `identity` (people + service), `policy` (roles, evaluator), `access` (applications, role grants, desired-access calculation), `audit`, `apperr` (shared error kinds → HTTP status).
  - `provisioning` — reconciliation against live target state, operation log, retry, desired-vs-actual view.
  - `connector` (protocol-neutral interface) and `connector/scimconnector` (SCIM HTTP client); `scim` holds the SCIM wire types shared with the simulated client.
  - `storage/sqlite` — `Open` + embedded migrations (both processes), platform `Store`, idempotent `Seed` (fixed IDs such as `idn_alice`, `app_company_portal`).
  - `httpapi` — platform JSON API; `simclient` — simulated client; `testenv` — integration-test wiring (temp DBs + simulated client on httptest).
- `migrations/platform`, `migrations/client` — `NNNN_name.sql`, embedded, applied in order.
- `web/` — Angular 22 app (zoneless, standalone components, signals, `httpResource` for reads, `Api` service in `src/app/api/api.ts` for mutations, types in `src/app/api/models.ts` mirroring the Go JSON, lazy routes in `src/app/app.routes.ts`, pages in `src/app/pages/`, one global `src/styles.css`). No NgModules, no component library.
- `docs/` — `architecture.md`, `demo.md` (committed) and the spec (ignored).
- Data: `data/platform.db` and `data/client.db` (gitignored). The two stores must stay separate; the platform only reaches the client over HTTP.

## Commands

```bash
make run          # make ui + make build, then start simulated client (:8081) + platform (:8080); Ctrl-C stops both
make build        # Go binaries into bin/
make ui           # npm ci + ng build into web/dist/browser (embedded by web/embed.go), restores .gitkeep
make test         # test-go (gofmt check, go vet, go test -race ./...) + test-web (tsc typecheck, vitest)
make reset-demo   # delete both SQLite files (stop processes first)
go test ./internal/policy/...   # single package
cd web && npm start             # UI dev server on :4200, proxies /api to :8080 (run the Go binaries separately)
cd web && npx prettier --write "src/**/*.{ts,css,html}"
```

- Kubernetes: `make kind-up` (cluster `surfspot`, manifests in `deploy/k8s`, kind config `deploy/kind/cluster.yaml`), `make kind-down`. `kubectl --context kind-surfspot -n surfspot get pods`. Compose and kind both publish :8080/:8081 — run one at a time.
- Containers: `colima start` (Colima VM, 4 CPU/4 GB/20 GB), then `make docker-up` / `docker-down` / `docker-reset`. Classic builder (no buildx installed). `colima stop` when finished.
- Without `make ui`, `go build` still works and the platform serves a "UI not built" page at `/`. Running `npm run build` directly deletes `web/dist/browser/.gitkeep`; restore it (`touch`) or use `make ui`.
- Demo walkthrough: `docs/demo.md`. Failure injection: `curl -XPOST localhost:8081/admin/fail-next` (writes only; `{"includeReads":true}` for reads too).
- UI verification: drive the running app in a browser (or `curl` the API); the identity detail page is the main demo screen.

(Keep this list in sync with the `Makefile`.)

## Conventions

- Go 1.27, standard library first: `net/http` `ServeMux` patterns, `log/slog`, `database/sql`, `embed`. SQLite via `modernc.org/sqlite` (pure Go). Ask before adding other dependencies.
- `context.Context` on all I/O; HTTP client timeouts; parameterised SQL; no global mutable state; graceful shutdown.
- Business logic (`policy`, `access`, `provisioning`) must not import SCIM types or SQL; connectors and storage sit behind interfaces.
- Never log tokens/secrets. `SCIM_TOKEN` comes from the environment; `.env.example` holds the demo default.
- Tests: `testing` + `httptest`; integration tests run the simulated client handler in-process with temp SQLite files.
- Run `gofmt` and `make test` after each item.

## Toolchain (this machine)

- macOS, Go 1.27.4 (Homebrew), Node 26, Angular CLI 22.3.0 via `npx @angular/cli@22.3.0` (not installed globally).

## Dependencies

- Pin exact versions. Prefer releases published at least 7 days ago (`npm view <pkg> time`, `go list -m -versions` + proxy.golang.org `@v/<ver>.info`).

## Git

- Repo `https://github.com/danielkpl2/surf-spot` (private, remote `origin`), module `github.com/danielkpl2/surf-spot`, branch `main`. Don't push unless asked.
- Commit messages: short, descriptive. NEVER add `Co-Authored-By:` trailers, "Generated with ..." lines, or any tool/AI attribution.
- Never commit `.env` files, SQLite databases, or `docs/surfspot-spec.md`.
