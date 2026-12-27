import type {
  ClusterSummary,
  ControllerInfo,
  GetWorkerResponse,
  JobDetailsResponse,
  ListActivityResponse,
  ListJobsResponse,
  ListWorkersResponse,
  SessionStatus,
  SubmitJobInput,
  SubmitJobResponse,
} from '../types/api';

export class GatewayError extends Error {
  readonly status: number;

  constructor(status: number, message: string) {
    super(message);
    this.name = 'GatewayError';
    this.status = status;
  }
}

let csrfTokenMemory = '';
let unauthorizedListener: (() => void) | null = null;

export function setCsrfToken(token: string): void {
  csrfTokenMemory = token;
}

export function clearCsrfToken(): void {
  csrfTokenMemory = '';
}

export function onUnauthorized(listener: (() => void) | null): void {
  unauthorizedListener = listener;
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers);
  if (init.body && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }
  const method = (init.method ?? 'GET').toUpperCase();
  if (method !== 'GET' && method !== 'HEAD' && csrfTokenMemory) {
    headers.set('X-CSRF-Token', csrfTokenMemory);
  }

  const res = await fetch(path, {
    ...init,
    headers,
    credentials: 'same-origin',
  });

  if (!res.ok) {
    let msg = `Request failed (${res.status})`;
    try {
      const body = (await res.json()) as { error?: string };
      if (body.error) {
        msg = body.error;
      }
    } catch {
      // ignore non-JSON error body
    }
    if (res.status === 401 && !path.startsWith('/api/auth/')) {
      unauthorizedListener?.();
    }
    throw new GatewayError(res.status, msg);
  }

  return (await res.json()) as T;
}

export const api = {
  getSessionStatus: () => request<SessionStatus>('/api/auth/session'),

  bootstrapSession: (token: string) =>
    request<SessionStatus>('/api/auth/bootstrap', {
      method: 'POST',
      body: JSON.stringify({ token }),
    }),

  logout: () =>
    request<{ ok: boolean }>('/api/auth/logout', {
      method: 'POST',
    }),

  getControllerInfo: (signal?: AbortSignal) =>
    request<ControllerInfo>('/api/v1/controller-info', { signal }),

  listJobs: (
    params: { search?: string; state?: string; pageSize?: number; offset?: number },
    signal?: AbortSignal,
  ) => {
    const qs = new URLSearchParams();
    if (params.search) qs.set('search', params.search);
    if (params.state && params.state !== 'all') qs.set('state', params.state);
    if (params.pageSize !== undefined) qs.set('pageSize', String(params.pageSize));
    if (params.offset !== undefined) qs.set('offset', String(params.offset));
    return request<ListJobsResponse>(`/api/v1/jobs?${qs.toString()}`, { signal });
  },

  submitJob: (input: SubmitJobInput) =>
    request<SubmitJobResponse>('/api/v1/jobs', {
      method: 'POST',
      body: JSON.stringify(input),
    }),

  getJob: (jobId: string, params?: { taskOffset?: number; maxTasks?: number }, signal?: AbortSignal) => {
    const qs = new URLSearchParams();
    if (params?.taskOffset !== undefined) qs.set('taskOffset', String(params.taskOffset));
    if (params?.maxTasks !== undefined) qs.set('maxTasks', String(params.maxTasks));
    return request<JobDetailsResponse>(`/api/v1/jobs/${encodeURIComponent(jobId)}?${qs.toString()}`, {
      signal,
    });
  },

  cancelJob: (jobId: string, reason = 'Cancelled via dashboard') =>
    request<{ jobId: string; state: string; cancelledAt: string | null }>(
      `/api/v1/jobs/${encodeURIComponent(jobId)}/cancel`,
      {
        method: 'POST',
        body: JSON.stringify({ reason }),
      },
    ),

  listClientActivity: (
    params: { search?: string; severity?: string; eventType?: string; since?: string; pageSize?: number; offset?: number },
    signal?: AbortSignal,
  ) => {
    const qs = new URLSearchParams();
    if (params.search) qs.set('search', params.search);
    if (params.severity && params.severity !== 'all') qs.set('severity', params.severity);
    if (params.eventType) qs.set('eventType', params.eventType);
    if (params.since) qs.set('since', params.since);
    if (params.pageSize !== undefined) qs.set('pageSize', String(params.pageSize));
    if (params.offset !== undefined) qs.set('offset', String(params.offset));
    return request<ListActivityResponse>(`/api/v1/activity/client?${qs.toString()}`, { signal });
  },

  getClusterSummary: (signal?: AbortSignal) =>
    request<ClusterSummary>('/api/v1/cluster/summary', { signal }),

  listWorkers: (
    params: { search?: string; activity?: string; pageSize?: number; offset?: number },
    signal?: AbortSignal,
  ) => {
    const qs = new URLSearchParams();
    if (params.search) qs.set('search', params.search);
    if (params.activity && params.activity !== 'all') qs.set('activity', params.activity);
    if (params.pageSize !== undefined) qs.set('pageSize', String(params.pageSize));
    if (params.offset !== undefined) qs.set('offset', String(params.offset));
    return request<ListWorkersResponse>(`/api/v1/workers?${qs.toString()}`, { signal });
  },

  getWorker: (workerId: string, principalId?: string, signal?: AbortSignal) => {
    const qs = new URLSearchParams();
    if (principalId) qs.set('principalId', principalId);
    return request<GetWorkerResponse>(`/api/v1/workers/${encodeURIComponent(workerId)}?${qs.toString()}`, {
      signal,
    });
  },

  listClusterActivity: (
    params: { search?: string; severity?: string; eventType?: string; since?: string; pageSize?: number; offset?: number },
    signal?: AbortSignal,
  ) => {
    const qs = new URLSearchParams();
    if (params.search) qs.set('search', params.search);
    if (params.severity && params.severity !== 'all') qs.set('severity', params.severity);
    if (params.eventType) qs.set('eventType', params.eventType);
    if (params.since) qs.set('since', params.since);
    if (params.pageSize !== undefined) qs.set('pageSize', String(params.pageSize));
    if (params.offset !== undefined) qs.set('offset', String(params.offset));
    return request<ListActivityResponse>(`/api/v1/activity/cluster?${qs.toString()}`, { signal });
  },
};
