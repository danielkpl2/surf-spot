import { httpResource } from '@angular/common/http';
import { Component, inject, signal } from '@angular/core';
import { Router, RouterLink } from '@angular/router';
import { Identity } from '../api/models';
import { IdentityForm } from './identity-form';

@Component({
  selector: 'app-identities-page',
  imports: [RouterLink, IdentityForm],
  template: `
    <div class="page-head">
      <h1>Identities</h1>
      @if (!creating()) {
        <button class="primary" (click)="creating.set(true)">New identity</button>
      }
    </div>
    @if (creating()) {
      <app-identity-form (saved)="created($event)" (cancelled)="creating.set(false)" />
    }
    @if (identities.error()) {
      <p class="error">Could not load identities.</p>
    } @else if (identities.hasValue()) {
      <table>
        <thead>
          <tr>
            <th>Name</th>
            <th>Email</th>
            <th>Department</th>
            <th>Job title</th>
            <th>Kind</th>
            <th>Status</th>
          </tr>
        </thead>
        <tbody>
          @for (i of identities.value(); track i.id) {
            <tr>
              <td>
                <a [routerLink]="['/identities', i.id]">{{ i.givenName }} {{ i.familyName }}</a>
              </td>
              <td>{{ i.email }}</td>
              <td>{{ i.department }}</td>
              <td>{{ i.jobTitle }}</td>
              <td>
                <span class="badge" [class]="'kind-' + i.kind">{{ i.kind }}</span>
                @if (i.ownerId) {
                  <span class="small muted">owned by {{ name(i.ownerId) }}</span>
                }
              </td>
              <td>
                <span class="badge" [class]="i.employmentStatus">{{ i.employmentStatus }}</span>
              </td>
            </tr>
          } @empty {
            <tr>
              <td colspan="6">No identities.</td>
            </tr>
          }
        </tbody>
      </table>
    } @else {
      <p>Loading…</p>
    }
  `,
})
export class IdentitiesPage {
  private readonly router = inject(Router);
  protected readonly creating = signal(false);
  protected readonly identities = httpResource<Identity[]>(() => '/api/identities');

  protected name(id: string): string {
    const all = this.identities.hasValue() ? this.identities.value() : [];
    const i = all.find((x) => x.id === id);
    return i ? `${i.givenName} ${i.familyName}` : id;
  }

  protected created(i: Identity): void {
    this.router.navigate(['/identities', i.id]);
  }
}
