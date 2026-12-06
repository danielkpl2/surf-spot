import { httpResource } from '@angular/common/http';
import { DatePipe, JsonPipe } from '@angular/common';
import { Component, computed, inject, input, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { Api, clientPageUrl, describeError } from '../api/api';
import {
  AccessView,
  AuditEvent,
  EmploymentStatus,
  Identity,
  Operation,
  ProvisionResult,
  Role,
} from '../api/models';
import { IdentityForm } from './identity-form';

@Component({
  selector: 'app-identity-detail-page',
  imports: [RouterLink, DatePipe, JsonPipe, IdentityForm],
  template: `
    <p><a routerLink="/identities">&larr; Identities</a></p>
    @if (identity.error()) {
      <p class="error">Identity not found.</p>
    } @else if (identity.hasValue()) {
      @let i = identity.value();
      <div class="page-head">
        <h1>
          {{ i.givenName }} {{ i.familyName }}
          <span class="badge" [class]="i.employmentStatus">{{ i.employmentStatus }}</span>
          @if (i.kind !== 'human') {
            <span class="badge" [class]="'kind-' + i.kind">{{ i.kind }}</span>
          }
        </h1>
        <div class="actions">
          <button class="primary" (click)="provision()" [disabled]="busy()">
            {{ busy() ? 'Working…' : 'Provision' }}
          </button>
          @if (!editing()) {
            <button (click)="editing.set(true)">Edit</button>
          }
          @if (i.employmentStatus === 'active') {
            <button class="danger" (click)="setStatus(i, 'terminated')" [disabled]="busy()">
              Terminate
            </button>
          } @else {
            <button (click)="setStatus(i, 'active')" [disabled]="busy()">Reactivate</button>
          }
        </div>
      </div>
      @if (message()) {
        <p class="error">{{ message() }}</p>
      }

      @if (editing()) {
        <app-identity-form [identity]="i" (saved)="saved()" (cancelled)="editing.set(false)" />
      } @else {
        <dl class="card attrs">
          <dt>Email</dt>
          <dd>{{ i.email }}</dd>
          <dt>User name</dt>
          <dd>{{ i.userName }}</dd>
          <dt>Department</dt>
          <dd>{{ i.department || '—' }}</dd>
          <dt>Job title</dt>
          <dd>{{ i.jobTitle || '—' }}</dd>
          @if (i.ownerId) {
            <dt>Owner</dt>
            <dd>
              @if (owner.hasValue()) {
                @let o = owner.value();
                <a [routerLink]="['/identities', o.id]">{{ o.givenName }} {{ o.familyName }}</a>
                <span class="badge" [class]="o.employmentStatus">{{ o.employmentStatus }}</span>
                @if (o.employmentStatus !== 'active') {
                  <span class="error small">— access suspended while the owner is not active</span>
                }
              }
            </dd>
          }
          @if (owned().length) {
            <dt>Owns</dt>
            <dd>
              @for (o of owned(); track o.id) {
                <a [routerLink]="['/identities', o.id]">{{ o.givenName }} {{ o.familyName }}</a>
                <span class="badge" [class]="'kind-' + o.kind">{{ o.kind }}</span>
                <span class="small muted">(provisioned together with this person)</span>
              }
            </dd>
          }
          <dt>Platform ID</dt>
          <dd>
            <code>{{ i.id }}</code> <span class="muted">(sent as SCIM externalId)</span>
          </dd>
          <dt>Updated</dt>
          <dd>{{ i.updatedAt | date: 'medium' }}</dd>
        </dl>
      }

      @if (lastRun(); as run) {
        <div class="card notice">
          <strong>Last provisioning run:</strong>
          @for (op of run.operations; track op.id) {
            <span class="badge" [class]="op.status"
              >{{ op.identityId === id() ? '' : ownedName(op.identityId) + ': '
              }}{{ op.operation }} · {{ op.status }}</span
            >
            @if (op.errorMessage) {
              <span class="error small">{{ op.errorMessage }}</span>
            }
          } @empty {
            nothing to do (no desired access and no existing accounts).
          }
        </div>
      }

      <h2>Access: should have vs actually has</h2>
      @if (access.hasValue()) {
        @let view = access.value();
        @for (a of view.applications; track a.application.id) {
          @for (v of a.violations; track v.ruleId) {
            <div class="card violation">
              <strong>Separation-of-duties violation:</strong> “{{ v.ruleName }}” —
              {{ a.application.name }} would grant both <strong>{{ v.entitlements[0] }}</strong> and
              <strong>{{ v.entitlements[1] }}</strong>. Provisioning is blocked for this application
              until a policy or role changes.
            </div>
          }
        }
        <p>
          Evaluated roles:
          @for (r of view.roles; track r) {
            <span class="badge role">{{ roleName(r) }}</span>
          } @empty {
            <span class="muted"
              >none{{ i.employmentStatus !== 'active' ? ' (identity is not active)' : '' }}</span
            >
          }
          <a routerLink="/policies" class="small">policies</a>
        </p>
        <table class="compare">
          <thead>
            <tr>
              <th>Application</th>
              <th>SurfSpot says <em>should</em> have</th>
              <th>Client <em>actually</em> has (live SCIM read)</th>
              <th>State</th>
            </tr>
          </thead>
          <tbody>
            @for (a of view.applications; track a.application.id) {
              <tr>
                <td>
                  {{ a.application.name }}<br />
                  <a
                    class="small"
                    [href]="clientUrl(a.application.baseUrl, a.application.consoleUrl)"
                    target="_blank"
                    rel="noopener"
                    >open client page ↗</a
                  >
                </td>
                <td>
                  @if (a.desired; as d) {
                    <span class="badge active">active</span>
                    <div>
                      Entitlements: <strong>{{ d.entitlements.join(', ') }}</strong>
                    </div>
                    <div class="small muted">via {{ roleNames(d.roles) }}</div>
                  } @else {
                    <span class="badge terminated">no active access</span>
                  }
                </td>
                <td>
                  @if (a.actualError) {
                    <span class="error small">{{ a.actualError }}</span>
                  } @else if (a.actual; as t) {
                    <span class="badge" [class]="t.active ? 'active' : 'terminated'">{{
                      t.active ? 'active' : 'disabled'
                    }}</span>
                    <div>
                      Entitlements: <strong>{{ (t.entitlements ?? []).join(', ') || '—' }}</strong>
                    </div>
                    <div class="small muted">
                      SCIM id <code>{{ t.targetId }}</code>
                    </div>
                  } @else {
                    <span class="muted">no account</span>
                  }
                </td>
                <td>
                  @if (a.violations.length) {
                    <span class="badge blocked">blocked (SoD)</span>
                  } @else if (a.actualError) {
                    <span class="badge failed">unknown</span>
                  } @else if (a.inSync) {
                    <span class="badge succeeded">in sync</span>
                  } @else {
                    <span class="badge pending">needs {{ a.pendingAction }}</span>
                  }
                </td>
              </tr>
            } @empty {
              <tr>
                <td colspan="4" class="muted">No desired access and no accounts.</td>
              </tr>
            }
          </tbody>
        </table>
      } @else if (access.isLoading()) {
        <p>Loading access…</p>
      }

      <h2>Provisioning operations</h2>
      @if (operations.hasValue()) {
        <table>
          <thead>
            <tr>
              <th>When</th>
              <th>Operation</th>
              <th>Status</th>
              <th>Attempt</th>
              <th>Error</th>
              <th></th>
            </tr>
          </thead>
          <tbody>
            @for (op of operations.value(); track op.id) {
              <tr>
                <td>{{ op.createdAt | date: 'HH:mm:ss' }}</td>
                <td>{{ op.operation }}</td>
                <td>
                  <span class="badge" [class]="op.status">{{ op.status }}</span>
                </td>
                <td>{{ op.attemptCount }}</td>
                <td class="error small">{{ op.errorMessage }}</td>
                <td>
                  @if (op.status === 'failed') {
                    <button (click)="retry(op)" [disabled]="busy()">Retry</button>
                  }
                </td>
              </tr>
            } @empty {
              <tr>
                <td colspan="6" class="muted">Not provisioned yet.</td>
              </tr>
            }
          </tbody>
        </table>
      }

      <h2>Audit history</h2>
      @if (audit.hasValue()) {
        <table>
          <thead>
            <tr>
              <th>When</th>
              <th>Actor</th>
              <th>Action</th>
              <th>Details</th>
            </tr>
          </thead>
          <tbody>
            @for (e of audit.value(); track e.id) {
              <tr>
                <td>{{ e.createdAt | date: 'HH:mm:ss' }}</td>
                <td>{{ e.actor }}</td>
                <td>{{ e.action }}</td>
                <td>
                  <details>
                    <summary>details</summary>
                    <pre>{{ e.details | json }}</pre>
                  </details>
                </td>
              </tr>
            }
          </tbody>
        </table>
      }
    } @else {
      <p>Loading…</p>
    }
  `,
})
export class IdentityDetailPage {
  readonly id = input.required<string>();

  private readonly api = inject(Api);
  protected readonly editing = signal(false);
  protected readonly busy = signal(false);
  protected readonly message = signal('');
  protected readonly lastRun = signal<ProvisionResult | null>(null);

  protected readonly identity = httpResource<Identity>(
    () => `/api/identities/${encodeURIComponent(this.id())}`,
  );
  protected readonly access = httpResource<AccessView>(
    () => `/api/identities/${encodeURIComponent(this.id())}/access`,
  );
  protected readonly operations = httpResource<Operation[]>(
    () => `/api/operations?identityId=${encodeURIComponent(this.id())}&limit=20`,
  );
  protected readonly audit = httpResource<AuditEvent[]>(
    () => `/api/audit?entityType=identity&entityId=${encodeURIComponent(this.id())}&limit=50`,
  );
  protected readonly owner = httpResource<Identity>(() => {
    const ownerId = this.identity.hasValue() ? this.identity.value().ownerId : undefined;
    return ownerId ? `/api/identities/${encodeURIComponent(ownerId)}` : undefined;
  });
  private readonly allIdentities = httpResource<Identity[]>(() => '/api/identities');
  protected readonly owned = computed(() =>
    (this.allIdentities.hasValue() ? this.allIdentities.value() : []).filter(
      (x) => x.ownerId === this.id(),
    ),
  );
  private readonly roles = httpResource<Role[]>(() => '/api/roles', { defaultValue: [] });
  private readonly roleNamesById = computed(
    () => new Map((this.roles.hasValue() ? this.roles.value() : []).map((r) => [r.id, r.name])),
  );

  protected ownedName(id: string): string {
    const o = this.owned().find((x) => x.id === id);
    return o ? `${o.givenName} ${o.familyName}` : id;
  }

  protected roleName(id: string): string {
    return this.roleNamesById().get(id) ?? id;
  }

  protected roleNames(ids: string[]): string {
    return ids.map((id) => this.roleName(id)).join(', ');
  }

  protected clientUrl(baseUrl: string, consoleUrl?: string): string {
    return clientPageUrl(baseUrl, consoleUrl);
  }

  protected provision(): Promise<void> {
    return this.run(async () => this.lastRun.set(await this.api.provision(this.id())));
  }

  protected retry(op: Operation): Promise<void> {
    return this.run(async () => {
      const result = await this.api.retry(op.id);
      this.lastRun.set({ identityId: this.id(), roles: [], operations: [result] });
    });
  }

  protected setStatus(i: Identity, employmentStatus: EmploymentStatus): Promise<void> {
    return this.run(async () => {
      await this.api.updateIdentity(i.id, { ...i, employmentStatus });
      this.lastRun.set(null);
    });
  }

  protected saved(): void {
    this.editing.set(false);
    this.lastRun.set(null);
    this.reload();
  }

  private async run(action: () => Promise<void>): Promise<void> {
    this.busy.set(true);
    this.message.set('');
    try {
      await action();
    } catch (err) {
      this.message.set(describeError(err).message);
    } finally {
      this.busy.set(false);
      this.reload();
    }
  }

  private reload(): void {
    this.identity.reload();
    this.owner.reload();
    this.allIdentities.reload();
    this.access.reload();
    this.operations.reload();
    this.audit.reload();
  }
}
