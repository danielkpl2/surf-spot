import { httpResource } from '@angular/common/http';
import { DatePipe } from '@angular/common';
import { Component, input } from '@angular/core';
import { clientPageUrl } from '../api/api';
import { Application, ConnectionStatus } from '../api/models';

@Component({
  selector: 'app-connection-status',
  imports: [DatePipe],
  template: `
    @if (status.hasValue()) {
      @let s = status.value();
      <span class="badge" [class]="s.ok ? 'succeeded' : 'failed'">{{
        s.ok ? 'connected' : 'unreachable'
      }}</span>
      @if (s.error) {
        <div class="error small">{{ s.error }}</div>
      }
      <div class="small muted">checked {{ s.checkedAt | date: 'HH:mm:ss' }}</div>
    } @else if (status.isLoading()) {
      <span class="muted">checking…</span>
    }
    <button class="small" (click)="status.reload()">Check</button>
  `,
})
export class ConnectionStatusBadge {
  readonly appId = input.required<string>();
  protected readonly status = httpResource<ConnectionStatus>(
    () => `/api/applications/${encodeURIComponent(this.appId())}/status`,
  );
}

@Component({
  selector: 'app-applications-page',
  imports: [ConnectionStatusBadge],
  template: `
    <h1>Applications</h1>
    <p class="muted">
      Connected target systems. Each owns its own accounts; SurfSpot changes them only through the
      application's SCIM 2.0 API.
    </p>
    @if (applications.hasValue()) {
      <table>
        <thead>
          <tr>
            <th>Name</th>
            <th>Type</th>
            <th>SCIM base URL</th>
            <th>Enabled</th>
            <th>Connection</th>
            <th>Client view</th>
          </tr>
        </thead>
        <tbody>
          @for (a of applications.value(); track a.id) {
            <tr>
              <td>{{ a.name }}</td>
              <td>{{ a.type }}</td>
              <td>
                <code>{{ a.baseUrl }}</code>
              </td>
              <td>{{ a.enabled ? 'yes' : 'no' }}</td>
              <td><app-connection-status [appId]="a.id" /></td>
              <td>
                <a [href]="clientUrl(a.baseUrl, a.consoleUrl)" target="_blank" rel="noopener"
                  >open client page ↗</a
                >
              </td>
            </tr>
          }
        </tbody>
      </table>
    }
  `,
})
export class ApplicationsPage {
  protected readonly applications = httpResource<Application[]>(() => '/api/applications');

  protected clientUrl(baseUrl: string, consoleUrl?: string): string {
    return clientPageUrl(baseUrl, consoleUrl);
  }
}
