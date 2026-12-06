import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { firstValueFrom } from 'rxjs';
import { ApiError, Identity, IdentityInput, Operation, Policy, ProvisionResult } from './models';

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

  updatePolicy(p: Policy): Promise<Policy> {
    const { name, enabled, department, employmentStatus, roleId } = p;
    return firstValueFrom(
      this.http.put<Policy>(`/api/policies/${enc(p.id)}`, {
        name,
        enabled,
        department,
        employmentStatus,
        roleId,
      }),
    );
  }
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

/** The simulated client's own page, derived from its SCIM base URL. */
export function clientPageUrl(baseUrl: string): string {
  try {
    return new URL(baseUrl).origin + '/';
  } catch {
    return baseUrl;
  }
}
