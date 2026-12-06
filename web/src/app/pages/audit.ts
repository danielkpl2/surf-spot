import { httpResource } from '@angular/common/http';
import { DatePipe, JsonPipe } from '@angular/common';
import { Component, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { AuditEvent } from '../api/models';

@Component({
  selector: 'app-audit-page',
  imports: [RouterLink, DatePipe, JsonPipe],
  template: `
    <div class="page-head">
      <h1>Audit log</h1>
      <label>
        Entity type
        <select [value]="entityType()" (change)="entityType.set($any($event.target).value)">
          <option value="">all</option>
          @for (t of entityTypes; track t) {
            <option [value]="t">{{ t }}</option>
          }
        </select>
      </label>
    </div>
    <p class="muted">Append-only application-level log (newest first).</p>
    @if (events.hasValue()) {
      <table>
        <thead>
          <tr>
            <th>When</th>
            <th>Actor</th>
            <th>Action</th>
            <th>Entity</th>
            <th>Details</th>
          </tr>
        </thead>
        <tbody>
          @for (e of events.value(); track e.id) {
            <tr>
              <td>{{ e.createdAt | date: 'MMM d, HH:mm:ss' }}</td>
              <td>{{ e.actor }}</td>
              <td>{{ e.action }}</td>
              <td>
                @if (e.entityType === 'identity') {
                  <a [routerLink]="['/identities', e.entityId]"
                    >{{ e.entityType }} {{ e.entityId }}</a
                  >
                } @else {
                  {{ e.entityType }} <code>{{ e.entityId }}</code>
                }
              </td>
              <td>
                <details>
                  <summary>details</summary>
                  <pre>{{ e.details | json }}</pre>
                </details>
              </td>
            </tr>
          } @empty {
            <tr>
              <td colspan="5" class="muted">No events.</td>
            </tr>
          }
        </tbody>
      </table>
    }
  `,
})
export class AuditPage {
  protected readonly entityTypes = ['identity', 'operation', 'policy', 'role', 'application'];
  protected readonly entityType = signal('');
  protected readonly events = httpResource<AuditEvent[]>(() => {
    const t = this.entityType();
    return t ? `/api/audit?entityType=${t}` : '/api/audit';
  });
}
