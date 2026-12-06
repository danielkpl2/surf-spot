import { httpResource } from '@angular/common/http';
import { Component, computed, inject, signal } from '@angular/core';
import { FormBuilder, ReactiveFormsModule, Validators } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { Api, describeError } from '../api/api';
import {
  Application,
  EmploymentStatus,
  IdentityKind,
  Policy,
  PolicyInput,
  Role,
  Simulation,
  SoDRule,
} from '../api/models';

/** A proposed change awaiting confirmation, with its simulated impact. */
interface Proposal {
  title: string;
  input: PolicyInput;
  simulation: Simulation;
  apply: () => Promise<unknown>;
}

@Component({
  selector: 'app-policies-page',
  imports: [RouterLink, ReactiveFormsModule],
  template: `
    <div class="page-head">
      <h1>Roles &amp; policies</h1>
      @if (!creating()) {
        <button class="primary" (click)="creating.set(true)">New policy</button>
      }
    </div>
    <p class="muted">
      A policy matches when it is enabled, the identity is <strong>active</strong> (agents and
      service accounts also need an active owner), and every populated condition equals the
      identity's attribute (case-insensitive). Matching policies grant roles; roles grant
      entitlements in applications. Entitlements from several roles on one application are merged.
      Every change is previewed (what-if simulation) before it is saved.
    </p>
    @if (message()) {
      <p class="error">{{ message() }}</p>
    }

    @if (creating()) {
      <form [formGroup]="form" (ngSubmit)="previewCreate()" class="card form">
        <h3>New policy</h3>
        <div class="grid">
          <label>Name <input formControlName="name" /></label>
          <label
            >Department (blank = any) <input formControlName="department" list="departments"
          /></label>
          <label>
            Identity kind
            <select formControlName="kind">
              <option value="">any</option>
              <option value="human">human</option>
              <option value="agent">agent</option>
              <option value="service">service</option>
            </select>
          </label>
          <label>
            Employment status
            <select formControlName="employmentStatus">
              <option value="">any</option>
              <option value="active">active</option>
            </select>
          </label>
          <label>
            Grants role
            <select formControlName="roleId">
              <option value="" disabled>choose…</option>
              @for (r of roleList(); track r.id) {
                <option [value]="r.id">{{ r.name }}</option>
              }
            </select>
          </label>
        </div>
        <datalist id="departments">
          <option value="Engineering"></option>
          <option value="Finance"></option>
        </datalist>
        <div class="actions">
          <button type="submit" class="primary" [disabled]="form.invalid || busy()">
            Preview impact
          </button>
          <button type="button" (click)="creating.set(false)">Cancel</button>
        </div>
      </form>
    }

    @if (proposal(); as p) {
      <div class="card impact">
        <h3>Impact preview: {{ p.title }}</h3>
        @if (p.simulation.affected.length === 0) {
          <p>No identity's access would change ({{ p.simulation.identities }} evaluated).</p>
        } @else {
          <p>
            {{ p.simulation.affected.length }} of {{ p.simulation.identities }} identities affected:
            <strong class="gain">+{{ p.simulation.gains }}</strong> entitlement(s) granted,
            <strong class="loss">&minus;{{ p.simulation.losses }}</strong> removed.
          </p>
          <table>
            <thead>
              <tr>
                <th>Identity</th>
                <th>Roles before &rarr; after</th>
                <th>Access changes</th>
              </tr>
            </thead>
            <tbody>
              @for (i of p.simulation.affected; track i.identityId) {
                <tr>
                  <td>
                    <a [routerLink]="['/identities', i.identityId]">{{ i.name }}</a>
                  </td>
                  <td>
                    {{ roleNames(i.rolesBefore) || 'none' }} &rarr;
                    {{ roleNames(i.rolesAfter) || 'none' }}
                  </td>
                  <td>
                    @for (c of i.changes; track c.applicationId) {
                      <div>
                        {{ appName(c.applicationId) }}:
                        @for (e of c.gained; track e) {
                          <span class="gain">+{{ e }}</span>
                        }
                        @for (e of c.lost; track e) {
                          <span class="loss">&minus;{{ e }}</span>
                        }
                        @if (c.accessGranted) {
                          <span class="small muted">(account created/reactivated)</span>
                        }
                        @if (c.accessRemoved) {
                          <span class="small muted">(account deactivated)</span>
                        }
                      </div>
                    }
                  </td>
                </tr>
              }
            </tbody>
          </table>
        }
        <p class="small muted">
          Saving changes desired access only; target accounts change when identities are
          provisioned.
        </p>
        <div class="actions">
          <button class="primary" (click)="confirm(p)" [disabled]="busy()">Apply</button>
          <button (click)="proposal.set(null)">Cancel</button>
        </div>
      </div>
    }

    <h2>Policies</h2>
    @if (policies.hasValue()) {
      <table>
        <thead>
          <tr>
            <th>Name</th>
            <th>Department</th>
            <th>Employment status</th>
            <th>Kind</th>
            <th>Grants role</th>
            <th>Enabled</th>
          </tr>
        </thead>
        <tbody>
          @for (p of policies.value(); track p.id) {
            <tr [class.muted]="!p.enabled">
              <td>{{ p.name }}</td>
              <td>{{ p.department || 'any' }}</td>
              <td>{{ p.employmentStatus || 'any' }}</td>
              <td>{{ p.kind || 'any' }}</td>
              <td>
                <span class="badge role">{{ roleName(p.roleId) }}</span>
              </td>
              <td>
                <button class="small" (click)="previewToggle(p)" [disabled]="busy()">
                  {{ p.enabled ? 'Disable…' : 'Enable…' }}
                </button>
                <span class="small">{{ p.enabled ? 'enabled' : 'disabled' }}</span>
              </td>
            </tr>
          }
        </tbody>
      </table>
    }

    <h2>Separation-of-duties rules</h2>
    @if (sodRules.hasValue()) {
      <table>
        <thead>
          <tr>
            <th>Rule</th>
            <th>Application</th>
            <th>Conflicting entitlements</th>
            <th>Why</th>
          </tr>
        </thead>
        <tbody>
          @for (r of sodRules.value(); track r.id) {
            <tr>
              <td>{{ r.name }}</td>
              <td>{{ appName(r.applicationId) }}</td>
              <td>
                <strong>{{ r.entitlementA }}</strong> + <strong>{{ r.entitlementB }}</strong>
              </td>
              <td class="small">{{ r.description }}</td>
            </tr>
          } @empty {
            <tr>
              <td colspan="4" class="muted">No rules.</td>
            </tr>
          }
        </tbody>
      </table>
    }

    <h2>Roles</h2>
    @if (roles.hasValue()) {
      <table>
        <thead>
          <tr>
            <th>Role</th>
            <th>Description</th>
            <th>Grants</th>
          </tr>
        </thead>
        <tbody>
          @for (r of roles.value(); track r.id) {
            <tr>
              <td>
                <span class="badge role">{{ r.name }}</span>
              </td>
              <td>{{ r.description }}</td>
              <td>
                @for (g of r.grants; track g.applicationId + g.entitlement) {
                  <div>
                    <strong>{{ g.entitlement }}</strong> in {{ appName(g.applicationId) }}
                  </div>
                } @empty {
                  <span class="muted">nothing</span>
                }
              </td>
            </tr>
          }
        </tbody>
      </table>
    }
  `,
})
export class PoliciesPage {
  private readonly api = inject(Api);
  protected readonly busy = signal(false);
  protected readonly message = signal('');
  protected readonly creating = signal(false);
  protected readonly proposal = signal<Proposal | null>(null);

  protected readonly policies = httpResource<Policy[]>(() => '/api/policies');
  protected readonly roles = httpResource<Role[]>(() => '/api/roles');
  private readonly apps = httpResource<Application[]>(() => '/api/applications');
  protected readonly sodRules = httpResource<SoDRule[]>(() => '/api/sod-rules');

  protected readonly roleList = computed(() => (this.roles.hasValue() ? this.roles.value() : []));
  private readonly roleNamesById = computed(
    () => new Map(this.roleList().map((r) => [r.id, r.name])),
  );
  private readonly appNames = computed(
    () => new Map((this.apps.hasValue() ? this.apps.value() : []).map((a) => [a.id, a.name])),
  );

  protected readonly form = inject(FormBuilder).nonNullable.group({
    name: ['', Validators.required],
    department: [''],
    employmentStatus: ['active' as EmploymentStatus | ''],
    kind: ['human' as IdentityKind | ''],
    roleId: ['', Validators.required],
  });

  protected roleName(id: string): string {
    return this.roleNamesById().get(id) ?? id;
  }

  protected roleNames(ids: string[]): string {
    return ids.map((id) => this.roleName(id)).join(', ');
  }

  protected appName(id: string): string {
    return this.appNames().get(id) ?? id;
  }

  protected previewToggle(p: Policy): Promise<void> {
    const input: PolicyInput & { id: string } = { ...p, enabled: !p.enabled };
    return this.preview(`${p.enabled ? 'disable' : 'enable'} “${p.name}”`, input, () =>
      this.api.updatePolicy(input),
    );
  }

  protected previewCreate(): Promise<void> {
    const input: PolicyInput = { ...this.form.getRawValue(), enabled: true };
    return this.preview(`create “${input.name}”`, input, async () => {
      await this.api.createPolicy(input);
      this.creating.set(false);
      this.form.reset();
    });
  }

  protected async confirm(p: Proposal): Promise<void> {
    await this.run(async () => {
      await p.apply();
      this.proposal.set(null);
      this.policies.reload();
    });
  }

  private preview(title: string, input: PolicyInput, apply: () => Promise<unknown>): Promise<void> {
    return this.run(async () => {
      const { simulation } = await this.api.simulatePolicy(input);
      this.proposal.set({ title, input, simulation, apply });
    });
  }

  private async run(action: () => Promise<void>): Promise<void> {
    this.busy.set(true);
    this.message.set('');
    try {
      await action();
    } catch (err) {
      const { message, fields } = describeError(err);
      this.message.set(
        [message, ...Object.entries(fields).map(([k, v]) => `${k}: ${v}`)].join(' — '),
      );
    } finally {
      this.busy.set(false);
    }
  }
}
