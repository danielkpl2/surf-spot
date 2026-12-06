import { Component } from '@angular/core';
import { RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';

@Component({
  selector: 'app-root',
  imports: [RouterOutlet, RouterLink, RouterLinkActive],
  template: `
    <header class="topbar">
      <a routerLink="/" class="brand">SurfSpot <span>identity governance</span></a>
      <nav>
        <a routerLink="/" routerLinkActive="active" [routerLinkActiveOptions]="{ exact: true }"
          >Overview</a
        >
        <a routerLink="/identities" routerLinkActive="active">Identities</a>
        <a routerLink="/policies" routerLinkActive="active">Roles &amp; policies</a>
        <a routerLink="/applications" routerLinkActive="active">Applications</a>
        <a routerLink="/operations" routerLinkActive="active">Operations</a>
        <a routerLink="/audit" routerLinkActive="active">Audit</a>
      </nav>
    </header>
    <main>
      <router-outlet />
    </main>
  `,
})
export class App {}
