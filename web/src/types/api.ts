export type JobState = 'pending' | 'running' | 'completed' | 'failed' | 'cancelled' | 'unspecified';
export type TaskState = 'pending' | 'leased' | 'completed' | 'failed' | 'cancelled' | 'unspecified';
export type AttemptState = 'active' | 'completed' | 'failed' | 'expired' | 'revoked' | 'unspecified';
export type WorkerActivityState = 'busy' | 'idle' | 'expired' | 'unavailable';
export type ActivitySeverity = 'info' | 'warning' | 'error';
export type ActivitySource = 'authoritative' | 'derived';

export interface SessionStatus {
  authenticated: boolean;
  csrfToken?: string;
  expiresAt?: string;
}

export interface ControllerInfo {
  available: boolean;
  controllerEndpoint: string;
  buildVersion: string;
  protocolVersion: string;
  storeBackend: 'memory' | 'postgres' | string;
  schemaVersion: number;
  securityMode: 'mtls' | 'loopback' | string;
  negotiatedTlsVersion: string;
  callerPrincipal: string;
  callerRole: string;
  callerUri: string;
  authorizedScopes: string[];
  hasClientIdentity: boolean;
  hasObserverIdentity: boolean;
  serverTime: string | null;
  authorityEpoch: number;
  certNotBefore: string;
  certNotAfter: string;
}

export interface JobProgress {
  totalTasks: number;
  pendingTasks: number;
  leasedTasks: number;
  completedTasks: number;
  failedTasks: number;
  cancelledTasks: number;
  retryingTasks: number;
  totalAttempts: number;
}

export interface JobFailure {
  code: string;
  message: string;
}

export interface TaskFailure {
  code: string;
  message: string;
  retryable: boolean;
}

export interface JobSummary {
  jobId: string;
  requestId: string;
  workload: string;
  state: JobState;
  chunkSize: number;
  rangeStart?: number;
  rangeEnd?: number;
  primeCount?: number;
  failure?: JobFailure;
  createdAt: string | null;
  updatedAt: string | null;
  completedAt: string | null;
  progress: JobProgress;
}

export interface JobStateCounts {
  total: number;
  pending: number;
  running: number;
  completed: number;
  failed: number;
  cancelled: number;
}

export interface ListJobsResponse {
  jobs: JobSummary[];
  totalCount: number;
  nextOffset: number;
  hasMore: boolean;
  stateCounts: JobStateCounts;
}

export interface AttemptSummary {
  attemptId: string;
  attemptNumber: number;
  workerId: string;
  sessionId: string;
  slotId: string;
  principalId: string;
  state: AttemptState;
  createdAt: string | null;
  updatedAt: string | null;
  completedAt: string | null;
  leaseExpiresAt: string | null;
  hardDeadline: string | null;
  primeCount?: number;
  failure?: TaskFailure;
}

export interface TaskStatus {
  taskId: string;
  state: TaskState;
  attemptCount: number;
  currentAttemptId: string;
  workerId: string;
  sessionId: string;
  retryReadyAt: string | null;
  createdAt: string | null;
  completedAt: string | null;
  rangeStart?: number;
  rangeEnd?: number;
  primeCount?: number;
  lastFailure?: TaskFailure;
  attempts: AttemptSummary[];
}

export interface JobDetailsResponse {
  jobId: string;
  requestId: string;
  workload: string;
  ownerId: string;
  chunkSize: number;
  rangeStart?: number;
  rangeEnd?: number;
  primeCount?: number;
  failure?: JobFailure;
  state: JobState;
  createdAt: string | null;
  updatedAt: string | null;
  completedAt: string | null;
  tasksTruncated: boolean;
  nextTaskOffset: number;
  tasks: TaskStatus[];
  progress: JobProgress;
}

export interface SubmitJobInput {
  requestId: string;
  workload: 'count_primes_v1';
  rangeStart: number;
  rangeEnd: number;
  chunkSize: number;
}

export interface SubmitJobResponse {
  jobId: string;
  state: JobState;
  createdAt: string | null;
  deduplicated: boolean;
}

export interface WorkerSummary {
  workerId: string;
  principalId: string;
  principalUri: string;
  sessionId: string;
  status: 'active' | 'inactive' | 'revoked' | 'unspecified';
  activityState: WorkerActivityState;
  totalSlots: number;
  occupiedSlots: number;
  availableSlots: number;
  supportedWorkloads: string[];
  registeredAt: string | null;
  lastHeartbeatAt: string | null;
  activeJobIds: string[];
}

export interface WorkerSlotSummary {
  slotId: string;
  taskId: string;
  jobId: string;
  attemptId: string;
  leaseExpiresAt: string | null;
}

export interface ListWorkersResponse {
  workers: WorkerSummary[];
  totalCount: number;
  nextOffset: number;
  hasMore: boolean;
}

export interface GetWorkerResponse {
  worker: WorkerSummary;
  slots: WorkerSlotSummary[];
}

export interface ClusterSummary {
  totalWorkers: number;
  activeWorkers: number;
  idleWorkers: number;
  busyWorkers: number;
  expiredWorkers: number;
  unavailableWorkers: number;
  totalSlots: number;
  occupiedSlots: number;
  availableSlots: number;
  storeBackend: string;
  schemaVersion: number;
  authorityEpoch: number;
  serverTime: string | null;
}

export interface ActivityEvent {
  eventId: string;
  eventType: string;
  severity: ActivitySeverity;
  source: ActivitySource;
  timestamp: string | null;
  jobId: string;
  taskId: string;
  attemptId: string;
  workerId: string;
  sessionId: string;
  summary: string;
  detail: string;
}

export interface ListActivityResponse {
  events: ActivityEvent[];
  totalCount: number;
  nextOffset: number;
  hasMore: boolean;
}
