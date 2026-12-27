import '@testing-library/jest-dom/vitest';
import { describe, it, expect, beforeEach, vi, afterEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import { MemoryRouter, Outlet, Route, Routes } from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ThemeProvider } from '../app/ThemeContext';
import { AuthProvider } from '../app/AuthContext';
import { ToastProvider } from '../components/Overlay';
import { ErrorState } from '../components/Overlay';
import { ProgressBar } from '../components/UI';
import { DashboardLayout } from '../layouts/DashboardLayout';
import { LandingPage } from '../pages/LandingPage';
import { JobsPage } from '../pages/JobsPage';
import { WorkersPage } from '../pages/WorkersPage';
import { SettingsPage } from '../pages/SettingsPage';
import { TopologyPage } from '../pages/TopologyPage';
import { EventsPage } from '../pages/EventsPage';
import { WorkerFanOutGroup } from '../components/WorkerFanOutGroup';
import { SwipeableJobRow } from '../components/SwipeableJobRow';
import { DashboardBackground } from '../components/backgrounds/DashboardBackground';
import { resolveSceneForPath } from '../components/backgrounds/bgTypes';
import { BorderlessMetric, UnderlineTabs } from '../components/DashboardPrimitives';
import { ActionControl, ElasticToggle, SegmentedCapsule } from '../components/controls/ControlSystem';
import { api } from '../api/client';
import type { ControllerInfo } from '../types/api';

if (typeof globalThis.IntersectionObserver === 'undefined') {
  globalThis.IntersectionObserver = class IntersectionObserver {
    observe() {}
    unobserve() {}
    disconnect() {}
    takeRecords() {
      return [];
    }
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

if (typeof globalThis.PointerEvent === 'undefined') {
  globalThis.PointerEvent = MouseEvent as unknown as typeof PointerEvent;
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

function renderWithProviders(ui: React.ReactElement) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <ThemeProvider>
        <MemoryRouter>{ui}</MemoryRouter>
      </ThemeProvider>
    </QueryClientProvider>,
  );
}

describe('LandingPage', () => {
  beforeEach(() => {
    localStorage.clear();
  });

  it('renders approved headline, supporting copy, and demo count_primes_v1 values', () => {
    renderWithProviders(<LandingPage />);
    expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent(/Compute beyond a single machine/i);
    expect(screen.getByText(/9,592 primes/i)).toBeInTheDocument();
    expect(screen.getByText(/DEMONSTRATION DATA/i)).toBeInTheDocument();
  });

  it('switches architecture layers and developer code tabs', () => {
    renderWithProviders(<LandingPage />);
    fireEvent.click(screen.getByText(/PostgreSQL Persistence/i));
    expect(screen.getByRole('heading', { name: /ACID State & Result Aggregation/i })).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Python SDK' }));
    expect(screen.getByText(/submit_count_primes/i)).toBeInTheDocument();
  });

  it('toggles dark and light theme', () => {
    renderWithProviders(<LandingPage />);
    const btn = screen.getByRole('button', { name: /Switch to light theme/i });
    fireEvent.click(btn);
    expect(document.documentElement.getAttribute('data-theme')).toBe('light');
  });

  it('supports carousel depth navigation via buttons and keyboard', () => {
    renderWithProviders(<LandingPage />);
    const stage = screen.getByLabelText(/Core capabilities carousel/i);
    const activeCards = () => stage.querySelectorAll('[data-carousel-active="true"]');
    expect(activeCards()).toHaveLength(1);
    expect(activeCards()[0]).toHaveTextContent(/Durable PostgreSQL state/i);

    fireEvent.click(screen.getByRole('button', { name: /Next capability/i }));
    expect(activeCards()[0]).toHaveTextContent(/Mutual TLS & principal isolation/i);

    fireEvent.keyDown(stage, { key: 'ArrowLeft' });
    expect(activeCards()[0]).toHaveTextContent(/Durable PostgreSQL state/i);
  });
});

describe('Dashboard Functional & Security Flows', () => {
  const clientOnlyInfo: ControllerInfo = {
    available: true,
    controllerEndpoint: '127.0.0.1:9090',
    buildVersion: '0.6.0',
    protocolVersion: 'nexus.v1',
    storeBackend: 'postgres',
    schemaVersion: 3,
    securityMode: 'mtls',
    negotiatedTlsVersion: 'TLS 1.3',
    callerPrincipal: 'client:alice',
    callerRole: 'client',
    callerUri: 'nexusgrid://client/alice',
    authorizedScopes: ['client:submit', 'client:read_own', 'client:cancel_own'],
    hasClientIdentity: true,
    hasObserverIdentity: false,
    serverTime: '2026-12-26T00:00:00Z',
    authorityEpoch: 1,
    certNotBefore: '2026-12-01T00:00:00Z',
    certNotAfter: '2027-01-01T00:00:00Z',
  };

  beforeEach(() => {
    localStorage.clear();
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('requires bootstrap authentication before rendering dashboard routes', async () => {
    vi.spyOn(api, 'getSessionStatus').mockResolvedValue({ authenticated: false });
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={qc}>
        <ThemeProvider>
          <AuthProvider>
            <ToastProvider>
              <MemoryRouter initialEntries={['/app']}>
                <Routes>
                  <Route path="/app" element={<DashboardLayout />}>
                    <Route index element={<div>Protected Overview</div>} />
                  </Route>
                </Routes>
              </MemoryRouter>
            </ToastProvider>
          </AuthProvider>
        </ThemeProvider>
      </QueryClientProvider>,
    );

    expect(await screen.findByLabelText(/One-Time Bootstrap Token/i)).toBeInTheDocument();
    expect(screen.queryByText('Protected Overview')).not.toBeInTheDocument();
  });

  it('validates job submission bounds and restricts terminal-state cancellation', async () => {
    vi.spyOn(api, 'listJobs').mockResolvedValue({
      jobs: [
        {
          jobId: 'job-done-1',
          requestId: 'req-done-1',
          workload: 'count_primes_v1',
          state: 'completed',
          chunkSize: 25000,
          rangeStart: 1,
          rangeEnd: 100000,
          primeCount: 9592,
          createdAt: '2026-12-26T00:00:00Z',
          updatedAt: '2026-12-26T00:00:01Z',
          completedAt: '2026-12-26T00:00:01Z',
          progress: {
            totalTasks: 4,
            pendingTasks: 0,
            leasedTasks: 0,
            completedTasks: 4,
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
    });
    const submitSpy = vi.spyOn(api, 'submitJob');

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={qc}>
        <ThemeProvider>
          <ToastProvider>
            <MemoryRouter initialEntries={['/app/jobs']}>
              <Routes>
                <Route path="/app/jobs" element={<JobsPage />} />
              </Routes>
            </MemoryRouter>
          </ToastProvider>
        </ThemeProvider>
      </QueryClientProvider>,
    );

    // Invalid range: end < start (both >= 1 so HTML5 min="1" allows form submit)
    const startInput = screen.getByLabelText(/Range Start/i);
    const endInput = screen.getByLabelText(/Range End/i);
    fireEvent.change(startInput, { target: { value: '10' } });
    fireEvent.change(endInput, { target: { value: '5' } });
    fireEvent.click(screen.getByRole('button', { name: /Submit Job/i }));
    expect((await screen.findAllByText(/Invalid range or chunk size/i)).length).toBeGreaterThanOrEqual(1);
    expect(submitSpy).not.toHaveBeenCalled();

    // Completed job cannot be cancelled
    expect((await screen.findAllByText('job-done-1')).length).toBeGreaterThanOrEqual(1);
    expect(screen.queryByRole('button', { name: /Cancel Job/i })).not.toBeInTheDocument();
  });

  it('enforces client vs observer capability boundaries on WorkersPage', () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={qc}>
        <ThemeProvider>
          <MemoryRouter initialEntries={['/app/workers']}>
            <Routes>
              <Route element={<Outlet context={{ controllerInfo: clientOnlyInfo, controllerConnected: true }} />}>
                <Route path="/app/workers" element={<WorkersPage />} />
              </Route>
            </Routes>
          </MemoryRouter>
        </ThemeProvider>
      </QueryClientProvider>,
    );
    expect(screen.getByText(/Observer scope required/i)).toBeInTheDocument();
  });

  it('supports connection-loss retry and reduced-motion + responsive navigation', async () => {
    const onRetry = vi.fn();
    renderWithProviders(<ErrorState kind="disconnected" title="Controller offline" message="dial failed" onRetry={onRetry} />);
    fireEvent.click(screen.getByRole('button', { name: /Retry/i }));
    expect(onRetry).toHaveBeenCalledTimes(1);

    // Reduced motion toggle in SettingsPage
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={qc}>
        <ThemeProvider>
          <MemoryRouter>
            <Routes>
              <Route element={<Outlet context={{ controllerInfo: clientOnlyInfo, controllerConnected: true }} />}>
                <Route path="/" element={<SettingsPage />} />
              </Route>
            </Routes>
          </MemoryRouter>
        </ThemeProvider>
      </QueryClientProvider>,
    );
    const toggleCheckbox = screen.getByRole('switch', { name: /Enable Reduced Motion/i });
    fireEvent.click(toggleCheckbox);
    await waitFor(() => {
      expect(document.documentElement.getAttribute('data-reduced-motion')).toBe('true');
    });

    // Responsive navigation drawer toggle when authenticated
    vi.spyOn(api, 'getSessionStatus').mockResolvedValue({ authenticated: true, csrfToken: 'csrf-1' });
    vi.spyOn(api, 'getControllerInfo').mockResolvedValue(clientOnlyInfo);
    render(
      <QueryClientProvider client={qc}>
        <ThemeProvider>
          <AuthProvider>
            <ToastProvider>
              <MemoryRouter initialEntries={['/app']}>
                <Routes>
                  <Route path="/app" element={<DashboardLayout />}>
                    <Route index element={<div>Overview Body</div>} />
                  </Route>
                </Routes>
              </MemoryRouter>
            </ToastProvider>
          </AuthProvider>
        </ThemeProvider>
      </QueryClientProvider>,
    );
    const menuBtn = await screen.findByRole('button', { name: /Open navigation menu/i });
    fireEvent.click(menuBtn);
    expect(document.querySelector('.dash-sidebar.mobile-open')).not.toBeNull();
    fireEvent.keyDown(window, { key: 'Escape' });
    expect(document.querySelector('.dash-sidebar.mobile-open')).toBeNull();

    // ProgressBar renders 0%, 50%, 100% widths accurately
    const { rerender } = renderWithProviders(<ProgressBar value={0} max={4} label="Tasks" />);
    expect(screen.getByRole('progressbar', { name: 'Tasks' }).firstElementChild).toHaveStyle({ width: '0%' });
    rerender(
      <QueryClientProvider client={qc}>
        <ThemeProvider>
          <MemoryRouter><ProgressBar value={2} max={4} label="Tasks" /></MemoryRouter>
        </ThemeProvider>
      </QueryClientProvider>,
    );
    expect(screen.getByRole('progressbar', { name: 'Tasks' }).firstElementChild).toHaveStyle({ width: '50%' });
    rerender(
      <QueryClientProvider client={qc}>
        <ThemeProvider>
          <MemoryRouter><ProgressBar value={4} max={4} label="Tasks" /></MemoryRouter>
        </ThemeProvider>
      </QueryClientProvider>,
    );
    expect(screen.getByRole('progressbar', { name: 'Tasks' }).firstElementChild).toHaveStyle({ width: '100%' });
  });

  it('expands operational worker fan-out with real worker identities and slot states', () => {
    const workers = [
      {
        workerId: 'w-alpha',
        principalId: 'worker:w-alpha',
        principalUri: 'nexusgrid://worker/w-alpha',
        sessionId: 'sess-alpha-1',
        status: 'active' as const,
        activityState: 'busy' as const,
        totalSlots: 4,
        occupiedSlots: 3,
        availableSlots: 1,
        activeJobIds: ['job-1'],
        supportedWorkloads: ['count_primes_v1'],
        registeredAt: '2026-12-26T00:00:00Z',
        lastHeartbeatAt: '2026-12-26T00:05:00Z',
      },
      {
        workerId: 'w-beta',
        principalId: 'worker:w-beta',
        principalUri: 'nexusgrid://worker/w-beta',
        sessionId: 'sess-beta-2',
        status: 'active' as const,
        activityState: 'idle' as const,
        totalSlots: 4,
        occupiedSlots: 0,
        availableSlots: 4,
        activeJobIds: [],
        supportedWorkloads: ['count_primes_v1'],
        registeredAt: '2026-12-26T00:00:00Z',
        lastHeartbeatAt: '2026-12-26T00:05:02Z',
      },
    ];
    renderWithProviders(<WorkerFanOutGroup workers={workers} />);
    const toggle = screen.getByRole('button', { name: /Fan out/i });
    expect(screen.queryByText(/sess-alpha-1/i)).not.toBeInTheDocument();
    fireEvent.click(toggle);
    expect(screen.getByText(/sess-alpha-1/i)).toBeInTheDocument();
    expect(screen.getByText(/1 free/i)).toBeInTheDocument();
    expect(screen.getByText(/4 free/i)).toBeInTheDocument();
  });

  it('exposes swipe cancel only for non-terminal jobs and never cancels on swipe alone', () => {
    const onRequestCancel = vi.fn();
    const runningJob = {
      jobId: 'job-run-1',
      requestId: 'req-run-1',
      workload: 'count_primes_v1',
      state: 'running' as const,
      chunkSize: 25000,
      rangeStart: 1,
      rangeEnd: 100000,
      createdAt: '2026-12-26T00:00:00Z',
      updatedAt: '2026-12-26T00:00:01Z',
      completedAt: '',
      progress: {
        totalTasks: 4,
        pendingTasks: 1,
        leasedTasks: 2,
        completedTasks: 1,
        failedTasks: 0,
        cancelledTasks: 0,
        retryingTasks: 0,
        totalAttempts: 3,
      },
    };
    const completedJob = { ...runningJob, jobId: 'job-done-2', state: 'completed' as const, completedAt: '2026-12-26T00:00:05Z' };

    const { rerender } = renderWithProviders(
      <SwipeableJobRow job={runningJob} selected={false} onSelect={vi.fn()} onRequestCancel={onRequestCancel} />,
    );
    expect(onRequestCancel).not.toHaveBeenCalled();
    expect(screen.getAllByRole('button', { name: /Cancel/i }).length).toBeGreaterThanOrEqual(1);

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    rerender(
      <QueryClientProvider client={qc}>
        <ThemeProvider>
          <MemoryRouter>
            <SwipeableJobRow job={completedJob} selected={false} onSelect={vi.fn()} onRequestCancel={onRequestCancel} />
          </MemoryRouter>
        </ThemeProvider>
      </QueryClientProvider>,
    );
    expect(screen.queryByRole('button', { name: /Cancel/i })).not.toBeInTheDocument();
  });

  it('supports topology drag-lift and reset layout without altering backend topology', async () => {
    const observerInfo = { ...clientOnlyInfo, hasObserverIdentity: true };
    vi.spyOn(api, 'listWorkers').mockResolvedValue({
      workers: [
        {
          workerId: 'w1',
          principalId: 'worker:w1',
          principalUri: 'nexusgrid://worker/w1',
          sessionId: 'sess-1',
          status: 'active',
          activityState: 'idle',
          totalSlots: 4,
          occupiedSlots: 0,
          availableSlots: 4,
          activeJobIds: [],
          supportedWorkloads: ['count_primes_v1'],
          registeredAt: '2026-12-26T00:00:00Z',
          lastHeartbeatAt: '2026-12-26T00:05:00Z',
        },
      ],
      totalCount: 1,
      nextOffset: 1,
      hasMore: false,
    });
    vi.spyOn(api, 'getClusterSummary').mockResolvedValue({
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
      serverTime: '2026-12-26T00:05:00Z',
    });

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={qc}>
        <ThemeProvider>
          <MemoryRouter initialEntries={['/app/cluster']}>
            <Routes>
              <Route element={<Outlet context={{ controllerInfo: observerInfo, controllerConnected: true }} />}>
                <Route path="/app/cluster" element={<TopologyPage />} />
              </Route>
            </Routes>
          </MemoryRouter>
        </ThemeProvider>
      </QueryClientProvider>,
    );

    const workerNode = await screen.findByRole('button', { name: /^w1\b/i });
    const resetBtn = screen.getByRole('button', { name: /Reset Layout/i });
    expect(resetBtn).toBeDisabled();

    fireEvent.pointerDown(workerNode, { clientX: 100, clientY: 100, pointerId: 1 });
    fireEvent.pointerMove(workerNode.closest('div')!, { clientX: 160, clientY: 140, pointerId: 1 });
    expect(workerNode.getAttribute('data-dragging')).toBe('true');
    fireEvent.pointerUp(workerNode.closest('div')!, { pointerId: 1 });
    expect(resetBtn).not.toBeDisabled();

    fireEvent.click(resetBtn);
    expect(resetBtn).toBeDisabled();
  });

  it('prevents text selection during horizontal swipe and handles pointerCancel cleanly', () => {
    const runningJob = {
      jobId: 'job-swipe-test-1',
      requestId: 'req-swipe-1',
      workload: 'count_primes_v1',
      state: 'running' as const,
      chunkSize: 25000,
      rangeStart: 1,
      rangeEnd: 100000,
      createdAt: '2026-12-26T00:00:00Z',
      updatedAt: '2026-12-26T00:00:01Z',
      completedAt: '',
      progress: {
        totalTasks: 4,
        pendingTasks: 1,
        leasedTasks: 2,
        completedTasks: 1,
        failedTasks: 0,
        cancelledTasks: 0,
        retryingTasks: 0,
        totalAttempts: 3,
      },
    };
    const { container } = renderWithProviders(
      <SwipeableJobRow job={runningJob} selected={false} onSelect={vi.fn()} onRequestCancel={vi.fn()} />,
    );
    const rowWrapper = container.querySelector('[data-swipe-job-row="job-swipe-test-1"]') as HTMLElement;
    const fgRow = rowWrapper.children[1] as HTMLElement;

    expect(fgRow.style.userSelect).toBe('text');

    // Horizontal swipe disables text selection during drag and opens actions
    fireEvent.pointerDown(fgRow, { pointerId: 1, pointerType: 'mouse', button: 0, clientX: 250, clientY: 20 });
    expect(fgRow.style.userSelect).toBe('none');
    fireEvent.pointerMove(fgRow, { pointerId: 1, clientX: 160, clientY: 22 });
    fireEvent.pointerUp(fgRow, { pointerId: 1, clientX: 160, clientY: 22 });
    expect(rowWrapper.getAttribute('data-swipe-open')).toBe('true');
    expect(fgRow.style.userSelect).toBe('text');

    // Pointer cancel restores prior offset and clears swiping state
    fireEvent.pointerDown(fgRow, { pointerId: 2, pointerType: 'touch', clientX: 180, clientY: 20 });
    fireEvent.pointerMove(fgRow, { pointerId: 2, clientX: 240, clientY: 20 });
    fireEvent.pointerCancel(fgRow, { pointerId: 2 });
    expect(rowWrapper.getAttribute('data-swipe-open')).toBe('true');
    expect(fgRow.style.userSelect).toBe('text');
  });

  it('switches between dark and light themes and expands event details cleanly', async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const clientInfo: ControllerInfo = {
      available: true,
      controllerEndpoint: '127.0.0.1:9090',
      securityMode: 'mtls',
      negotiatedTlsVersion: 'TLS 1.3',
      callerPrincipal: 'client-1',
      callerRole: 'client',
      callerUri: 'nexusgrid://client/client-1',
      hasClientIdentity: true,
      hasObserverIdentity: false,
      authorizedScopes: ['jobs:read', 'jobs:write'],
      buildVersion: 'v1.0.0',
      protocolVersion: 'nexus.v1',
      storeBackend: 'postgres',
      schemaVersion: 1,
      serverTime: '2026-12-27T00:00:00Z',
      authorityEpoch: 1,
      certNotBefore: '2026-01-01T00:00:00Z',
      certNotAfter: '2027-01-01T00:00:00Z',
    };

    vi.spyOn(api, 'listClientActivity').mockResolvedValue({
      events: [
        {
          eventId: 'evt-test-1',
          eventType: 'job_submitted',
          severity: 'info',
          source: 'authoritative',
          summary: 'Submitted count_primes_v1',
          detail: '4 tasks partitioned',
          timestamp: '2026-12-27T00:00:00Z',
          jobId: 'job-0001',
          taskId: '',
          attemptId: '',
          workerId: '',
          sessionId: '',
        },
      ],
      totalCount: 1,
      hasMore: false,
      nextOffset: 0,
    });

    render(
      <QueryClientProvider client={qc}>
        <ThemeProvider>
          <MemoryRouter initialEntries={['/settings']}>
            <Routes>
              <Route element={<Outlet context={{ controllerInfo: clientInfo, controllerConnected: true }} />}>
                <Route path="/settings" element={<SettingsPage />} />
                <Route path="/events" element={<EventsPage />} />
              </Route>
            </Routes>
          </MemoryRouter>
        </ThemeProvider>
      </QueryClientProvider>,
    );

    const themeBtn = screen.getByRole('button', { name: 'Light' });
    fireEvent.click(themeBtn);
    await waitFor(() => {
      expect(document.documentElement.getAttribute('data-theme')).toBe('light');
    });

    // EventsPage detail expansion
    render(
      <QueryClientProvider client={qc}>
        <ThemeProvider>
          <MemoryRouter initialEntries={['/events']}>
            <Routes>
              <Route element={<Outlet context={{ controllerInfo: clientInfo, controllerConnected: true }} />}>
                <Route path="/events" element={<EventsPage />} />
              </Route>
            </Routes>
          </MemoryRouter>
        </ThemeProvider>
      </QueryClientProvider>,
    );

    const expandBtn = await screen.findByRole('button', { name: /Expand event details/i });
    fireEvent.click(expandBtn);
    expect(await screen.findByText(/event_id: evt-test-1/i)).toBeInTheDocument();
  });
});

describe('Dashboard Background System & Open-Canvas Primitives', () => {
  beforeEach(() => {
    localStorage.clear();
  });

  it('resolves distinct animated scenes per route', () => {
    expect(resolveSceneForPath('/app')).toBe('particle-sphere');
    expect(resolveSceneForPath('/app/jobs')).toBe('pixel-streams');
    expect(resolveSceneForPath('/app/jobs/job-0001')).toBe('orbital-motion');
    expect(resolveSceneForPath('/app/workers')).toBe('compute-cubes');
    expect(resolveSceneForPath('/app/cluster')).toBe('technical-canvas');
    expect(resolveSceneForPath('/app/events')).toBe('chronological-signals');
    expect(resolveSceneForPath('/app/settings')).toBe('translucent-silk');
  });

  it('falls back gracefully without WebGL and respects reduced motion', () => {
    localStorage.setItem('nexusgrid_reduced_motion', 'true');
    renderWithProviders(<DashboardBackground sceneId="particle-sphere" />);
    const bg = screen.getByTestId('dashboard-background');
    expect(bg).toHaveAttribute('aria-hidden', 'true');
    expect(bg).toHaveAttribute('data-reduced-motion', 'true');
    // Without WebGL in jsdom, WebGL scenes fall back to technical-canvas
    expect(bg).toHaveAttribute('data-scene', 'technical-canvas');
  });

  it('renders BorderlessMetric and UnderlineTabs with keyboard/click switching', () => {
    const onChange = vi.fn();
    renderWithProviders(
      <>
        <BorderlessMetric label="Submitted Jobs" value={42} scope="CLIENT" sublabel="postgres" />
        <UnderlineTabs
          id="test-tabs"
          items={[
            { key: 'all', label: 'all' },
            { key: 'running', label: 'running' },
          ]}
          activeKey="all"
          onChange={onChange}
        />
      </>,
    );
    expect(screen.getByText('Submitted Jobs')).toBeInTheDocument();
    expect(screen.getByText('42')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('tab', { name: 'running' }));
    expect(onChange).toHaveBeenCalledWith('running');
  });
});

describe('Interactive Control System Variants', () => {
  it('renders distinct button variants with native button semantics and click handling', () => {
    const onClick = vi.fn();
    renderWithProviders(
      <>
        <ActionControl variant="capsule-primary" onClick={onClick}>Primary Capsule</ActionControl>
        <ActionControl variant="chamfered" onClick={onClick}>Execute Workload</ActionControl>
        <ActionControl variant="circle-icon" aria-label="Refresh circle" onClick={onClick} />
        <ActionControl variant="corner-bracket" onClick={onClick}>Inspect Job</ActionControl>
        <ActionControl variant="underline-action" onClick={onClick}>View Activity</ActionControl>
        <ActionControl variant="split-capsule" onClick={onClick}>Open Explorer</ActionControl>
        <ActionControl variant="diamond-icon" aria-label="Zoom diamond" onClick={onClick} />
        <ActionControl variant="hex-tech" onClick={onClick}>Fit</ActionControl>
        <ActionControl variant="destructive" onClick={onClick}>Cancel Job</ActionControl>
      </>,
    );

    const names = [
      'Primary Capsule',
      'Execute Workload',
      'Refresh circle',
      'Inspect Job',
      'View Activity',
      'Open Explorer',
      'Zoom diamond',
      'Fit',
      'Cancel Job',
    ];
    for (const name of names) {
      const btn = screen.getByRole('button', { name });
      expect(btn).toBeEnabled();
      fireEvent.click(btn);
    }
    expect(onClick).toHaveBeenCalledTimes(names.length);
  });

  it('respects disabled and loading states on ActionControl', () => {
    const onClick = vi.fn();
    renderWithProviders(
      <>
        <ActionControl variant="chamfered" disabled onClick={onClick}>Disabled Action</ActionControl>
        <ActionControl variant="capsule-primary" loading onClick={onClick}>Loading Action</ActionControl>
      </>,
    );
    const disabledBtn = screen.getByRole('button', { name: 'Disabled Action' });
    const loadingBtn = screen.getByRole('button', { name: 'Loading Action' });
    expect(disabledBtn).toBeDisabled();
    expect(loadingBtn).toBeDisabled();
    expect(loadingBtn).toHaveAttribute('aria-busy', 'true');
    fireEvent.click(disabledBtn);
    fireEvent.click(loadingBtn);
    expect(onClick).not.toHaveBeenCalled();
  });

  it('supports SegmentedCapsule and ElasticToggle state changes', () => {
    const onSeg = vi.fn();
    const onToggle = vi.fn();
    renderWithProviders(
      <>
        <SegmentedCapsule
          id="unit-seg"
          ariaLabel="View mode"
          value="table"
          onChange={onSeg}
          options={[
            { key: 'table', label: 'Table' },
            { key: 'grid', label: 'Grid' },
          ]}
        />
        <ElasticToggle checked={false} onChange={onToggle} ariaLabel="Reduced motion toggle" />
      </>,
    );
    fireEvent.click(screen.getByRole('button', { name: 'Grid' }));
    expect(onSeg).toHaveBeenCalledWith('grid');

    const toggle = screen.getByRole('switch', { name: 'Reduced motion toggle' });
    expect(toggle).toHaveAttribute('aria-checked', 'false');
    fireEvent.click(toggle);
    expect(onToggle).toHaveBeenCalledWith(true);
  });
});
