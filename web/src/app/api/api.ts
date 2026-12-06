import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { firstValueFrom } from 'rxjs';
import {
  ApiError,
  BatchProvisionResult,
  Identity,
  IdentityInput,
  Operation,
  Policy,
  PolicyInput,
  ProvisionResult,
  Simulation,
} from './models';

/** Mutating calls. Reads use httpResource directly in components. */
@Injectable({ providedIn: 'root' })
export class Api {
  private readonly http = inject(HttpClient);

  createIdentity(input: IdentityInput): Promise<Identity> {
    return firstValueFrom(this.http.post<Identity>('/api/identities', input));
  }

  updateIdentity(id: string, input: IdentityInput): Promise<Identity> {
    return firstValueFrom(this.http.put<Identity>(`/api/identities/${enc(id)}`, input));
  }

  provision(id: string): Promise<ProvisionResult> {
    return firstValueFrom(
      this.http.post<ProvisionResult>(`/api/identities/${enc(id)}/provision`, null),
    );
  }

  retry(operationId: string): Promise<Operation> {
    return firstValueFrom(
      this.http.post<Operation>(`/api/operations/${enc(operationId)}/retry`, null),
    );
  }

  updatePolicy(p: PolicyInput & { id: string }): Promise<Policy> {
    return firstValueFrom(this.http.put<Policy>(`/api/policies/${enc(p.id)}`, policyBody(p)));
  }

  createPolicy(p: PolicyInput): Promise<Policy> {
    return firstValueFrom(this.http.post<Policy>('/api/policies', policyBody(p)));
  }

  /** What-if: impact of creating (no id) or replacing (id) a policy. Saves nothing. */
  simulatePolicy(p: PolicyInput): Promise<{ policy: Policy; simulation: Simulation }> {
    return firstValueFrom(
      this.http.post<{ policy: Policy; simulation: Simulation }>('/api/policies/simulate', {
        id: p.id,
        ...policyBody(p),
      }),
    );
  }

  provisionAll(): Promise<BatchProvisionResult> {
    return firstValueFrom(this.http.post<BatchProvisionResult>('/api/provision', null));
  }
}

function policyBody(p: PolicyInput): Omit<PolicyInput, 'id'> {
  const { name, enabled, department, employmentStatus, kind, roleId } = p;
  return { name, enabled, department, employmentStatus, kind, roleId };
}

const enc = encodeURIComponent;

/** Extracts a readable message (and field errors) from an API failure. */
export function describeError(err: unknown): { message: string; fields: Record<string, string> } {
  if (err instanceof HttpErrorResponse) {
    const body = err.error as Partial<ApiError> | null;
    if (body && typeof body === 'object' && body.error) {
      return { message: body.error, fields: body.fields ?? {} };
    }
    if (err.status === 0) {
      return { message: 'Cannot reach the SurfSpot API. Is the platform running?', fields: {} };
    }
    return { message: `${err.status} ${err.statusText}`, fields: {} };
  }
  return { message: err instanceof Error ? err.message : String(err), fields: {} };
}

/** The application's own page: its console URL, else the origin of its SCIM base URL. */
export function clientPageUrl(baseUrl: string, consoleUrl?: string): string {
  if (consoleUrl) {
    return consoleUrl;
  }
  try {
    return new URL(baseUrl).origin + '/';
  } catch {
    return baseUrl;
  }
}
