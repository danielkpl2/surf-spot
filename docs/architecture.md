# Architecture

## Components

```text
                    ┌──────────────────────────────┐
                    │ Angular UI (embedded in the  │
                    │ platform binary, served at /)│
                    └──────────────┬───────────────┘
                                   │ HTTP/JSON /api
┌──────────────────────────────────▼───────────────────────────────────┐
│ platform (cmd/platform)                                              │
│                                                                      │
│  httpapi ──▶ identity.Service ─────────────┐                         │
│     │                                      ▼                         │
│     └─────▶ provisioning.Service ──▶ storage/sqlite.Store ──▶ platform.db
│                 │   uses access.Calculate (policy.Evaluate)          │
│                 ▼                                                    │
│            connector.Connector ◀── scimconnector.Client             │
└─────────────────────────────────────────┬────────────────────────────┘
                                          │ SCIM 2.0 over HTTP, Bearer token, 10 s timeout
┌─────────────────────────────────────────▼────────────────────────────┐
│ simulated client (cmd/simulated-client) — "Company Portal"           │
│  SCIM Users API · /admin/fail-next · /admin/reset · HTML page · client.db
└──────────────────────────────────────────────────────────────────────┘
```

`internal/evaluation` runs the same pure policy/access functions over all identities for batch
evaluation (desired vs records) and what-if simulation (desired under current vs proposed
policies). It does no I/O, so it is the natural first piece to extract as a stateless service.

Dependencies point inwards: `policy` and `access` are pure functions over plain structs;
`provisioning` depends on a `Store` interface and the `connector.Connector` interface; only
`storage/sqlite` knows SQL and only `scimconnector`/`simclient` know SCIM JSON (via the shared
`internal/scim` wire types). The two processes share no state; the platform reaches the client
only over HTTP.

## Data model (platform)

`identities` · `applications` · `roles` · `role_entitlements (role, application, entitlement)` ·
`policies (department?, employment_status?, role)` · `provisioned_accounts (identity,
application) unique` · `provisioning_operations` · `audit_events`. Schema in
`migrations/platform/0001_init.sql`; migrations are versioned, embedded and applied at startup.

`provisioned_accounts` is a cache of the last observed target state, used to find the target
account quickly and to know which applications to check. It is never trusted over the target.

## Provisioning algorithm

For each enabled application where the identity has desired access or an existing record:

1. Persist an operation `reconcile/pending`.
2. Locate the target account: `GET /Users/{stored id}` (accepted only if its `externalId` matches);
   otherwise `GET /Users?filter=externalId eq "<identity id>"`.
3. Decide:

   | target account | desired | action |
   |---|---|---|
   | none | none | `noop` |
   | none | active | `create` (`POST`) |
   | exists, active | none | `deactivate` (`PATCH active=false`) |
   | exists, inactive | none | `noop` |
   | exists | active | `update` (`PATCH` only differing attributes, incl. reactivation) or `noop` |

4. Apply. A `409` on create means someone created it concurrently: look it up and diff again.
5. Mark the operation `succeeded` or `failed` (with the error), upsert the account record, mark
   earlier failures for the pair `superseded`, and write an audit event (not for `noop`).

**Retry** marks a `failed` operation `superseded` (conditional update, so a double retry gets
`409`) and runs the same reconciliation for that pair with `retry_of` and `attempt_count + 1`.

Properties: idempotent (a second run is a `noop`), self-healing for drift, safe to retry at any
point, and no duplicate accounts (lookup by `externalId`, `409` handling, and an in-process
mutex).

## Policy decision service

`cmd/policy-engine` is the first piece split out, chosen because evaluation is already pure
(`access.Decide`): it holds no state, so requests carry the catalog (policies, grants, SoD rules)
and the identities, and any replica can answer. The platform depends on the
`provisioning.Decider` interface — `LocalDecider` in-process or `pdp.Client` over HTTP — so
the split changed no domain logic. Owner-dependent status (`identity.Effective`) is resolved by
the platform before the call, keeping the engine free of directory lookups.

Failure mode: transport errors, non-200s and malformed responses map to `apperr.ErrUnavailable`
→ HTTP 503 / worker retry with backoff. Provisioning never proceeds without a decision.

Observed in kind: the Service load-balances per TCP connection, and the platform's HTTP client
reuses keep-alive connections, so one platform pod tends to talk to one engine replica. Real
spreading needs L7 balancing (service mesh, gRPC with client-side balancing, or a headless Service
with a resolver) — or more platform replicas. A production engine would also cache compiled
catalogs by version instead of receiving the full catalog per request.

## Event-driven provisioning

```text
HTTP change ──tx──▶ identities/policies/... + outbox_events (same transaction)
                                   │ poll every 1 s (status=pending, next_attempt_at<=now)
                                   ▼
                    Worker: claim (UPDATE … RETURNING) → coalesce → reconcile
                         ok → done   failed ops → pending, backoff 2 s·2ⁿ (≤60 s)   6th failure → dead
```

The outbox guarantees an event exists if and only if the change committed (no dual write).
Claiming is an atomic status change; events left `processing` by a crash are released at start-up,
so delivery is at-least-once, which is safe because reconciliation is idempotent. Events for the
same identity in one batch are coalesced because reconciliation reads current state anyway.

**Kafka mapping**: a relay would publish outbox rows to a topic keyed by identity ID (ordering per
identity, parallelism across partitions); `catalog.changed` fans out to per-identity messages. A
consumer group of provisioning workers calls `Worker.Handle` per message; retries move to a retry
topic with delay, and `dead` becomes a dead-letter topic. Domain code (`Service.Provision`,
`reconcile`) does not change.

## Design decisions

- **Reconcile against live state, not the local cache**: costs one extra GET per application
  but makes retries and partial failures trivially safe and detects drift.
- **`externalId` = platform identity ID**: stable even if email or user name change.
- **Deactivate, don't delete; keep entitlements**: reversible, preserves the target's history.
- **Retry re-evaluates** instead of replaying stored requests, so it can never apply stale intent.
- **Failure injection affects writes by default**, so live read-only views don't consume a
  failure intended for a provisioning change.
- **Pure-Go SQLite (`modernc.org/sqlite`)**: no cgo toolchain; `go test -race` works. WAL,
  `busy_timeout`, `_txlock=immediate`; times stored as fixed-width UTC text so they sort.
- **Standard library HTTP routing** (`ServeMux` method/path patterns) — no framework needed.
- **Angular embedded with `embed`**: the demo is two Go binaries; `ng serve` with a proxy for UI work.

## Testing

- Unit: policy matching (incl. inactive/terminated, case-insensitivity, determinism), entitlement
  merging, SCIM handler behaviour (auth, filter, patch, conflicts, failure injection).
- Integration (`internal/testenv`): real platform store and real SCIM connector against the
  simulated client on `httptest`, each with its own temp SQLite file. Covers joiner/mover/leaver,
  rehire, no duplicates, adoption by `externalId`, drift correction, failure recording, retry
  (including the "terminated, then rehired before retry" case), and the full HTTP API.
- `go test -race ./...`; Angular unit tests with Vitest.

## Performance

Benchmarks: `go test ./internal/evaluation/ -run '^$' -bench . -benchmem` over a synthetic
directory (10k identities, 50 departments, 100 policies, 60 roles, 180 grants, 10 apps). Apple M2 Pro:

| Benchmark | Before (scan all policies/grants) | After (`access.Engine`) |
|---|---|---|
| One identity, desired access | 2.5 µs, 9 allocs | 0.43 µs, 9 allocs (5.8×) |
| Batch evaluation, 10k identities | 36.6 ms | 14.2 ms (2.6×) |
| Simulation (two catalogs), 10k identities | 62.2 ms | 16.5 ms (3.8×) |

The CPU profile (`-cpuprofile`, `go tool pprof -top`) showed time spent in `policy.Evaluate`
scanning every policy (`TrimSpace`/`EqualFold`) and in `Calculate` scanning every grant per
identity. `access.Engine` compiles the catalog once: enabled policies indexed by normalised
department, grants indexed by role. `Policy.Matches` still makes the final decision, so the index
can only skip policies that cannot match; `TestEngineMatchesBruteForce` checks equivalence with
the naive implementation. Remaining cost is mostly per-identity map allocation (≈20 allocs per
identity in batch), which would be the next target (reuse buffers, slice-based results).

Metrics (`GET /metrics`, Prometheus text format, hand-written registry in `internal/obs`):
`surfspot_http_requests_total{method,route,status}`, `surfspot_http_request_duration_seconds{route}`,
`surfspot_scim_request_duration_seconds{method,status}`, `surfspot_provisioning_operations_total{operation,status}`,
`surfspot_outbox_events{status}`. Routes are labelled by `ServeMux` pattern
(`POST /api/identities/{id}/provision`), not raw path, to bound cardinality. Request IDs
(`X-Request-ID`) are propagated platform → SCIM client and appear in both services' logs. With
OpenTelemetry these would become trace/span IDs and OTLP metrics; the call sites stay the same.

Live profiling: set `PLATFORM_DEBUG_ADDR=127.0.0.1:6060` to serve `net/http/pprof` on a separate
localhost listener, e.g. `go tool pprof http://127.0.0.1:6060/debug/pprof/profile?seconds=10`.

## Path to production

What would change to run this as a multi-tenant SaaS service (not built):

- **Service boundaries**: identity directory, policy engine (evaluation as a stateless service,
  real-time per change and batch over all identities), provisioning workers, and connectors
  (one deployable per connector family, scaled independently, isolating third-party failures).
- **Events instead of synchronous calls**: identity and policy changes emit events (transactional
  outbox → Kafka); provisioning workers consume them per (tenant, identity) key for ordering, with
  retries, exponential backoff, and dead-letter queues. The domain code here
  (`provisioning.Service.reconcile`) is already the unit of work a worker would run.
- **Storage**: PostgreSQL/Aurora with tenant isolation (row-level security or schema per tenant);
  only `storage/sqlite` and migrations change. Audit log to an append-only, tamper-evident store.
- **Security**: authentication (OIDC) and authorisation for the API; connector credentials
  (OAuth client credentials or tokens) in a secrets manager with rotation; mTLS between services.
- **Connectors**: full SCIM (pagination, ETags, groups, `/ServiceProviderConfig` discovery),
  rate limiting per target, account aggregation to discover unmanaged accounts.
- **Operations**: Kubernetes deployments, Terraform for infrastructure, OpenTelemetry tracing
  across platform → connector → target, metrics on reconciliation latency and failure rates,
  `pprof` profiling and benchmarks for policy evaluation at scale.
