import { Routes } from '@angular/router';

export const routes: Routes = [
  {
    path: '',
    title: 'Overview · SurfSpot',
    loadComponent: () => import('./pages/overview').then((m) => m.OverviewPage),
  },
  {
    path: 'identities',
    title: 'Identities · SurfSpot',
    loadComponent: () => import('./pages/identities').then((m) => m.IdentitiesPage),
  },
  {
    path: 'identities/:id',
    title: 'Identity · SurfSpot',
    loadComponent: () => import('./pages/identity-detail').then((m) => m.IdentityDetailPage),
  },
  {
    path: 'policies',
    title: 'Roles & policies · SurfSpot',
    loadComponent: () => import('./pages/policies').then((m) => m.PoliciesPage),
  },
  {
    path: 'applications',
    title: 'Applications · SurfSpot',
    loadComponent: () => import('./pages/applications').then((m) => m.ApplicationsPage),
  },
  {
    path: 'operations',
    title: 'Operations · SurfSpot',
    loadComponent: () => import('./pages/operations').then((m) => m.OperationsPage),
  },
  {
    path: 'audit',
    title: 'Audit · SurfSpot',
    loadComponent: () => import('./pages/audit').then((m) => m.AuditPage),
  },
  { path: '**', redirectTo: '' },
];
