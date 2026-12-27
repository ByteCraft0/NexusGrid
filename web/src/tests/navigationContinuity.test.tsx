import '@testing-library/jest-dom/vitest';
import React, { Suspense } from 'react';
import { describe, it, expect, beforeEach, vi, afterEach } from 'vitest';
import { render, screen, fireEvent, waitFor, act } from '@testing-library/react';
import { MemoryRouter, Route, Routes, useNavigate } from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { LayoutGroup } from 'motion/react';
import { ThemeProvider } from '../app/ThemeContext';
import { AuthProvider } from '../app/AuthContext';
import { NavigationLoadingProvider } from '../app/NavigationLoadingContext';
import { ToastProvider } from '../components/Overlay';
import { DashboardLayout } from '../layouts/DashboardLayout';
import { LandingPage } from '../pages/LandingPage';
import { OverviewPage } from '../pages/OverviewPage';
import { JobsPage } from '../pages/JobsPage';
import { WorkersPage } from '../pages/WorkersPage';
import { NexusGridLoader } from '../components/NexusGridLoader';
import { api } from '../api/client';
import type { ControllerInfo, ListJobsResponse, ListWorkersResponse, ListActivityResponse, ClusterSummary } from '../types/api';

if (typeof globalThis.IntersectionObserver === 'undefined') {
  globalThis.IntersectionObserver = class IntersectionObserver {
    observe() {}
    unobserve() {}
    disconnect() {}
    takeRecords() { return []; }
    root = null;
    rootMargin = '';
    thresholds = [];
  } as unknown as typeof IntersectionObserver;
}

if (typeof globalThis.ResizeObserver === 'undefined') {
  globalThis.ResizeObserver = class ResizeObserver {
    observe() {}
    unobserve() {}
    disconnect() {}
  } as unknown as typeof ResizeObserver;
}

if (typeof window !== 'undefined' && typeof window.matchMedia !== 'function') {
  window.matchMedia = ((query: string) => ({
    matches: false,
    media: query,
    onchange: null,
    addListener: () => {},
    removeListener: () => {},
    addEventListener: () => {},
    removeEventListener: () => {},
    dispatchEvent: () => false,
  })) as typeof window.matchMedia;
}

const mockControllerInfo: ControllerInfo = {
  available: true,
  controllerEndpoint: '127.0.0.1:9090',
  securityMode: 'mtls',
  negotiatedTlsVersion: 'TLS 1.3',
  callerPrincipal: 'client-01',
  callerRole: 'client',
  callerUri: 'nexusgrid://client/client-01',
  hasClientIdentity: true,
  hasObserverIdentity: true,
  authorizedScopes: ['jobs:read', 'jobs:write', 'workers:read'],
  buildVersion: 'v1.0.0',
  protocolVersion: 'nexus.v1',
  storeBackend: 'postgres',
  schemaVersion: 3,
  serverTime: '2026-12-27T10:00:00Z',
  authorityEpoch: 1,
  certNotBefore: '2026-01-01T00:00:00Z',
  certNotAfter: '2027-01-01T00:00:00Z',
};

const mockJobs: ListJobsResponse = {
  jobs: [
    {
      jobId: 'job_0001',
      requestId: 'req_0001',
      workload: 'count_primes_v1',
      state: 'completed',
      chunkSize: 25000,
      rangeStart: 1,
      rangeEnd: 100000,
      primeCount: 9592,
      createdAt: '2026-12-27T10:00:00Z',
      updatedAt: '2026-12-27T10:00:05Z',
      completedAt: '2026-12-27T10:00:05Z',
      progress: {
        totalTasks: 4,
        completedTasks: 4,
        leasedTasks: 0,
        pendingTasks: 0,
        failedTasks: 0,
        cancelledTasks: 0,
        retryingTasks: 0,
        totalAttempts: 4,
      },
    },
  ],
  totalCount: 1,
  nextOffset: 1,
  hasMore: false,
  stateCounts: { total: 1, pending: 0, running: 0, completed: 1, failed: 0, cancelled: 0 },
};

const mockWorkers: ListWorkersResponse = {
  workers: [
    {
      workerId: 'worker-01',
      principalId: 'worker-01',
      principalUri: 'nexusgrid://worker/worker-01',
      sessionId: 'sess-01',
      status: 'active',
      activityState: 'idle',
      totalSlots: 4,
      occupiedSlots: 0,
      availableSlots: 4,
      supportedWorkloads: ['count_primes_v1'],
      registeredAt: '2026-12-27T09:00:00Z',
      lastHeartbeatAt: '2026-12-27T10:00:00Z',
      activeJobIds: [],
    },
  ],
  totalCount: 1,
  nextOffset: 1,
  hasMore: false,
};

const mockActivity: ListActivityResponse = {
  events: [],
  totalCount: 0,
  nextOffset: 0,
  hasMore: false,
};

const mockCluster: ClusterSummary = {
  totalWorkers: 1,
  activeWorkers: 1,
  busyWorkers: 0,
  idleWorkers: 1,
  expiredWorkers: 0,
  unavailableWorkers: 0,
  totalSlots: 4,
  occupiedSlots: 0,
  availableSlots: 4,
  storeBackend: 'postgres',
  schemaVersion: 3,
  authorityEpoch: 1,
  serverTime: '2026-12-27T10:00:00Z',
};

function renderDashboardApp(initialEntries: string[] = ['/app/jobs'], qc?: QueryClient) {
  const client = qc ?? new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <ThemeProvider>
        <AuthProvider>
          <NavigationLoadingProvider>
            <ToastProvider>
              <MemoryRouter initialEntries={initialEntries}>
                <LayoutGroup>
                  <Routes>
                    <Route path="/" element={<LandingPage />} />
                    <Route path="/app" element={<DashboardLayout />}>
                      <Route index element={<OverviewPage />} />
                      <Route path="jobs" element={<JobsPage />} />
                      <Route path="workers" element={<WorkersPage />} />
                    </Route>
                  </Routes>
                </LayoutGroup>
              </MemoryRouter>
            </ToastProvider>
          </NavigationLoadingProvider>
        </AuthProvider>
      </ThemeProvider>
    </QueryClientProvider>,
  );
}

describe('Navigation Continuity, Loading & Home Session Preservation', () => {
  beforeEach(() => {
    localStorage.clear();
    vi.spyOn(api, 'getSessionStatus').mockResolvedValue({
      authenticated: true,
      csrfToken: 'csrf-test-token',
      expiresAt: '2026-12-28T00:00:00Z',
    });
    vi.spyOn(api, 'getControllerInfo').mockResolvedValue(mockControllerInfo);
    vi.spyOn(api, 'listJobs').mockResolvedValue(mockJobs);
    vi.spyOn(api, 'listWorkers').mockResolvedValue(mockWorkers);
    vi.spyOn(api, 'listClientActivity').mockResolvedValue(mockActivity);
    vi.spyOn(api, 'getClusterSummary').mockResolvedValue(mockCluster);
    vi.spyOn(api, 'getJob').mockResolvedValue({
      ...mockJobs.jobs[0]!,
      ownerId: 'client-01',
      tasksTruncated: false,
      nextTaskOffset: 0,
      tasks: [],
    });
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('navigates from Jobs to Workers and Workers to Overview smoothly with persistent sidebar', async () => {
    renderDashboardApp(['/app/jobs']);
    await screen.findAllByText(/job_0001/i);

    const sidebar = screen.getByRole('complementary', { name: 'Sidebar' });
    fireEvent.click(screen.getByRole('link', { name: /Workers/i }));

    await waitFor(() => {
      expect(screen.getByTestId('route-transition-stage')).toHaveAttribute('data-route-key', '/app/workers');
    });
    await screen.findAllByText(/worker-01/i);
    expect(sidebar).toBeInTheDocument();

    fireEvent.click(screen.getByRole('link', { name: /^Overview$/i }));
    await waitFor(() => {
      expect(screen.getByTestId('route-transition-stage')).toHaveAttribute('data-route-key', '/app');
    });
    await screen.findByText(/Submitted Jobs/i);
  });

  it('displays branded loader during lazy-loaded route pending beyond threshold', async () => {
    let resolveLazy!: (m: { default: React.ComponentType }) => void;
    const LazyStub = React.lazy(
      () => new Promise<{ default: React.ComponentType }>((res) => { resolveLazy = res; }),
    );

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={qc}>
        <ThemeProvider>
          <AuthProvider>
            <NavigationLoadingProvider>
              <ToastProvider>
                <MemoryRouter initialEntries={['/app/lazy']}>
                  <Routes>
                    <Route path="/app" element={<DashboardLayout />}>
                      <Route
                        path="lazy"
                        element={
                          <Suspense fallback={<NexusGridLoader label="Opening Jobs" />}>
                            <LazyStub />
                          </Suspense>
                        }
                      />
                    </Route>
                  </Routes>
                </MemoryRouter>
              </ToastProvider>
            </NavigationLoadingProvider>
          </AuthProvider>
        </ThemeProvider>
      </QueryClientProvider>,
    );

    await screen.findByTestId('nexusgrid-loader');
    expect(screen.getByText('Opening Jobs')).toBeInTheDocument();

    act(() => {
      resolveLazy({ default: () => <div>Lazy Route Resolved</div> });
    });

    await screen.findByText('Lazy Route Resolved');
  });

  it('shows layout-aware skeleton while data is pending and transitions cleanly when resolved', async () => {
    let resolveWorkers!: (v: ListWorkersResponse) => void;
    vi.spyOn(api, 'listWorkers').mockImplementation(
      () => new Promise<ListWorkersResponse>((res) => { resolveWorkers = res; }),
    );

    renderDashboardApp(['/app/workers']);
    await screen.findByTestId('skeleton-workers');

    act(() => {
      resolveWorkers(mockWorkers);
    });

    await screen.findAllByText(/worker-01/i);
    expect(screen.queryByTestId('skeleton-workers')).not.toBeInTheDocument();
  });

  it('renders cached data immediately on revisit without blocking loader', async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: 60000 } } });
    renderDashboardApp(['/app/jobs'], qc);
    await screen.findAllByText(/job_0001/i);

    fireEvent.click(screen.getByRole('link', { name: /Workers/i }));
    await screen.findAllByText(/worker-01/i);

    fireEvent.click(screen.getByRole('link', { name: /^Jobs$/i }));
    await waitFor(() => {
      expect(screen.getByTestId('route-transition-stage')).toHaveAttribute('data-route-key', '/app/jobs');
    });
    expect(screen.queryByTestId('skeleton-jobs')).not.toBeInTheDocument();
    expect(screen.getAllByText(/job_0001/i).length).toBeGreaterThan(0);
  });

  it('handles rapid repeated navigation without duplicate stages or stuck states', async () => {
    renderDashboardApp(['/app/jobs']);
    await screen.findAllByText(/job_0001/i);

    fireEvent.click(screen.getByRole('link', { name: /Workers/i }));
    fireEvent.click(screen.getByRole('link', { name: /^Overview$/i }));
    fireEvent.click(screen.getByRole('link', { name: /^Jobs$/i }));

    await waitFor(() => {
      const stages = screen.getAllByTestId('route-transition-stage');
      expect(stages[stages.length - 1]).toHaveAttribute('data-route-key', '/app/jobs');
    });
    await screen.findAllByText(/job_0001/i);
  });

  it('supports browser back and forward navigation', async () => {
    const HistoryDriver: React.FC = () => {
      const navigate = useNavigate();
      return (
        <div>
          <button type="button" onClick={() => navigate(-1)}>Go Back</button>
          <button type="button" onClick={() => navigate(1)}>Go Forward</button>
        </div>
      );
    };

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={qc}>
        <ThemeProvider>
          <AuthProvider>
            <NavigationLoadingProvider>
              <ToastProvider>
                <MemoryRouter initialEntries={['/app/jobs', '/app/workers']} initialIndex={1}>
                  <HistoryDriver />
                  <Routes>
                    <Route path="/app" element={<DashboardLayout />}>
                      <Route index element={<OverviewPage />} />
                      <Route path="jobs" element={<JobsPage />} />
                      <Route path="workers" element={<WorkersPage />} />
                    </Route>
                  </Routes>
                </MemoryRouter>
              </ToastProvider>
            </NavigationLoadingProvider>
          </AuthProvider>
        </ThemeProvider>
      </QueryClientProvider>,
    );

    await screen.findAllByText(/worker-01/i);
    fireEvent.click(screen.getByRole('button', { name: 'Go Back' }));
    await waitFor(() => {
      expect(screen.getByTestId('route-transition-stage')).toHaveAttribute('data-route-key', '/app/jobs');
    });

    fireEvent.click(screen.getByRole('button', { name: 'Go Forward' }));
    await waitFor(() => {
      expect(screen.getByTestId('route-transition-stage')).toHaveAttribute('data-route-key', '/app/workers');
    });
  });

  it('respects reduced-motion preference during navigation', async () => {
    localStorage.setItem('nexusgrid_reduced_motion', 'true');
    renderDashboardApp(['/app/jobs']);
    await screen.findAllByText(/job_0001/i);

    expect(document.documentElement.getAttribute('data-reduced-motion')).toBe('true');
    fireEvent.click(screen.getByRole('link', { name: /Workers/i }));
    await waitFor(() => {
      expect(screen.getByTestId('route-transition-stage')).toHaveAttribute('data-route-key', '/app/workers');
    });
    expect(screen.getByTestId('dashboard-background')).toHaveAttribute('data-reduced-motion', 'true');
  });

  it('does not replay route transition or replace page during background polling', async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    renderDashboardApp(['/app/jobs'], qc);
    await screen.findAllByText(/job_0001/i);

    const stageBefore = screen.getByTestId('route-transition-stage');
    await act(async () => {
      await qc.invalidateQueries({ queryKey: ['jobs'] });
    });
    const stageAfter = screen.getByTestId('route-transition-stage');
    expect(stageAfter).toBe(stageBefore);
    expect(screen.queryByTestId('skeleton-jobs')).not.toBeInTheDocument();
  });

  it('navigates Home above Overview without calling logout or invalidating session, and Launch Dashboard reuses valid session', async () => {
    const logoutSpy = vi.spyOn(api, 'logout').mockResolvedValue({ ok: true });
    const bootstrapSpy = vi.spyOn(api, 'bootstrapSession');

    renderDashboardApp(['/app/jobs']);
    await screen.findAllByText(/job_0001/i);

    const navLinks = screen.getByRole('navigation', { name: 'Dashboard navigation' }).querySelectorAll('a');
    expect(navLinks[0]).toHaveAttribute('href', '/');
    expect(navLinks[0]).toHaveAccessibleName('Home');

    fireEvent.click(navLinks[0]!);
    await screen.findByRole('heading', { level: 1, name: /Compute beyond a single machine/i });
    expect(logoutSpy).not.toHaveBeenCalled();
    expect(bootstrapSpy).not.toHaveBeenCalled();

    const launchLinks = screen.getAllByRole('link', { name: /Launch Dashboard/i });
    fireEvent.click(launchLinks[0]!);

    await screen.findByText(/Submitted Jobs/i);
    expect(screen.queryByText(/Authenticate Browser Session/i)).not.toBeInTheDocument();
    expect(bootstrapSpy).not.toHaveBeenCalled();
  });

  it('requires authentication when session is expired (401 on API or unauthenticated session)', async () => {
    vi.restoreAllMocks();
    vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.toString() : input.url;
      if (url.includes('/api/auth/session')) {
        return new Response(
          JSON.stringify({ authenticated: true, csrfToken: 'csrf-test-token', expiresAt: '2026-12-28T00:00:00Z' }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        );
      }
      return new Response(JSON.stringify({ error: 'Session expired' }), {
        status: 401,
        headers: { 'Content-Type': 'application/json' },
      });
    });
    renderDashboardApp(['/app/jobs']);
    await screen.findByText(/Authenticate Browser Session/i);
  });

  it('explicitly invalidates session on Sign out', async () => {
    const logoutSpy = vi.spyOn(api, 'logout').mockResolvedValue({ ok: true });
    renderDashboardApp(['/app/jobs']);
    await screen.findAllByText(/job_0001/i);

    fireEvent.click(screen.getByRole('button', { name: /Sign out/i }));
    await waitFor(() => {
      expect(logoutSpy).toHaveBeenCalledTimes(1);
    });
    await screen.findByText(/Authenticate Browser Session/i);
  });
});
