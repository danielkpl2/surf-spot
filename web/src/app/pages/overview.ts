import { httpResource } from '@angular/common/http';
import { DatePipe } from '@angular/common';
import { Component, computed, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { Api, clientPageUrl, describeError } from '../api/api';
import {
  Application,
  BatchProvisionResult,
  EvaluationResponse,
  Identity,
  Operation,
  Overview,
} from '../api/models';

@Component({
  selector: 'app-overview-page',
  imports: [RouterLink, DatePipe],
  template: `
    <h1>Overview</h1>
    @if (overview.error()) {
      <p class="error">Cannot reach the SurfSpot API. Is the platform running?</p>
    } @else if (overview.hasValue()) {
      @let o = overview.value();
      <div class="cards">
        <a class="card stat" routerLink="/identities"
          ><span>{{ o.identities }}</span
          >identities ({{ o.activeIdentities }} active)</a
        >
        <a class="card stat" routerLink="/applications"
          ><span>{{ o.activeAccounts }}</span
          >active provisioned accounts</a
        >
        <a class="card stat" routerLink="/operations" [class.alert]="o.failedOperations > 0">
          <span>{{ o.failedOperations }}</span>failed operations
        </a>
      </div>
    }

    <div class="page-head">
      <h2>Batch policy evaluation</h2>
      <button class="primary" (click)="provisionAll()" [disabled]="busy()">
        {{ busy() ? 'Provisioning…' : 'Provision all' }}
      </button>
    </div>
    @if (message()) {
      <p class="error">{{ message() }}</p>
    }
    @if (batch(); as b) {
      <div class="card notice">
        <strong>Provisioned {{ b.identities }} identities:</strong>
        @for (c of countList(b.counts); track c[0]) {
          <span class="badge">{{ c[0] }} × {{ c[1] }}</span>
        }
        @if (b.failed) {
          <span class="badge failed">{{ b.failed }} failed</span>
        }
      </div>
    }
    @if (evaluation.hasValue()) {
      @let ev = evaluation.value();
      <p class="muted small">
        Evaluated {{ ev.evaluation.identities }} identities against all policies in
        {{ ev.durationMicros }} µs, compared with SurfSpot's provisioning records (Provision then
        reads each target live). {{ ev.evaluation.inSync }} in sync.
        @if (ev.evaluation.violations) {
          <span class="badge blocked">{{ ev.evaluation.violations }} with SoD violations</span>
        }
      </p>
      @if (ev.evaluation.needsChange.length) {
        <table>
          <thead>
            <tr>
              <th>Identity</th>
              <th>Roles</th>
              <th>Pending changes</th>
            </tr>
          </thead>
          <tbody>
            @for (e of ev.evaluation.needsChange; track e.identityId) {
              <tr>
                <td>
                  <a [routerLink]="['/identities', e.identityId]">{{ e.name }}</a>
                </td>
                <td>{{ e.roles.length }}</td>
                <td>
                  @for (v of e.violations; track v.ruleId) {
                    <div>
                      <span class="badge blocked">SoD</span> {{ v.ruleName }} ({{
                        v.entitlements[0]
                      }}
                      + {{ v.entitlements[1] }})
                    </div>
                  }
                  @for (c of e.pending; track c.applicationId) {
                    <div>
                      <span class="badge pending">{{ c.action }}</span>
                      {{ appName(c.applicationId) }}: {{ c.recorded.join(', ') || '—' }} &rarr;
                      {{ c.desired.join(', ') || 'no access' }}
                    </div>
                  }
                </td>
              </tr>
            }
          </tbody>
        </table>
      } @else {
        <p><span class="badge succeeded">all identities in sync</span></p>
      }
    }

    <h2>Identities</h2>
    @if (identities.hasValue()) {
      <ul class="plain">
        @for (i of identities.value(); track i.id) {
          <li>
            <a [routerLink]="['/identities', i.id]">{{ i.givenName }} {{ i.familyName }}</a>
            — {{ i.department || 'no department' }}
            <span class="badge" [class]="i.employmentStatus">{{ i.employmentStatus }}</span>
          </li>
        }
      </ul>
    }

    <h2>Connected applications</h2>
    @if (applications.hasValue()) {
      <ul class="plain">
        @for (a of applications.value(); track a.id) {
          <li>
            {{ a.name }} ({{ a.type }}) —
            <a [href]="clientUrl(a.baseUrl, a.consoleUrl)" target="_blank" rel="noopener"
              >open the client's own page ↗</a
            >
          </li>
        }
      </ul>
    }

    @if (failedOps().length) {
      <h2>Unresolved failures</h2>
      <table>
        <thead>
          <tr>
            <th>When</th>
            <th>Identity</th>
            <th>Operation</th>
            <th>Error</th>
          </tr>
        </thead>
        <tbody>
          @for (op of failedOps(); track op.id) {
            <tr>
              <td>{{ op.createdAt | date: 'medium' }}</td>
              <td>
                <a [routerLink]="['/identities', op.identityId]">{{ op.identityId }}</a>
              </td>
              <td>{{ op.operation }}</td>
              <td class="error small">{{ op.errorMessage }}</td>
            </tr>
          }
        </tbody>
      </table>
    }
  `,
})
export class OverviewPage {
  protected readonly overview = httpResource<Overview>(() => '/api/overview');
  protected readonly identities = httpResource<Identity[]>(() => '/api/identities');
  protected readonly applications = httpResource<Application[]>(() => '/api/applications');
  private readonly failed = httpResource<Operation[]>(
    () => '/api/operations?status=failed&limit=5',
  );
  protected readonly failedOps = computed(() =>
    this.failed.hasValue() ? this.failed.value() : [],
  );

  protected readonly evaluation = httpResource<EvaluationResponse>(() => '/api/evaluation');
  protected readonly busy = signal(false);
  protected readonly message = signal('');
  protected readonly batch = signal<BatchProvisionResult | null>(null);
  private readonly api = inject(Api);
  private readonly appNames = computed(
    () =>
      new Map(
        (this.applications.hasValue() ? this.applications.value() : []).map((a) => [a.id, a.name]),
      ),
  );

  protected clientUrl(baseUrl: string, consoleUrl?: string): string {
    return clientPageUrl(baseUrl, consoleUrl);
  }

  protected appName(id: string): string {
    return this.appNames().get(id) ?? id;
  }

  protected countList(counts: BatchProvisionResult['counts']): [string, number][] {
    return Object.entries(counts).filter((e): e is [string, number] => !!e[1]);
  }

  protected async provisionAll(): Promise<void> {
    this.busy.set(true);
    this.message.set('');
    try {
      this.batch.set(await this.api.provisionAll());
    } catch (err) {
      this.message.set(describeError(err).message);
    } finally {
      this.busy.set(false);
      this.overview.reload();
      this.evaluation.reload();
      this.failed.reload();
    }
  }
}
