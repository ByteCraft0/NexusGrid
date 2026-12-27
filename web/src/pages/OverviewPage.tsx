import React from 'react';
import { Link, useOutletContext } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { RefreshCw } from 'lucide-react';
import { api } from '../api/client';
import { useTheme } from '../app/themeHooks';
import { useReportRouteLoading } from '../app/navigationLoadingHooks';
import type { ControllerInfo } from '../types/api';
import { ProgressBar, StatusIndicator } from '../components/UI';
import { ActionControl } from '../components/controls/ControlSystem';
import { BorderlessMetric, PageHeader } from '../components/DashboardPrimitives';
import { WorkerFanOutGroup } from '../components/WorkerFanOutGroup';
import { stateToTone } from '../components/uiTone';
import { EmptyState, ErrorState } from '../components/Overlay';
import { OverviewSkeleton } from '../components/PageSkeletons';

interface OutletCtx {
  controllerInfo?: ControllerInfo;
  controllerConnected: boolean;
}

export const OverviewPage: React.FC = () => {
  const { controllerInfo } = useOutletContext<OutletCtx>();
  const { refreshIntervalMs } = useTheme();
  const poll = () => (document.visibilityState === 'visible' ? refreshIntervalMs : false);

  const jobsQuery = useQuery({
    queryKey: ['jobs', 'overview'],
    queryFn: ({ signal }) => api.listJobs({ pageSize: 10, offset: 0 }, signal),
    enabled: Boolean(controllerInfo?.hasClientIdentity),
    refetchInterval: poll,
  });

  const clusterQuery = useQuery({
    queryKey: ['cluster-summary'],
    queryFn: ({ signal }) => api.getClusterSummary(signal),
    enabled: Boolean(controllerInfo?.hasObserverIdentity),
    refetchInterval: poll,
  });

  const workersQuery = useQuery({
    queryKey: ['workers', 'overview-fanout'],
    queryFn: ({ signal }) => api.listWorkers({ pageSize: 20, offset: 0 }, signal),
    enabled: Boolean(controllerInfo?.hasObserverIdentity),
    refetchInterval: poll,
  });

  const activityQuery = useQuery({
    queryKey: ['activity', 'overview'],
    queryFn: ({ signal }) => api.listClientActivity({ pageSize: 5, offset: 0 }, signal),
    enabled: Boolean(controllerInfo?.hasClientIdentity),
    refetchInterval: poll,
  });

  useReportRouteLoading(
    jobsQuery.isLoading || activityQuery.isLoading || clusterQuery.isLoading,
    'overview-data',
    'Opening Overview',
  );

  const counts = jobsQuery.data?.stateCounts;
  const recentJobs = jobsQuery.data?.jobs ?? [];
  const totalTasks = recentJobs.reduce((acc, j) => acc + j.progress.totalTasks, 0);
  const doneTasks = recentJobs.reduce((acc, j) => acc + j.progress.completedTasks, 0);
  const leasedTasks = recentJobs.reduce((acc, j) => acc + j.progress.leasedTasks, 0);
  const pendingTasks = recentJobs.reduce((acc, j) => acc + j.progress.pendingTasks, 0);
  const progressPct = totalTasks > 0 ? Math.round((doneTasks / totalTasks) * 100) : 0;

  const lastSync = jobsQuery.dataUpdatedAt
    ? new Date(jobsQuery.dataUpdatedAt).toISOString().slice(11, 19) + ' UTC'
    : '—';

  const handleRefreshAll = () => {
    void jobsQuery.refetch();
    if (controllerInfo?.hasObserverIdentity) void clusterQuery.refetch();
    void activityQuery.refetch();
  };

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: '28px' }}>
      <PageHeader
        eyebrow={`CLIENT VIEW · ${controllerInfo?.callerPrincipal ?? 'unverified'}`}
        title="Cluster & Client"
        accent="Overview"
        subtitle={
          controllerInfo?.hasObserverIdentity
            ? 'Authoritative job ownership paired with authorized observer read-only cluster capacity.'
            : 'Showing jobs owned by your client principal. Observer identity not configured.'
        }
        actions={
          <>
            <span className="font-mono" style={{ fontSize: '11px', color: 'var(--text-subtle)' }}>
              Synced {lastSync}
            </span>
            <ActionControl
              variant="circle-icon"
              size="sm"
              spinOnClick
              onClick={handleRefreshAll}
              aria-label="Refresh overview"
              title="Refresh"
              icon={<RefreshCw size={14} />}
            />
          </>
        }
      />

      {jobsQuery.isError && (
        <ErrorState
          kind="disconnected"
          title="Controller query failed"
          message={(jobsQuery.error as Error).message}
          onRetry={() => void jobsQuery.refetch()}
        />
      )}

      {/* Borderless key metrics with vertical hairline dividers */}
      <section className="dash-metric-strip" data-route-section aria-label="Key metrics">
        <BorderlessMetric
          label="Submitted Jobs"
          value={counts?.total ?? 0}
          scope="CLIENT"
          tone="primary"
          sublabel={`Persisted in ${controllerInfo?.storeBackend ?? 'store'}`}
        />
        <BorderlessMetric
          label="Running Jobs"
          value={counts?.running ?? 0}
          scope="ACTIVE"
          tone="primary"
          sublabel={`${counts?.pending ?? 0} pending dispatch`}
        />
        <BorderlessMetric
          label="Completed / Failed"
          value={`${counts?.completed ?? 0} / ${counts?.failed ?? 0}`}
          scope="TERMINAL"
          tone="success"
          sublabel={`${counts?.cancelled ?? 0} cancelled`}
        />
        <BorderlessMetric
          label="Active Workers"
          value={controllerInfo?.hasObserverIdentity ? (clusterQuery.data?.activeWorkers ?? 0) : 'N/A'}
          scope="OPERATOR"
          tone={controllerInfo?.hasObserverIdentity ? 'secondary' : 'neutral'}
          sublabel={
            controllerInfo?.hasObserverIdentity
              ? `${clusterQuery.data?.availableSlots ?? 0} / ${clusterQuery.data?.totalSlots ?? 0} slots free`
              : 'Observer identity required'
          }
        />
      </section>

      {/* Integrated execution progress + concise unavailable host telemetry */}
      <section
        data-route-section
        style={{
          display: 'grid',
          gridTemplateColumns: 'repeat(auto-fit, minmax(300px, 1fr))',
          gap: '28px',
          alignItems: 'start',
        }}
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: '12px' }}>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'baseline' }}>
            <div>
              <h2 className="dash-section-title">Recent Job Task Progression</h2>
              <div style={{ fontSize: '12px', color: 'var(--text-muted)', marginTop: '2px' }}>
                Derived from authoritative {controllerInfo?.storeBackend ?? 'store'} task states
              </div>
            </div>
            <span className="font-display tabular-nums" style={{ fontSize: '24px', fontWeight: 600, color: 'var(--accent-primary)' }}>
              {progressPct}%
            </span>
          </div>
          <ProgressBar value={doneTasks} max={Math.max(1, totalTasks)} />
          <div className="font-mono" style={{ display: 'flex', flexWrap: 'wrap', gap: '18px', fontSize: '12px', color: 'var(--text-muted)' }}>
            <span>DONE: {doneTasks}</span>
            <span>IN-FLIGHT: {leasedTasks}</span>
            <span>QUEUED: {pendingTasks}</span>
          </div>
        </div>

        <div
          style={{
            paddingLeft: '16px',
            borderLeft: '2px solid var(--border-primary)',
            display: 'flex',
            flexDirection: 'column',
            gap: '6px',
          }}
        >
          <div style={{ display: 'flex', alignItems: 'center', gap: '10px' }}>
            <span className="font-mono" style={{ fontSize: '11px', letterSpacing: '0.05em', color: 'var(--text-subtle)' }}>
              HOST TELEMETRY
            </span>
            <StatusIndicator tone="neutral">UNAVAILABLE</StatusIndicator>
          </div>
          <div style={{ fontSize: '13px', color: 'var(--text-muted)', lineHeight: '19px' }}>
            CPU, GPU, memory, and network throughput are not exposed by the controller API. Only authoritative job,
            task, and slot states are reported.
          </div>
          <div className="font-mono" style={{ fontSize: '11.5px', color: 'var(--text-subtle)' }}>
            CPU: — · MEM: — · NET LATENCY: —
          </div>
        </div>
      </section>

      {/* Open-canvas Activity timeline + Cluster Capacity */}
      <section
        className="dash-section"
        data-route-section
        style={{
          display: 'grid',
          gridTemplateColumns: 'repeat(auto-fit, minmax(320px, 1fr))',
          gap: '32px',
          alignItems: 'start',
        }}
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: '14px' }}>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
            <h2 className="dash-section-title">Recent Activity</h2>
            <Link to="/app/events" style={{ textDecoration: 'none' }}>
              <ActionControl variant="underline-action" size="sm">
                All Events
              </ActionControl>
            </Link>
          </div>

          {activityQuery.isLoading ? (
            <OverviewSkeleton showMetrics={false} />
          ) : (activityQuery.data?.events.length ?? 0) === 0 ? (
            <div style={{ fontSize: '13px', color: 'var(--text-muted)' }}>No client activity recorded yet.</div>
          ) : (
            <div style={{ display: 'flex', flexDirection: 'column' }}>
              {activityQuery.data?.events.map((ev) => (
                <div
                  key={ev.eventId}
                  style={{
                    padding: '11px 0',
                    borderBottom: '1px solid var(--border-subtle)',
                    display: 'flex',
                    justifyContent: 'space-between',
                    alignItems: 'flex-start',
                    gap: '12px',
                  }}
                >
                  <div style={{ minWidth: 0 }}>
                    <div style={{ fontSize: '13.5px', fontWeight: 500 }}>{ev.summary}</div>
                    <div className="font-mono" style={{ fontSize: '11px', color: 'var(--text-subtle)', marginTop: '2px' }}>
                      {ev.timestamp ? new Date(ev.timestamp).toISOString().slice(11, 19) + ' UTC' : '—'} · {ev.source.toUpperCase()}
                    </div>
                  </div>
                  <StatusIndicator tone={stateToTone(ev.severity)}>
                    {ev.eventType.replace(/_/g, ' ')}
                  </StatusIndicator>
                </div>
              ))}
            </div>
          )}
        </div>

        <div style={{ display: 'flex', flexDirection: 'column', gap: '14px' }}>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
            <h2 className="dash-section-title">Cluster Capacity</h2>
            <Link to="/app/cluster" style={{ textDecoration: 'none' }}>
              <ActionControl variant="underline-action" size="sm">
                Open Map
              </ActionControl>
            </Link>
          </div>
          {!controllerInfo?.hasObserverIdentity ? (
            <div style={{ fontSize: '13px', color: 'var(--text-muted)' }}>
              Observer identity is not configured on this gateway. Cluster-wide worker topology requires an
              explicit <code className="font-mono">nexusgrid://observer/&lt;id&gt;</code> certificate.
            </div>
          ) : clusterQuery.isLoading ? (
            <OverviewSkeleton showMetrics={false} />
          ) : clusterQuery.data ? (
            <div style={{ display: 'flex', flexDirection: 'column', gap: '16px' }}>
              <div style={{ display: 'flex', gap: '28px', flexWrap: 'wrap' }}>
                <div>
                  <div className="font-mono" style={{ fontSize: '11px', color: 'var(--text-subtle)' }}>BUSY / IDLE</div>
                  <div className="font-display tabular-nums" style={{ fontSize: '22px', fontWeight: 600 }}>
                    {clusterQuery.data.busyWorkers} / {clusterQuery.data.idleWorkers}
                  </div>
                </div>
                <div style={{ paddingLeft: '24px', borderLeft: '1px solid var(--border-subtle)' }}>
                  <div className="font-mono" style={{ fontSize: '11px', color: 'var(--text-subtle)' }}>EXPIRED / UNAVAIL</div>
                  <div className="font-display tabular-nums" style={{ fontSize: '22px', fontWeight: 600 }}>
                    {clusterQuery.data.expiredWorkers} / {clusterQuery.data.unavailableWorkers}
                  </div>
                </div>
              </div>

              <div>
                <div className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)', marginBottom: '6px' }}>
                  SLOT OCCUPANCY ({clusterQuery.data.occupiedSlots} / {clusterQuery.data.totalSlots})
                </div>
                <ProgressBar value={clusterQuery.data.occupiedSlots} max={Math.max(1, clusterQuery.data.totalSlots)} />
              </div>

              <WorkerFanOutGroup workers={workersQuery.data?.workers ?? []} />
            </div>
          ) : null}
        </div>
      </section>

      {/* Borderless Client-Owned Jobs Ledger */}
      <section className="dash-section" data-route-section>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '14px' }}>
          <div>
            <h2 className="dash-section-title">Client-Owned Jobs</h2>
            <div style={{ fontSize: '12px', color: 'var(--text-muted)' }}>
              Latest jobs submitted by <code className="font-mono">{controllerInfo?.callerPrincipal ?? '—'}</code>
            </div>
          </div>
          <Link to="/app/jobs" style={{ textDecoration: 'none' }}>
            <ActionControl variant="underline-action" size="sm">
              Manage Jobs
            </ActionControl>
          </Link>
        </div>

        {jobsQuery.isLoading ? (
          <OverviewSkeleton />
        ) : recentJobs.length === 0 ? (
          <EmptyState
            title="No jobs submitted yet"
            description="Submit a count_primes_v1 workload to partition tasks across authenticated workers."
            action={
              <Link to="/app/jobs">
                <ActionControl variant="capsule-primary">Submit First Job</ActionControl>
              </Link>
            }
          />
        ) : (
          <div className="dash-ledger-wrap">
            <table className="dash-ledger-table">
              <thead>
                <tr>
                  <th>Job ID</th>
                  <th>Workload</th>
                  <th>State</th>
                  <th>Tasks</th>
                  <th>Result / Status</th>
                  <th style={{ textAlign: 'right' }}>Explorer</th>
                </tr>
              </thead>
              <tbody>
                {recentJobs.slice(0, 5).map((job) => (
                  <tr key={job.jobId}>
                    <td className="font-mono" style={{ color: 'var(--accent-primary)' }}>
                      {job.jobId}
                    </td>
                    <td className="font-mono">{job.workload}</td>
                    <td>
                      <StatusIndicator tone={stateToTone(job.state)}>{job.state}</StatusIndicator>
                    </td>
                    <td className="font-mono">
                      {job.progress.completedTasks} / {job.progress.totalTasks}
                    </td>
                    <td className="font-mono">
                      {job.primeCount !== undefined
                        ? `${job.primeCount.toLocaleString()} primes`
                        : job.failure
                          ? job.failure.message
                          : '—'}
                    </td>
                    <td style={{ textAlign: 'right' }}>
                      <Link to={`/app/jobs/${encodeURIComponent(job.jobId)}`}>
                        <ActionControl variant="corner-bracket" size="sm">
                          Inspect
                        </ActionControl>
                      </Link>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </div>
  );
};
