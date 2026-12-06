import { httpResource } from '@angular/common/http';
import { Component, computed, inject, signal } from '@angular/core';
import { Api, describeError } from '../api/api';
import { Application, Policy, Role } from '../api/models';

@Component({
  selector: 'app-policies-page',
  template: `
    <h1>Roles &amp; policies</h1>
    <p class="muted">
      A policy matches when it is enabled, the identity is <strong>active</strong>, and every
      populated condition equals the identity's attribute (case-insensitive). Matching policies
      grant roles; roles grant entitlements in applications. Entitlements from several roles on one
      application are merged.
    </p>
    @if (message()) {
      <p class="error">{{ message() }}</p>
    }

    <h2>Policies</h2>
    @if (policies.hasValue()) {
      <table>
        <thead>
          <tr>
            <th>Name</th>
            <th>Department</th>
            <th>Employment status</th>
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
              <td>
                <span class="badge role">{{ roleName(p.roleId) }}</span>
              </td>
              <td>
                <label class="toggle">
                  <input
                    type="checkbox"
                    [checked]="p.enabled"
                    (change)="toggle(p)"
                    [disabled]="busy()"
                  />
                  {{ p.enabled ? 'enabled' : 'disabled' }}
                </label>
              </td>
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
  protected readonly policies = httpResource<Policy[]>(() => '/api/policies');
  protected readonly roles = httpResource<Role[]>(() => '/api/roles');
  private readonly apps = httpResource<Application[]>(() => '/api/applications');

  private readonly roleNames = computed(
    () => new Map((this.roles.hasValue() ? this.roles.value() : []).map((r) => [r.id, r.name])),
  );
  private readonly appNames = computed(
    () => new Map((this.apps.hasValue() ? this.apps.value() : []).map((a) => [a.id, a.name])),
  );

  protected roleName(id: string): string {
    return this.roleNames().get(id) ?? id;
  }

  protected appName(id: string): string {
    return this.appNames().get(id) ?? id;
  }

  protected async toggle(p: Policy): Promise<void> {
    this.busy.set(true);
    this.message.set('');
    try {
      await this.api.updatePolicy({ ...p, enabled: !p.enabled });
    } catch (err) {
      this.message.set(describeError(err).message);
    } finally {
      this.busy.set(false);
      this.policies.reload();
    }
  }
}
