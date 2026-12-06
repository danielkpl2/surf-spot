import { httpResource } from '@angular/common/http';
import { DatePipe, JsonPipe } from '@angular/common';
import { Component, computed, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { Api, describeError } from '../api/api';
import { Application, Identity, OpStatus, Operation, OutboxResponse } from '../api/models';

@Component({
  selector: 'app-operations-page',
  imports: [RouterLink, DatePipe, JsonPipe],
  template: `
    <div class="page-head">
      <h1>Provisioning operations</h1>
      <label>
        Status
        <select [value]="status()" (change)="status.set($any($event.target).value)">
          <option value="">all</option>
          @for (s of statuses; track s) {
            <option [value]="s">{{ s }}</option>
          }
        </select>
      </label>
    </div>
    @if (outbox.hasValue()) {
      @let ob = outbox.value();
      <div class="card">
        <strong>Event-driven provisioning:</strong>
        @if (ob.autoProvision) {
          <span class="badge succeeded">on</span> identity and policy changes are written to an
          outbox in the same transaction and provisioned by a background worker (retries with
          backoff, dead-letter after repeated failures).
        } @else {
          <span class="badge">off</span> changes are queued in the outbox but only provisioned on
          demand. Start the platform with <code>AUTO_PROVISION=true</code> to enable the worker.
        }
        <div class="small">
          Outbox: {{ ob.counts.pending }} pending · {{ ob.counts.done }} done ·
          <span [class.error]="ob.counts.dead > 0">{{ ob.counts.dead }} dead</span>
          <button class="small" (click)="outbox.reload()">Refresh</button>
        </div>
        @if (ob.events.length) {
          <details>
            <summary>recent events</summary>
            <table>
              <thead>
                <tr>
                  <th>#</th>
                  <th>When</th>
                  <th>Event</th>
                  <th>Identity</th>
                  <th>Status</th>
                  <th>Attempts</th>
                  <th>Next attempt</th>
                  <th>Last error</th>
                </tr>
              </thead>
              <tbody>
                @for (e of ob.events; track e.seq) {
                  <tr>
                    <td>{{ e.seq }}</td>
                    <td>{{ e.createdAt | date: 'HH:mm:ss' }}</td>
                    <td>{{ e.type }}</td>
                    <td>
                      @if (e.identityId) {
                        <a [routerLink]="['/identities', e.identityId]">{{
                          identityName(e.identityId)
                        }}</a>
                      } @else {
                        <span class="muted">all identities</span>
                      }
                    </td>
                    <td>
                      <span
                        class="badge"
                        [class]="
                          e.status === 'dead'
                            ? 'failed'
                            : e.status === 'done'
                              ? 'succeeded'
                              : 'pending'
                        "
                        >{{ e.status }}</span
                      >
                    </td>
                    <td>{{ e.attempts }}</td>
                    <td>
                      {{ e.status === 'pending' ? (e.nextAttemptAt | date: 'HH:mm:ss') : '' }}
                    </td>
                    <td class="error small">{{ e.lastError }}</td>
                  </tr>
                }
              </tbody>
            </table>
          </details>
        }
      </div>
    }
    @if (message()) {
      <p class="error">{{ message() }}</p>
    }
    @if (operations.hasValue()) {
      <table>
        <thead>
          <tr>
            <th>When</th>
            <th>Identity</th>
            <th>Application</th>
            <th>Operation</th>
            <th>Status</th>
            <th>Attempt</th>
            <th>Error</th>
            <th>Request</th>
            <th></th>
          </tr>
        </thead>
        <tbody>
          @for (op of operations.value(); track op.id) {
            <tr>
              <td>{{ op.createdAt | date: 'MMM d, HH:mm:ss' }}</td>
              <td>
                <a [routerLink]="['/identities', op.identityId]">{{
                  identityName(op.identityId)
                }}</a>
              </td>
              <td>{{ appName(op.applicationId) }}</td>
              <td>{{ op.operation }}</td>
              <td>
                <span class="badge" [class]="op.status">{{ op.status }}</span>
              </td>
              <td>
                {{ op.attemptCount }}
                @if (op.retryOf) {
                  <span class="small muted" [title]="op.retryOf">(retry)</span>
                }
              </td>
              <td class="error small">{{ op.errorMessage }}</td>
              <td>
                <details>
                  <summary>summary</summary>
                  <pre>{{ op.requestSummary | json }}</pre>
                </details>
              </td>
              <td>
                @if (op.status === 'failed') {
                  <button (click)="retry(op)" [disabled]="busy()">Retry</button>
                }
              </td>
            </tr>
          } @empty {
            <tr>
              <td colspan="9" class="muted">No operations.</td>
            </tr>
          }
        </tbody>
      </table>
    }
  `,
})
export class OperationsPage {
  private readonly api = inject(Api);
  protected readonly statuses: OpStatus[] = [
    'failed',
    'blocked',
    'succeeded',
    'superseded',
    'pending',
  ];
  protected readonly status = signal('');
  protected readonly busy = signal(false);
  protected readonly message = signal('');

  protected readonly operations = httpResource<Operation[]>(() => {
    const s = this.status();
    return s ? `/api/operations?status=${s}` : '/api/operations';
  });
  private readonly identities = httpResource<Identity[]>(() => '/api/identities');
  protected readonly outbox = httpResource<OutboxResponse>(() => '/api/outbox?limit=20');
  private readonly apps = httpResource<Application[]>(() => '/api/applications');
  private readonly identityNames = computed(
    () =>
      new Map(
        (this.identities.hasValue() ? this.identities.value() : []).map((i) => [
          i.id,
          `${i.givenName} ${i.familyName}`,
        ]),
      ),
  );
  private readonly appNames = computed(
    () => new Map((this.apps.hasValue() ? this.apps.value() : []).map((a) => [a.id, a.name])),
  );

  protected identityName(id: string): string {
    return this.identityNames().get(id) ?? id;
  }

  protected appName(id: string): string {
    return this.appNames().get(id) ?? id;
  }

  protected async retry(op: Operation): Promise<void> {
    this.busy.set(true);
    this.message.set('');
    try {
      const result = await this.api.retry(op.id);
      if (result.status === 'failed') {
        this.message.set(`Retry failed again: ${result.errorMessage}`);
      }
    } catch (err) {
      this.message.set(describeError(err).message);
    } finally {
      this.busy.set(false);
      this.operations.reload();
      this.outbox.reload();
    }
  }
}
