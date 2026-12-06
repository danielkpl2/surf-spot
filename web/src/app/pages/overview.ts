import { httpResource } from '@angular/common/http';
import { DatePipe } from '@angular/common';
import { Component, computed } from '@angular/core';
import { RouterLink } from '@angular/router';
import { clientPageUrl } from '../api/api';
import { Application, Identity, Operation, Overview } from '../api/models';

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
            <a [href]="clientUrl(a.baseUrl)" target="_blank" rel="noopener"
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

  protected clientUrl(baseUrl: string): string {
    return clientPageUrl(baseUrl);
  }
}
