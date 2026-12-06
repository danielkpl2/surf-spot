# Demo script

About 10 minutes. The point to land: SurfSpot decides what access a person **should** have; a
genuinely separate application keeps its **own** accounts, and SurfSpot changes them only through a
real SCIM 2.0 HTTP integration, with every step recorded.

## Setup

```bash
make reset-demo   # both processes stopped
make run
```

Open two windows side by side:

- SurfSpot: <http://localhost:8080>
- Company Portal (simulated client): <http://localhost:8081> — refreshes every 5 seconds.

## 1. Starting point

- **Overview**: one identity, no provisioned accounts, no failures.
- **Roles & policies**: "Active Engineering employees" → role `engineering` → `developer` in
  Company Portal; "Active Finance employees" → `finance` → `finance`. Explain the semantics: all
  populated conditions must match and only active identities get anything.
- **Applications**: Company Portal, SCIM base URL, *connected* (a live authenticated lookup).
- **Company Portal page**: no accounts. Point out it is a different process with its own database.

## 2. Joiner

Identities → **Alice Smith** (Engineering, active).

- Evaluated roles: `engineering`.
- Access table: *should have* active + `developer`; *actually has* no account; state *needs create*.
- Click **Provision** → `create · succeeded`; the table goes *in sync*.
- Company Portal page: Alice, active, `developer`, SCIM `id usr_…`, `externalId idn_alice`.
  The platform correlates by its own stable ID, not by email.

## 3. Idempotency

Click **Provision** again → `noop · succeeded`. No duplicate account: the platform reads the
target's actual state and finds nothing to change.

## 4. Mover

**Edit** → Department `Finance` → Save → **Provision** → `update · succeeded`.

- Company Portal: same SCIM `id`, version bumped, entitlement `finance` (no `developer`).
- Operations → expand *summary*: the PATCH only replaced `entitlements`.

## 5. Failure

On the Company Portal page click **Fail next write** (the next SCIM create/update returns `503`;
reads still work so the live views stay accurate).

In SurfSpot click **Terminate**, then **Provision** → `deactivate · failed` with the client's error.

- Alice is still *active* in Company Portal; the access table says *needs deactivate*.
- Overview shows 1 failed operation. Nothing was lost: the identity change and the intended
  operation are both recorded.

## 6. Retry

Click **Retry** on the failed operation → `deactivate · succeeded`, attempt 2; the original is
`superseded`.

- Company Portal: Alice *disabled*; entitlements kept (deactivation, not deletion).
- Explain why retry re-reconciles instead of replaying: if Alice had been rehired in between,
  replaying "deactivate" would be wrong.

## 7. Audit

**Audit** page: identity creation/updates with before/after values, each provisioning outcome,
the retry request; actor and timestamp on each.

## 8. Policy engine: what-if and batch

- **Roles & policies → Disable…** on "Active Engineering employees": the impact preview lists who
  would lose which entitlements (and whose accounts would be deactivated). Cancel — nothing is saved.
- **New policy** (e.g. Engineering → `finance`) → **Preview impact** → Apply. Point out that
  entitlements from both roles are merged on the one Company Portal account.
- **Overview → Batch policy evaluation**: every identity evaluated in microseconds against
  SurfSpot's records, with the pending change per identity; **Provision all** reconciles them.

## 9. Separation of duties

- **Roles & policies** lists the rule "Developers cannot hold finance access".
- **New policy**: Engineering → role `finance` → **Preview impact**: the preview warns Alice would
  break the rule. Apply anyway, open Alice, **Provision** → `blocked` with the rule named; the
  access table shows *blocked (SoD)* and Company Portal still has only `developer`.
- Disable the new policy (preview shows the violation disappears) and Provision → back in sync.

## 10. Non-human identities (AI agents)

- Identities: "Alice's Coding Agent" is an `agent` owned by Alice. Policies: department policies
  apply to `human` only; "AI agents get read-only access" applies to `agent`.
- Provision Alice → two creates: Alice (`developer`) and her agent (`read-only`).
- Terminate Alice → Provision → both deactivated. Open the agent: still `active` itself, but its
  owner is terminated, so its access is suspended. Accountability flows from the human owner.

Note: with the agent seeded, step 5's "Fail next write" fails Alice's deactivation; the agent's
deactivation (the next write) succeeds. Retry then fixes Alice.

## 11. Event-driven provisioning (optional, restart needed)

Start with `AUTO_PROVISION=true make run`. Edit Alice (e.g. job title) and save — without
clicking Provision, Company Portal updates within ~1 s. Then run
`curl -XPOST localhost:8081/admin/fail-next -d '{"count":2}'` and edit again: Operations → outbox
shows the event failed, was retried with backoff, and completed on a later attempt.

## 12. Observability

`curl -s -XPOST -H 'X-Request-ID: demo-123' localhost:8080/api/identities/idn_alice/provision` —
the same `request_id=demo-123` appears in the platform's and the client's logs.
`curl -s localhost:8080/metrics | grep surfspot_` shows request, SCIM latency and provisioning
outcome metrics.

## Optional extras

- **Drift**: `curl -s -XPATCH -H 'Authorization: Bearer surfspot-demo-token' -H 'Content-Type: application/scim+json' localhost:8081/scim/v2/Users/<id> -d '{"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"],"Operations":[{"op":"replace","path":"active","value":true}]}'`
  re-enables Alice behind SurfSpot's back; the access table shows *needs deactivate*; Provision fixes it.
- **Rehire**: **Reactivate** + Provision → the same account is reactivated with the entitlements now desired.
- **New joiner**: Identities → New identity (e.g. Bob, Finance) → Provision.

## curl-only variant

```bash
API=localhost:8080/api; A=$API/identities/idn_alice
curl -s -XPOST $A/provision                       # create
curl -s -XPOST $A/provision                       # noop
curl -s $A | sed 's/"Engineering"/"Finance"/' | curl -s -XPUT -d @- $A
curl -s -XPOST $A/provision                       # update entitlements
curl -s -XPOST localhost:8081/admin/fail-next
curl -s $A | sed 's/"active"/"terminated"/' | curl -s -XPUT -d @- $A
curl -s -XPOST $A/provision                       # deactivate · failed  (note the operation id)
curl -s -XPOST $API/operations/<operation-id>/retry
curl -s -H 'Authorization: Bearer surfspot-demo-token' localhost:8081/scim/v2/Users
curl -s "$API/audit?entityType=identity&entityId=idn_alice"
```
