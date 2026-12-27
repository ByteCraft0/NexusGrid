import React from 'react';
import '@testing-library/jest-dom/vitest';
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import { MemoryRouter, Outlet, Route, Routes } from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ThemeProvider } from '../app/ThemeContext';
import { AuthContext, type AuthContextValue } from '../app/authHooks';
import { NavigationLoadingProvider } from '../app/NavigationLoadingContext';
import { ToastProvider } from '../components/Overlay';
import { DashboardLayout } from '../layouts/DashboardLayout';
import { SettingsPage } from '../pages/SettingsPage';
import { CopyButton } from '../components/CopyButton';
import { LiveTaskVisualization } from '../components/LiveTaskVisualization';
import { api } from '../api/client';
import type { ControllerInfo, JobDetailsResponse, ListJobsResponse } from '../types/api';

function makeClient() {
  return new QueryClient({
    defaultOptions: {
      queries: { retry: false, staleTime: 0 },
    },
  });
}

const mockInfoClientOnly: ControllerInfo = {
  available: true,
  controllerEndpoint: '127.0.0.1:9090',
  buildVersion: 'v1.0.0',
  protocolVersion: 'nexus.v1',
  storeBackend: 'postgres',
  schemaVersion: 3,
  securityMode: 'mtls',
  negotiatedTlsVersion: 'TLS 1.3',
  callerPrincipal: 'client/alice',
  callerRole: 'client',
  callerUri: 'nexusgrid://client/alice',
  authorizedScopes: ['jobs:submit', 'jobs:read'],
  hasClientIdentity: true,
  hasObserverIdentity: false,
  serverTime: '2026-12-27T18:00:00Z',
  authorityEpoch: 1,
  certNotBefore: '2026-01-01T00:00:00Z',
  certNotAfter: '2027-01-01T00:00:00Z',
};

const mockRunningJobs: ListJobsResponse = {
  jobs: [
    {
      jobId: 'job_live_001',
      requestId: 'req_live_001',
      workload: 'count_primes_v1',
      state: 'running',
      chunkSize: 25000,
      rangeStart: 1,
      rangeEnd: 100000,
      createdAt: '2026-12-27T18:00:00Z',
      updatedAt: '2026-12-27T18:00:02Z',
      completedAt: null,
      progress: {
        totalTasks: 4,
        pendingTasks: 1,
        leasedTasks: 1,
        completedTasks: 2,
        failedTasks: 0,
        cancelledTasks: 0,
        retryingTasks: 0,
        totalAttempts: 4,
      },
    },
  ],
  totalCount: 1,
  nextOffset: 0,
  hasMore: false,
  stateCounts: { total: 1, pending: 0, running: 1, completed: 0, failed: 0, cancelled: 0 },
};

function renderWithProviders(
  ui: React.ReactNode,
  { initialEntry = '/app', authenticated = true }: { initialEntry?: string; authenticated?: boolean } = {},
) {
  const authValue: AuthContextValue = {
    loading: false,
    authenticated,
    expiresAt: null,
    bootstrap: vi.fn(),
    logout: vi.fn(),
    refreshSession: vi.fn(),
  };

  return render(
    <QueryClientProvider client={makeClient()}>
      <ThemeProvider>
        <AuthContext.Provider value={authValue}>
          <NavigationLoadingProvider>
            <ToastProvider>
              <MemoryRouter initialEntries={[initialEntry]}>{ui}</MemoryRouter>
            </ToastProvider>
          </NavigationLoadingProvider>
        </AuthContext.Provider>
      </ThemeProvider>
    </QueryClientProvider>,
  );
}

describe('Final Experience Enhancement Regressions', () => {
  beforeEach(() => {
    localStorage.clear();
    vi.restoreAllMocks();
  });

  it('persists floating sidebar collapse preference and expands session indicator details', async () => {
    vi.spyOn(api, 'getControllerInfo').mockResolvedValue(mockInfoClientOnly);
    vi.spyOn(api, 'listJobs').mockResolvedValue(mockRunningJobs);

    renderWithProviders(
      <Routes>
        <Route path="/app" element={<DashboardLayout />}>
          <Route index element={<div>Overview Stub</div>} />
        </Route>
      </Routes>,
    );

    const sessionIndicator = await screen.findByTestId('session-indicator');
    const sessionBtn = sessionIndicator.querySelector('button')!;
    fireEvent.click(sessionBtn);
    expect(await screen.findByTestId('session-indicator-details')).toHaveTextContent(
      'nexusgrid://client/alice',
    );

    const collapseBtn = screen.getByRole('button', { name: 'Collapse sidebar' });
    fireEvent.click(collapseBtn);
    expect(localStorage.getItem('nexusgrid_sidebar_collapsed')).toBe('true');
    expect(screen.getByTestId('session-indicator-collapsed')).toBeInTheDocument();
  });

  it('opens Spotlight Command Palette only via click (no Ctrl+K) and enforces observer scope', async () => {
    vi.spyOn(api, 'getControllerInfo').mockResolvedValue(mockInfoClientOnly);
    vi.spyOn(api, 'listJobs').mockResolvedValue(mockRunningJobs);
    const listWorkersSpy = vi.spyOn(api, 'listWorkers');

    renderWithProviders(
      <Routes>
        <Route path="/app" element={<DashboardLayout />}>
          <Route index element={<div>Overview Stub</div>} />
        </Route>
      </Routes>,
    );

    await screen.findByTestId('session-indicator');

    // Ctrl+K must NOT open the command palette
    fireEvent.keyDown(window, { key: 'k', ctrlKey: true });
    expect(screen.queryByTestId('command-palette-dialog')).not.toBeInTheDocument();

    // Clicking the trigger opens it
    fireEvent.click(screen.getByTestId('command-palette-trigger'));
    const dialog = await screen.findByTestId('command-palette-dialog');
    expect(dialog).toBeInTheDocument();

    // Client-only principal must NOT see observer-only routes or trigger listWorkers
    expect(screen.queryByText('Open Workers')).not.toBeInTheDocument();
    expect(screen.queryByText('Open Cluster Topology')).not.toBeInTheDocument();
    expect(listWorkersSpy).not.toHaveBeenCalled();

    // Accessible client job IS searchable
    expect(await screen.findByText('job_live_001')).toBeInTheDocument();
  });

  it('renders LiveExecutionCapsule with authoritative task progress and toggles Focus Mode', async () => {
    vi.spyOn(api, 'getControllerInfo').mockResolvedValue(mockInfoClientOnly);
    vi.spyOn(api, 'listJobs').mockResolvedValue(mockRunningJobs);

    renderWithProviders(
      <Routes>
        <Route path="/app" element={<DashboardLayout />}>
          <Route index element={<div>Overview Stub</div>} />
        </Route>
      </Routes>,
    );

    const capsule = await screen.findByTestId('live-execution-capsule');
    await waitFor(() => {
      expect(capsule).toHaveTextContent('Running');
      expect(capsule).toHaveTextContent('job_live_001');
      expect(capsule).toHaveTextContent('2/4 tasks (50%)');
    });
    expect(document.title).toBe('NexusGrid — Workload running');

    const focusToggle = screen.getByTestId('focus-mode-toggle');
    expect(focusToggle).toHaveAttribute('aria-pressed', 'false');
    fireEvent.click(focusToggle);
    expect(focusToggle).toHaveAttribute('aria-pressed', 'true');
  });

  it('keeps interaction sounds disabled by default and lets reduced motion override expressive intensity', async () => {
    const SettingsOutletWrapper: React.FC = () => (
      <Outlet context={{ controllerInfo: mockInfoClientOnly, controllerConnected: true }} />
    );

    renderWithProviders(
      <Routes>
        <Route path="/app" element={<SettingsOutletWrapper />}>
          <Route path="settings" element={<SettingsPage />} />
        </Route>
      </Routes>,
      { initialEntry: '/app/settings' },
    );

    const soundToggle = screen.getByRole('switch', { name: /Enable Interaction Sounds/i });
    expect(soundToggle).toHaveAttribute('aria-checked', 'false');

    const expressiveBtn = screen.getByText('Expressive');
    fireEvent.click(expressiveBtn);
    expect(document.documentElement.getAttribute('data-motion-intensity')).toBe('expressive');

    const reducedToggle = screen.getByRole('switch', { name: /Enable Reduced Motion/i });
    fireEvent.click(reducedToggle);
    await waitFor(() => {
      expect(document.documentElement.getAttribute('data-motion-intensity')).toBe('reduced');
    });
  });

  it('reports clipboard success only when writeText resolves and failure when it rejects', async () => {
    const writeText = vi.fn().mockResolvedValueOnce(undefined).mockRejectedValueOnce(new Error('denied'));
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText },
      configurable: true,
    });

    renderWithProviders(<CopyButton value="job_123" label="Copy" />);
    const btn = screen.getByRole('button', { name: /Copy to clipboard/i });

    fireEvent.click(btn);
    expect(await screen.findByText('Copied')).toBeInTheDocument();

    fireEvent.click(btn);
    expect(await screen.findByText('Failed')).toBeInTheDocument();
  });

  it('renders LiveTaskVisualization with textual alternative toggle', () => {
    const job: JobDetailsResponse = {
      jobId: 'job_viz_1',
      requestId: 'req_viz_1',
      workload: 'count_primes_v1',
      ownerId: 'client/alice',
      chunkSize: 25000,
      rangeStart: 1,
      rangeEnd: 100000,
      primeCount: 9592,
      state: 'completed',
      createdAt: '2026-12-27T18:00:00Z',
      updatedAt: '2026-12-27T18:00:05Z',
      completedAt: '2026-12-27T18:00:05Z',
      tasksTruncated: false,
      nextTaskOffset: 0,
      tasks: [
        {
          taskId: 'task_01',
          state: 'completed',
          attemptCount: 1,
          currentAttemptId: 'att_1',
          workerId: 'worker-1',
          sessionId: 'sess_1',
          retryReadyAt: null,
          createdAt: '2026-12-27T18:00:00Z',
          completedAt: '2026-12-27T18:00:02Z',
          primeCount: 2762,
          attempts: [],
        },
      ],
      progress: {
        totalTasks: 1,
        pendingTasks: 0,
        leasedTasks: 0,
        completedTasks: 1,
        failedTasks: 0,
        cancelledTasks: 0,
        retryingTasks: 0,
        totalAttempts: 1,
      },
    };

    const onInspect = vi.fn();
    renderWithProviders(<LiveTaskVisualization job={job} onInspectTask={onInspect} />);

    expect(screen.getByText('9,592 primes')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Show Textual Alternative/i }));
    expect(screen.getByTestId('execution-flow-textual')).toHaveTextContent('Accepted aggregate = 9592');
  });
});
