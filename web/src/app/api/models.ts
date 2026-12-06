// Types mirroring the platform JSON API (internal/httpapi).

export type EmploymentStatus = 'active' | 'inactive' | 'terminated';
export type IdentityKind = 'human' | 'service' | 'agent';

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
  kind: IdentityKind;
  ownerId?: string;
  createdAt: string;
  updatedAt: string;
}

export type IdentityInput = Pick<
  Identity,
  'givenName' | 'familyName' | 'email' | 'department' | 'jobTitle' | 'employmentStatus' | 'kind'
> & { userName?: string; externalId?: string; ownerId?: string };

export interface Application {
  id: string;
  name: string;
  type: string;
  baseUrl: string;
  consoleUrl?: string;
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
  kind: IdentityKind | '';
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
export type OpStatus = 'pending' | 'succeeded' | 'failed' | 'superseded' | 'blocked';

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

export interface SoDRule {
  id: string;
  name: string;
  applicationId: string;
  entitlementA: string;
  entitlementB: string;
  description: string;
}

export interface Violation {
  ruleId: string;
  ruleName: string;
  applicationId: string;
  entitlements: [string, string];
}

export interface AppAccess {
  application: Application;
  desired: Desired | null;
  actual: TargetAccount | null;
  actualError?: string;
  record: ProvisionedAccount | null;
  violations: Violation[];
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

export type PendingAction = 'create' | 'update' | 'deactivate';

export interface PendingChange {
  applicationId: string;
  action: PendingAction;
  desired: string[];
  recorded: string[];
}

export interface IdentityEvaluation {
  identityId: string;
  name: string;
  roles: string[];
  pending: PendingChange[];
  violations: Violation[];
}

export interface EvaluationResponse {
  evaluation: {
    identities: number;
    inSync: number;
    violations: number;
    needsChange: IdentityEvaluation[];
  };
  evaluatedAt: string;
  durationMicros: number;
}

export interface BatchProvisionResult {
  identities: number;
  counts: Partial<Record<OpType, number>>;
  failed: number;
  results: ProvisionResult[];
}

export interface AccessChange {
  applicationId: string;
  gained: string[];
  lost: string[];
  accessGranted: boolean;
  accessRemoved: boolean;
}

export interface Impact {
  identityId: string;
  name: string;
  rolesBefore: string[];
  rolesAfter: string[];
  changes: AccessChange[];
  newViolations: Violation[];
}

export interface Simulation {
  identities: number;
  affected: Impact[];
  gains: number;
  losses: number;
  newViolations: number;
}

export type PolicyInput = Pick<
  Policy,
  'name' | 'enabled' | 'department' | 'employmentStatus' | 'kind' | 'roleId'
> & {
  id?: string;
};

export interface ApiError {
  error: string;
  fields?: Record<string, string>;
}

export interface OutboxEvent {
  seq: number;
  type: 'identity.changed' | 'catalog.changed';
  identityId?: string;
  status: 'pending' | 'processing' | 'done' | 'dead';
  attempts: number;
  nextAttemptAt: string;
  lastError?: string;
  createdAt: string;
  processedAt?: string;
}

export interface OutboxResponse {
  autoProvision: boolean;
  counts: Record<OutboxEvent['status'], number>;
  events: OutboxEvent[];
}
