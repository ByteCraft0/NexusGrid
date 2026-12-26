import React from 'react';
import { Link, useOutletContext } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { RefreshCw, ArrowRight } from 'lucide-react';
import { api } from '../api/client';
import { useTheme } from '../app/themeHooks';
import type { ControllerInfo } from '../types/api';
import { Badge, Button, Card, MetricCard, ProgressBar } from '../components/UI';
import { WorkerFanOutGroup } from '../components/WorkerFanOutGroup';
import { stateToTone } from '../components/uiTone';
import { EmptyState, ErrorState, LoadingSkeleton } from '../components/Overlay';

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
    <div style={{ display: 'flex', flexDirection: 'column', gap: '20px' }}>
      <h1 className="sr-only">Cluster &amp; Client Overview</h1>
      {/* Scope Banner */}
      <Card style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: '12px', padding: '12px 16px' }}>
        <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: '10px', fontSize: '13px' }}>
          <Badge tone="primary">CLIENT VIEW</Badge>
          <span>
            Showing jobs owned by <code className="font-mono">{controllerInfo?.callerPrincipal ?? '—'}</code>.
            {controllerInfo?.hasObserverIdentity
              ? ' Worker & cluster panels reflect authorized observer read-only scope.'
              : ' Observer identity not configured.'}
          </span>
        </div>
        <div style={{ display: 'flex', alignItems: 'center', gap: '10px' }}>
          <span className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)' }}>
            Synced {lastSync}
          </span>
          <Button size="sm" variant="secondary" onClick={handleRefreshAll}>
            <RefreshCw size={13} /> Refresh
          </Button>
        </div>
      </Card>

      {jobsQuery.isError && (
        <ErrorState
          kind="disconnected"
          title="Controller query failed"
          message={(jobsQuery.error as Error).message}
          onRetry={() => void jobsQuery.refetch()}
        />
      )}

      {/* Top 4 Metric Cards */}
      <div className="overview-metrics-grid">
        <MetricCard
          label="Submitted Jobs"
          value={counts?.total ?? 0}
          scope="CLIENT"
          tone="primary"
          sublabel={`Persisted in ${controllerInfo?.storeBackend ?? 'store'}`}
        />
        <MetricCard
          label="Running Jobs"
          value={counts?.running ?? 0}
          scope="ACTIVE"
          tone="primary"
          sublabel={`${counts?.pending ?? 0} pending dispatch`}
        />
        <MetricCard
          label="Completed / Failed"
          value={`${counts?.completed ?? 0} / ${counts?.failed ?? 0}`}
          scope="TERMINAL"
          tone="success"
          sublabel={`${counts?.cancelled ?? 0} cancelled`}
        />
        <MetricCard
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
      </div>

      {/* Task Progression + Honest Unavailable Telemetry */}
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(300px, 1fr))', gap: '14px' }}>
        <Card style={{ display: 'flex', flexDirection: 'column', gap: '12px' }}>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
            <div>
              <h2 className="font-display" style={{ fontSize: '15px', fontWeight: 600 }}>
                Recent Job Task Progression
              </h2>
              <div style={{ fontSize: '12px', color: 'var(--text-muted)' }}>
                Derived from authoritative {controllerInfo?.storeBackend ?? 'store'} task states
              </div>
            </div>
            <span className="font-mono" style={{ fontSize: '14px', fontWeight: 600, color: 'var(--accent-primary)' }}>
              {progressPct}%
            </span>
          </div>
          <ProgressBar value={doneTasks} max={Math.max(1, totalTasks)} />
          <div className="font-mono" style={{ display: 'flex', flexWrap: 'wrap', gap: '16px', fontSize: '12px', color: 'var(--text-muted)' }}>
            <span>DONE: {doneTasks}</span>
            <span>IN-FLIGHT: {leasedTasks}</span>
            <span>QUEUED: {pendingTasks}</span>
          </div>
        </Card>

        <Card style={{ display: 'flex', flexDirection: 'column', gap: '10px' }}>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
            <span className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)' }}>
              HOST RESOURCE TELEMETRY
            </span>
            <Badge tone="neutral">UNAVAILABLE</Badge>
          </div>
          <div style={{ fontSize: '13px', color: 'var(--text-muted)' }}>
            CPU, GPU, memory, and network throughput are not exposed by the Phase 06 controller API. Only
            authoritative job, task, and slot states are displayed.
          </div>
          <div className="font-mono" style={{ fontSize: '12px', color: 'var(--text-muted)' }}>
            CPU: — · MEM: — · NET LATENCY: —
          </div>
        </Card>
      </div>

      {/* Activity + Cluster Preview */}
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(320px, 1fr))', gap: '14px' }}>
        <Card style={{ display: 'flex', flexDirection: 'column', gap: '12px' }}>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
            <h2 className="font-display" style={{ fontSize: '15px', fontWeight: 600 }}>
              Recent Activity
            </h2>
            <Link to="/app/events" className="font-mono" style={{ fontSize: '12px', color: 'var(--accent-primary)', display: 'inline-flex', alignItems: 'center', gap: '4px' }}>
              All Events <ArrowRight size={12} />
            </Link>
          </div>
          {activityQuery.isLoading ? (
            <LoadingSkeleton rows={3} />
          ) : (activityQuery.data?.events.length ?? 0) === 0 ? (
            <div style={{ fontSize: '13px', color: 'var(--text-muted)' }}>No client activity recorded yet.</div>
          ) : (
            <div style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
              {activityQuery.data?.events.map((ev) => (
                <div
                  key={ev.eventId}
                  style={{
                    padding: '10px 12px',
                    border: '1px solid var(--border-subtle)',
                    borderRadius: '4px',
                    display: 'flex',
                    justifyContent: 'space-between',
                    alignItems: 'flex-start',
                    gap: '10px',
                  }}
                >
                  <div>
                    <div style={{ fontSize: '13px', fontWeight: 500 }}>{ev.summary}</div>
                    <div className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)', marginTop: '2px' }}>
                      {ev.timestamp ? new Date(ev.timestamp).toISOString().slice(11, 19) + ' UTC' : '—'} · {ev.source.toUpperCase()}
                    </div>
                  </div>
                  <Badge tone={stateToTone(ev.severity)}>{ev.eventType.replace(/_/g, ' ')}</Badge>
                </div>
              ))}
            </div>
          )}
        </Card>

        <Card style={{ display: 'flex', flexDirection: 'column', gap: '12px' }}>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
            <h2 className="font-display" style={{ fontSize: '15px', fontWeight: 600 }}>
              Cluster Capacity
            </h2>
            <Link to="/app/cluster" className="font-mono" style={{ fontSize: '12px', color: 'var(--accent-primary)', display: 'inline-flex', alignItems: 'center', gap: '4px' }}>
              Open Map <ArrowRight size={12} />
            </Link>
          </div>
          {!controllerInfo?.hasObserverIdentity ? (
            <div style={{ fontSize: '13px', color: 'var(--text-muted)' }}>
              Observer identity is not configured on this gateway. Cluster-wide worker topology requires an
              explicit <code className="font-mono">nexusgrid://observer/&lt;id&gt;</code> certificate.
            </div>
          ) : clusterQuery.isLoading ? (
            <LoadingSkeleton rows={3} />
          ) : clusterQuery.data ? (
            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(2, 1fr)', gap: '10px' }}>
              <div style={{ padding: '10px', border: '1px solid var(--border-subtle)', borderRadius: '4px' }}>
                <div className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)' }}>BUSY / IDLE</div>
                <div className="font-mono" style={{ fontSize: '18px', fontWeight: 600 }}>
                  {clusterQuery.data.busyWorkers} / {clusterQuery.data.idleWorkers}
                </div>
              </div>
              <div style={{ padding: '10px', border: '1px solid var(--border-subtle)', borderRadius: '4px' }}>
                <div className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)' }}>EXPIRED / UNAVAIL</div>
                <div className="font-mono" style={{ fontSize: '18px', fontWeight: 600 }}>
                  {clusterQuery.data.expiredWorkers} / {clusterQuery.data.unavailableWorkers}
                </div>
              </div>
              <div style={{ padding: '10px', border: '1px solid var(--border-subtle)', borderRadius: '4px', gridColumn: '1 / -1' }}>
                <div className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)', marginBottom: '6px' }}>
                  SLOT OCCUPANCY ({clusterQuery.data.occupiedSlots} / {clusterQuery.data.totalSlots})
                </div>
                <ProgressBar value={clusterQuery.data.occupiedSlots} max={Math.max(1, clusterQuery.data.totalSlots)} />
              </div>
              <div style={{ gridColumn: '1 / -1' }}>
                <WorkerFanOutGroup workers={workersQuery.data?.workers ?? []} />
              </div>
            </div>
          ) : null}
        </Card>
      </div>

      {/* Client-Owned Jobs */}
      <Card>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '12px' }}>
          <div>
            <h2 className="font-display" style={{ fontSize: '15px', fontWeight: 600 }}>
              Client-Owned Jobs
            </h2>
            <div style={{ fontSize: '12px', color: 'var(--text-muted)' }}>
              Latest jobs submitted by <code className="font-mono">{controllerInfo?.callerPrincipal ?? '—'}</code>
            </div>
          </div>
          <Link to="/app/jobs" className="font-mono" style={{ fontSize: '12px', color: 'var(--accent-primary)', display: 'inline-flex', alignItems: 'center', gap: '4px' }}>
            Manage Jobs <ArrowRight size={12} />
          </Link>
        </div>

        {jobsQuery.isLoading ? (
          <LoadingSkeleton rows={4} />
        ) : recentJobs.length === 0 ? (
          <EmptyState
            title="No jobs submitted yet"
            description="Submit a count_primes_v1 workload to partition tasks across authenticated workers."
            action={
              <Link to="/app/jobs">
                <Button variant="primary">Submit First Job</Button>
              </Link>
            }
          />
        ) : (
          <div style={{ overflowX: 'auto' }}>
            <table style={{ width: '100%', borderCollapse: 'collapse', fontSize: '13px' }}>
              <thead>
                <tr className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)', textAlign: 'left', borderBottom: '1px solid var(--border-primary)' }}>
                  <th style={{ padding: '8px 10px' }}>JOB ID</th>
                  <th style={{ padding: '8px 10px' }}>WORKLOAD</th>
                  <th style={{ padding: '8px 10px' }}>STATE</th>
                  <th style={{ padding: '8px 10px' }}>TASKS</th>
                  <th style={{ padding: '8px 10px' }}>RESULT / STATUS</th>
                  <th style={{ padding: '8px 10px', textAlign: 'right' }}>EXPLORER</th>
                </tr>
              </thead>
              <tbody>
                {recentJobs.slice(0, 5).map((job) => (
                  <tr key={job.jobId} style={{ borderBottom: '1px solid var(--border-subtle)' }}>
                    <td className="font-mono" style={{ padding: '10px', color: 'var(--accent-primary)' }}>
                      {job.jobId}
                    </td>
                    <td className="font-mono" style={{ padding: '10px' }}>{job.workload}</td>
                    <td style={{ padding: '10px' }}>
                      <Badge tone={stateToTone(job.state)}>{job.state}</Badge>
                    </td>
                    <td className="font-mono" style={{ padding: '10px' }}>
                      {job.progress.completedTasks} / {job.progress.totalTasks}
                    </td>
                    <td className="font-mono" style={{ padding: '10px' }}>
                      {job.primeCount !== undefined
                        ? `${job.primeCount.toLocaleString()} primes`
                        : job.failure
                          ? job.failure.message
                          : '—'}
                    </td>
                    <td style={{ padding: '10px', textAlign: 'right' }}>
                      <Link to={`/app/jobs/${encodeURIComponent(job.jobId)}`} className="font-mono" style={{ color: 'var(--accent-primary)', fontSize: '12px' }}>
                        Inspect →
                      </Link>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Card>
    </div>
  );
};
