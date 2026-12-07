# SurfSpot

A small Identity Governance and Administration (IGA) demo: a Go platform that keeps a
directory of people, turns attribute-based policies into desired access, and provisions,
updates and deactivates accounts in a **separate** application over **SCIM 2.0**. An Angular
dashboard shows what a person *should* have next to what the target application *actually* has.

This is an interview/demo project, not a production identity platform.

```text
Angular UI ──HTTP/JSON──▶ platform (Go, :8080) ──SCIM 2.0 + Bearer──▶ simulated client (Go, :8081)
                          platform.db (SQLite)                         client.db (SQLite) + own page
```

## Quick start

Requirements: Go 1.27+, Node 22.22+/24.15+/26+ (for the UI build), `make`.

```bash
make run          # builds the UI and both binaries, starts the simulated client and the platform
```

- Platform dashboard: <http://localhost:8080>
- Simulated client ("Company Portal") — its own view of its own accounts: <http://localhost:8081>

Ctrl-C stops both. On first start the platform seeds the demo data (Company Portal, roles
`engineering`/`finance`, two policies, Alice Smith in Engineering). Seeding is idempotent.

```bash
make reset-demo   # with both processes stopped: delete both databases; next start re-seeds
make test         # gofmt check, go vet, go test -race ./..., UI typecheck + unit tests
```

Containers (Docker or Colima): `make docker-up` builds two ~32 MB distroless, non-root images
(multi-stage `Dockerfile`, targets `platform` and `simulated-client`) and starts them with
`compose.yaml` (named volumes for the two SQLite files, healthchecks, the platform waits for the
client to be healthy). `make docker-down` stops them; `make docker-reset` also deletes the data.
`AUTO_PROVISION=true make docker-up` enables the worker. Inside Compose the platform calls the
client at `http://simulated-client:8081/scim/v2`; `CLIENT_CONSOLE_URL` keeps dashboard links
pointing at `http://localhost:8081/`.

Kubernetes (kind): `make kind-up` creates a kind cluster, loads the images and applies
`deploy/k8s` (kustomize): namespace, Deployments with `Recreate` strategy and one replica each
(SQLite on a PVC), NodePort Services published on localhost:8080/8081, a generated Secret for the
SCIM token, readiness/liveness probes, resource requests/limits, non-root + read-only root
filesystem + dropped capabilities. The platform reaches the client via cluster DNS and runs the
outbox worker (`AUTO_PROVISION=true`); the stateless `policy-engine` runs with 2 replicas behind a
ClusterIP Service. `make kind-down` deletes the cluster.

UI development: `make build`, start `./bin/simulated-client` and `./bin/platform`, then in
another terminal `cd web && npm start` (Angular dev server on :4200, proxies `/api` to :8080).

Configuration (environment variables, defaults in `.env.example`; `make` loads `.env` if
present): `SCIM_TOKEN`, `PLATFORM_ADDR`, `PLATFORM_DB`, `CLIENT_ADDR`, `CLIENT_DB`,
`CLIENT_BASE_URL`, `AUTO_PROVISION` (run the outbox worker), `PLATFORM_DEBUG_ADDR` (pprof listener). The SCIM token is a demo-only value shared by both processes.

## Demo script

Full version with talking points and a curl-only variant: [docs/demo.md](docs/demo.md).

1. `make reset-demo && make run`; open <http://localhost:8080> and <http://localhost:8081> side by side.
2. **Joiner** — Identities → Alice Smith. Evaluated role `engineering`; desired access
   *active, developer*; the client has *no account*. Click **Provision** → `create · succeeded`.
   The client page shows Alice, active, `developer`, with a SCIM `id` and `externalId = idn_alice`.
3. **Idempotency** — Provision again → `noop`. No duplicate account.
4. **Mover** — Edit → department `Finance` → Save → Provision → `update`. Same SCIM `id`, now
   `finance` instead of `developer`.
5. **Failure** — on the client page click **Fail next write**. In SurfSpot click **Terminate**,
   then **Provision** → `deactivate · failed` with the client's 503 error; the account is still
   active in the client and the access table says *needs deactivate*.
6. **Retry** — click **Retry** → `deactivate · succeeded` (attempt 2; the failed one is marked
   `superseded`). The client shows the account *disabled* (entitlements are kept).
7. **Audit** — Operations and Audit pages show every change, who made it, and the outcome.
8. **What-if** — Roles & policies → **Disable…** on a policy previews who loses what; **New
   policy** previews the impact before creating it. Overview → batch evaluation and **Provision all**.
9. **Separation of duties** — New policy "Engineering → finance" → the preview warns Alice would
   hold `developer` + `finance`; Apply, Provision → `blocked`, Company Portal unchanged.
10. **Agents** — Alice owns "Alice's Coding Agent" (`read-only`). Terminate Alice → Provision →
   both accounts deactivated; the agent page says access is suspended while its owner is inactive.

## How it works

- **Policy evaluation** (`internal/policy`): a policy matches when it is enabled, the identity
  is `active`, and every populated condition (department, employment status) equals the
  identity's attribute (case-insensitive). Matching policies grant roles.
- **Batch evaluation and simulation** (`internal/evaluation`, pure functions): evaluate every
  identity at once against the provisioning records, or compare desired access under the current
  policies with a proposed change ("disabling this policy removes `developer` from 1 person").
  The UI previews the impact of every policy change before saving it.
- **Separation of duties** (`internal/access/sod.go`): rules name two entitlements no one may
  hold together in an application (seeded: `developer` + `finance` in Company Portal). If desired
  access would break a rule, provisioning for that application is **blocked** (operation status
  `blocked`, audited, target untouched); violations show in the access view, batch evaluation and
  policy impact previews.
- **Non-human identities**: identities have a `kind` (`human`, `service`, `agent`); service
  accounts and AI agents must have a human owner and are evaluated as inactive unless the owner is
  active. Policies can match on kind (seeded: "AI agents get read-only access"; the department
  policies apply to humans only). Provisioning a person also reconciles the identities they own,
  so terminating Alice deactivates her coding agent in the same run.
- **Desired access** (`internal/access`): roles map to entitlements per application;
  entitlements from several roles on one application are merged into a sorted set. Applications
  with no matching role should have no active account.
- **Provisioning** (`internal/provisioning`) is reconciliation against the *live* target state:
  find the account (stored SCIM id, else `externalId eq "<platform id>"`), diff against desired,
  then `create`, `update` (PATCH only differing attributes), `deactivate` (`active: false`), or
  `noop`. Each operation is persisted as pending before the target is called and then marked
  `succeeded`/`failed`. Re-running is safe; drift in the target is corrected.
- **Event-driven provisioning** (opt-in, `AUTO_PROVISION=true`): identity, policy, role and SoD
  changes write an `outbox_events` row in the same database transaction as the change. A
  background worker (`internal/provisioning/worker.go`) polls due events, coalesces duplicates for
  the same identity, reconciles, and on failure retries with exponential backoff (2 s doubling to
  60 s); after 6 attempts the event is dead-lettered. The Operations page shows the outbox.
  Synchronous **Provision** still works; both paths share one reconciliation function.
- **Observability** (`internal/obs`, no dependencies): every request gets an `X-Request-ID`
  (an inbound one is kept), returned in the response, logged, and forwarded on outbound SCIM calls,
  so one ID traces a provisioning run across both services (worker runs use `evt-<seq>-<attempt>`).
  `GET /metrics` (Prometheus text format) on both services: HTTP requests/latency by route
  pattern, SCIM latency by method/status, provisioning outcomes, outbox depth.
- **Policy decision service** (`cmd/policy-engine`, `internal/pdp`): the policy engine can run
  as a separate, stateless microservice. With `POLICY_ENGINE_URL` set, the platform sends the
  policy catalog plus the (owner-adjusted) identities to `POST /v1/decisions` and gets back roles,
  desired access and SoD violations; batch provisioning sends everyone in one request (split at
  5000). If the engine is down, provisioning fails with `503` (and the worker retries) rather than
  acting on missing decisions. Compose and Kubernetes run it by default (2 replicas in kind).
- **Retry** marks the failed operation `superseded` and reconciles again with the *current*
  identity and policies — it never replays a stale request.
- **Connector** (`internal/connector`): a protocol-neutral interface; the SCIM implementation
  (`internal/connector/scimconnector`) is the only code that knows SCIM JSON.
- **Simulated client** (`internal/simclient`): separate process and database, SCIM Users API,
  bearer auth, SCIM error responses, demo-only `/admin/fail-next` and `/admin/reset`, and its
  own HTML page.

More detail, including design decisions and a path to production:
[docs/architecture.md](docs/architecture.md).

## Supported SCIM subset

| Endpoint | Notes |
|---|---|
| `POST /scim/v2/Users` | `201`; `409 uniqueness` on duplicate `userName`/`externalId` |
| `GET /scim/v2/Users?filter=…` | `ListResponse`; only `externalId eq "…"` and `userName eq "…"`; other filters `400 invalidFilter` |
| `GET /scim/v2/Users/{id}` | `404` if unknown |
| `PATCH /scim/v2/Users/{id}` | `PatchOp` `replace` only, on `active`, `entitlements`, `userName`, `name(.givenName/.familyName)`, `emails`, `title`, or path-less |

Attributes used: `schemas`, `id`, `externalId`, `userName`, `name`, `emails`, `title`,
`active`, `entitlements` (RFC 7643 §4.1.2), `meta`. Errors use the SCIM error schema.
Not supported: `DELETE`, `/Groups`, `/Bulk`, discovery endpoints (`/Schemas`,
`/ServiceProviderConfig`, `/ResourceTypes`), sorting, pagination, ETags/`If-Match`, `add`/`remove`
patch operations, the enterprise extension. This is SCIM-shaped, not certified compliant.

## Platform API

| Method & path | Purpose |
|---|---|
| `GET /api/health`, `GET /api/overview` | health; dashboard counts |
| `GET/POST /api/identities`, `GET/PUT /api/identities/{id}` | identities (PUT replaces editable attributes) |
| `POST /api/identities/{id}/provision` | reconcile all relevant applications; returns operations |
| `GET /api/identities/{id}/access` | roles, desired vs live actual state per application |
| `GET/POST /api/roles` | roles with grants `[{applicationId, entitlement}]` |
| `GET/POST /api/policies`, `PUT /api/policies/{id}` | policies |
| `POST /api/policies/simulate` | what-if: who would gain/lose which entitlements if this policy were created (no `id`) or replaced (`id`); saves nothing |
| `GET/POST /api/sod-rules` | separation-of-duties rules `{name, applicationId, entitlementA, entitlementB, description}` |
| `GET /api/evaluation` | batch: evaluate every identity, compare desired access with provisioning records |
| `POST /api/provision` | reconcile every identity (policy catalog loaded once) |
| `GET/POST /api/applications`, `GET /api/applications/{id}/status` | applications; live connection check |
| `GET /api/accounts?identityId=` | platform's records of provisioned accounts |
| `GET /api/operations?identityId=&status=&limit=` | operation log (newest first) |
| `POST /api/operations/{id}/retry` | retry a failed operation (`409` if not failed) |
| `GET /api/audit?entityType=&entityId=&limit=` | audit log (newest first) |
| `GET /metrics` | Prometheus metrics (also on the simulated client) |
| `GET /api/outbox?status=&limit=` | outbox events, counts per status, whether the worker is on |

Errors are `{"error": "...", "fields": {...}}` with `400`/`404`/`409`/`500`. The audit actor
comes from the `X-Actor` header (default `demo-user`).

```bash
curl -s -XPOST localhost:8080/api/identities/idn_alice/provision
curl -s localhost:8080/api/identities/idn_alice/access
curl -s -H 'Authorization: Bearer surfspot-demo-token' localhost:8081/scim/v2/Users
```

## Project layout

```text
cmd/platform, cmd/simulated-client   entry points (graceful shutdown, env config)
cmd/policy-engine, internal/pdp      stateless policy decision service + client
cmd/healthcheck                      container healthcheck binary (distroless has no curl)
deploy/k8s, deploy/kind              Kubernetes manifests (kustomize), kind cluster config
internal/identity                    identities: validation, service, audit events
internal/policy, internal/access     roles, policy evaluator, applications, desired access
internal/provisioning                reconciliation, operation log, retry, access view
internal/connector[/scimconnector]   connector interface + SCIM HTTP implementation
internal/scim                        SCIM wire types shared by connector and simulated client
internal/simclient                   simulated target application
internal/storage/sqlite              SQLite open/migrate, platform store, seed
internal/httpapi                     platform JSON API + SPA serving
internal/testenv                     integration-test wiring
migrations/{platform,client}         versioned SQL, embedded
web/                                 Angular 22 dashboard (build embedded by web/embed.go)
```

Technology: Go standard library (`net/http` routing, `log/slog`, `database/sql`, `embed`),
`modernc.org/sqlite` (pure Go, so no cgo and the race detector works), Angular 22 with standalone
components, signals and `httpResource`.

## Limitations

Deliberate simplifications for the 1–2 day timebox:

- **No authentication or authorisation** on the platform API or the client's `/admin/*`
  endpoints; actor names are self-declared. Local demo only.
- **SCIM subset only** (above); one account per identity per application; no groups.
- **Provisioning is serialised by an in-process mutex** (HTTP requests and the worker); the
  worker is a single in-process poller over SQLite, not a distributed queue. Without
  `AUTO_PROVISION=true` there is no automatic retry (manual retry only).
- **Audit log is application-level and append-only by convention**, not tamper-evident, and audit
  writes are not in the same database transaction as the change they describe.
- **Reconciliation scope**: only applications where the identity has desired access or an
  existing platform record are checked; accounts created directly in the target for identities
  the platform never linked are not discovered (no full account aggregation).
- **Deactivation keeps entitlements** in the target (documented choice); no deletion.
- **No pagination** on list endpoints (operations/audit return the newest 200 by default,
  `limit` up to 500).
- **Limited CRUD**: no deleting identities, roles, policies or applications; roles and
  applications cannot be edited after creation; the UI edits identities and toggles policies,
  other changes are API-only.
- **Single process, SQLite**: no multi-tenancy, HA or horizontal scaling (see
  [docs/architecture.md](docs/architecture.md) for how this would change).
