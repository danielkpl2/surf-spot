// Types mirroring the platform JSON API (internal/httpapi).

export type EmploymentStatus = 'active' | 'inactive' | 'terminated';

export interface Identity {
  id: string;
  externalId?: string;
  userName: string;
  givenName: string;
  familyName: string;
  email: string;
  department: string;
  jobTitle: string;
  employmentStatus: EmploymentStatus;
  createdAt: string;
  updatedAt: string;
}

export type IdentityInput = Pick<
  Identity,
  'givenName' | 'familyName' | 'email' | 'department' | 'jobTitle' | 'employmentStatus'
> & { userName?: string; externalId?: string };

export interface Application {
  id: string;
  name: string;
  type: string;
  baseUrl: string;
  enabled: boolean;
  createdAt: string;
  updatedAt: string;
}

export interface ConnectionStatus {
  ok: boolean;
  error?: string;
  checkedAt: string;
}

export interface Grant {
  roleId: string;
  applicationId: string;
  entitlement: string;
}

export interface Role {
  id: string;
  name: string;
  description: string;
  grants: Grant[];
}

export interface Policy {
  id: string;
  name: string;
  enabled: boolean;
  department: string;
  employmentStatus: EmploymentStatus | '';
  roleId: string;
  createdAt: string;
  updatedAt: string;
}

export interface Desired {
  applicationId: string;
  roles: string[];
  entitlements: string[];
}

export interface TargetAccount {
  targetId: string;
  externalId: string;
  userName: string;
  givenName: string;
  familyName: string;
  email: string;
  title: string;
  active: boolean;
  entitlements: string[] | null;
}

export interface ProvisionedAccount {
  id: string;
  identityId: string;
  applicationId: string;
  targetAccountId: string;
  targetUserName: string;
  active: boolean;
  entitlements: string[];
  lastSyncedAt: string;
}

export type OpType = 'reconcile' | 'create' | 'update' | 'deactivate' | 'noop';
export type OpStatus = 'pending' | 'succeeded' | 'failed' | 'superseded';

export interface Operation {
  id: string;
  identityId: string;
  applicationId: string;
  operation: OpType;
  status: OpStatus;
  attemptCount: number;
  retryOf?: string;
  requestSummary: unknown;
  errorMessage?: string;
  createdAt: string;
  completedAt?: string;
}

export interface ProvisionResult {
  identityId: string;
  roles: string[];
  operations: Operation[];
}

export interface AppAccess {
  application: Application;
  desired: Desired | null;
  actual: TargetAccount | null;
  actualError?: string;
  record: ProvisionedAccount | null;
  pendingAction?: OpType;
  inSync: boolean;
}

export interface AccessView {
  identity: Identity;
  roles: string[];
  applications: AppAccess[];
}

export interface AuditEvent {
  id: string;
  actor: string;
  action: string;
  entityType: string;
  entityId: string;
  details: unknown;
  createdAt: string;
}

export interface Overview {
  identities: number;
  activeIdentities: number;
  activeAccounts: number;
  failedOperations: number;
}

export interface ApiError {
  error: string;
  fields?: Record<string, string>;
}
