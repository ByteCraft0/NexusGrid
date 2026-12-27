import React, { useMemo, useState } from 'react';
import { Link, useParams } from 'react-router-dom';
import { motion } from 'motion/react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { ArrowLeft, XCircle } from 'lucide-react';
import { api } from '../api/client';
import { useTheme } from '../app/themeHooks';
import { useReportRouteLoading } from '../app/navigationLoadingHooks';
import type { TaskStatus } from '../types/api';
import { Badge, Button, Odometer, ProgressBar, StatusIndicator } from '../components/UI';
import { ActionControl } from '../components/controls/ControlSystem';
import { stateToTone } from '../components/uiTone';
import { Drawer, ErrorState } from '../components/Overlay';
import { JobDetailsSkeleton } from '../components/PageSkeletons';
import { useToast } from '../components/toastHooks';
import { LiveTaskVisualization } from '../components/LiveTaskVisualization';
import { CopyButton } from '../components/CopyButton';
import { TechnicalTooltip } from '../components/TechnicalTooltip';

export const JobDetailsPage: React.FC = () => {
  const { jobId = '' } = useParams();
  const queryClient = useQueryClient();
  const { refreshIntervalMs, reducedMotion } = useTheme();
  const { pushToast } = useToast();
  const [taskOffset, setTaskOffset] = useState(0);
  const [inspectedTask, setInspectedTask] = useState<TaskStatus | null>(null);

  const jobQuery = useQuery({
    queryKey: ['job-details', jobId, taskOffset],
    queryFn: ({ signal }) => api.getJob(jobId, { taskOffset, maxTasks: 50 }, signal),
    enabled: Boolean(jobId),
    refetchInterval: (q) => {
      const st = q.state.data?.state;
      if (st === 'completed' || st === 'failed' || st === 'cancelled') return false;
      return document.visibilityState === 'visible' ? refreshIntervalMs : false;
    },
  });

  const cancelMutation = useMutation({
    mutationFn: () => api.cancelJob(jobId),
    onSuccess: (res) => {
      pushToast({ tone: 'warning', title: 'Job cancelled', detail: res.jobId });
      void queryClient.invalidateQueries({ queryKey: ['job-details', jobId] });
      void queryClient.invalidateQueries({ queryKey: ['jobs'] });
    },
    onError: (err) => {
      pushToast({ tone: 'error', title: 'Cancel failed', detail: (err as Error).message });
    },
  });

  // Find an actual recovered task (non-completed attempt followed by completed attempt) from persisted history.
  const recoveredComparison = useMemo(() => {
    for (const t of jobQuery.data?.tasks ?? []) {
      if (t.attempts.length < 2) continue;
      const failed = t.attempts.find(
        (a) => a.state === 'expired' || a.state === 'failed' || a.state === 'revoked',
      );
      const recovered = t.attempts.find((a) => a.state === 'completed');
      if (failed && recovered) {
        return { task: t, failed, recovered };
      }
    }
    return null;
  }, [jobQuery.data]);

  useReportRouteLoading(jobQuery.isLoading, `job-details-${jobId}`, 'Retrieving execution details');

  if (jobQuery.isLoading) return <JobDetailsSkeleton />;
  if (jobQuery.isError) {
    return <ErrorState message={(jobQuery.error as Error).message} onRetry={() => void jobQuery.refetch()} />;
  }

  const job = jobQuery.data!;
  const isTerminal = job.state === 'completed' || job.state === 'failed' || job.state === 'cancelled';
  const retries = Math.max(0, job.progress.totalAttempts - job.progress.totalTasks);
  const progressPct =
    job.progress.totalTasks > 0
      ? Math.round((job.progress.completedTasks / job.progress.totalTasks) * 100)
      : 0;

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: '26px' }}>
      <div data-route-section style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: '10px' }}>
        <Link to="/app/jobs" state={{ selectedJobId: job.jobId }}>
          <ActionControl variant="underline-action" size="sm" icon={<ArrowLeft size={14} />}>
            Back to Jobs
          </ActionControl>
        </Link>

        <div style={{ display: 'flex', gap: '12px', alignItems: 'center' }}>
          <StatusIndicator tone={stateToTone(job.state)}>
            {isTerminal ? `TERMINAL · ${job.state.toUpperCase()}` : job.state.toUpperCase()}
          </StatusIndicator>
          {!isTerminal && (
            <ActionControl
              size="sm"
              variant="destructive"
              disabled={cancelMutation.isPending}
              icon={<XCircle size={13} />}
              onClick={() => cancelMutation.mutate()}
            >
              Cancel Job
            </ActionControl>
          )}
        </div>
      </div>

      {/* Open-canvas Header Summary (shared-element target from JobsPage) */}
      <div style={{ position: 'relative' }}>
        <motion.div
          layoutId={reducedMotion ? undefined : `job-summary-bg-${job.jobId}`}
          transition={{ duration: 0.24, ease: [0.22, 1, 0.36, 1] }}
          style={{
            position: 'absolute',
            inset: '-8px -12px',
            borderRadius: 'var(--radius-md)',
            backgroundColor: 'color-mix(in srgb, var(--bg-surface) 38%, transparent)',
            borderBottom: '1px solid var(--border-subtle)',
            pointerEvents: 'none',
            zIndex: 0,
          }}
        />
        <motion.div
          initial={reducedMotion ? false : { opacity: 0, y: 6 }}
          animate={{ opacity: 1, y: 0 }}
          transition={{ duration: 0.2, ease: [0.22, 1, 0.36, 1] }}
          style={{ position: 'relative', zIndex: 1, paddingBottom: '20px', display: 'flex', flexDirection: 'column', gap: '20px' }}
        >
          <div style={{ display: 'flex', flexWrap: 'wrap', justifyContent: 'space-between', alignItems: 'flex-end', gap: '20px' }}>
            <div>
              <div style={{ display: 'flex', alignItems: 'center', gap: '8px', marginBottom: '8px' }}>
                <Badge tone="primary">CLIENT-OWNED JOB</Badge>
                <Badge tone={stateToTone(job.state)}>{job.state}</Badge>
              </div>
              <div style={{ display: 'flex', alignItems: 'center', gap: '10px', flexWrap: 'wrap' }}>
                <h1 className="font-display" style={{ fontSize: 'clamp(26px, 3vw, 38px)', fontWeight: 700, letterSpacing: '-0.025em' }}>
                  {job.jobId}
                </h1>
                <CopyButton value={job.jobId} label="Copy ID" compact />
              </div>
              <div className="font-mono" style={{ fontSize: '12px', color: 'var(--text-muted)', marginTop: '6px', display: 'flex', alignItems: 'center', gap: '8px', flexWrap: 'wrap' }}>
                <TechnicalTooltip term="Idempotency key">
                  <span>request_id: {job.requestId}</span>
                </TechnicalTooltip>
                {job.requestId && <CopyButton value={job.requestId} label="Copy request_id" compact />}
                <span>· Submitted {job.createdAt ?? '—'}</span>
                {job.completedAt ? <span>· Completed {job.completedAt}</span> : null}
              </div>
            </div>

            <div style={{ textAlign: 'right' }}>
              <div className="font-mono" style={{ fontSize: '11px', letterSpacing: '0.06em', color: 'var(--text-subtle)' }}>
                {job.primeCount !== undefined ? (
                  <TechnicalTooltip term="Accepted aggregate">ACCEPTED AGGREGATE</TechnicalTooltip>
                ) : (
                  'JOB STATUS'
                )}
              </div>
              <div className="font-display tabular-nums" style={{ fontSize: 'clamp(26px, 3vw, 38px)', fontWeight: 700, color: 'var(--accent-primary)', lineHeight: 1.1 }}>
                {job.primeCount !== undefined ? (
                  <>
                    <Odometer value={job.primeCount} /> primes
                  </>
                ) : job.failure ? (
                  job.failure.code
                ) : (
                  `${job.progress.completedTasks} / ${job.progress.totalTasks} tasks`
                )}
              </div>
            </div>
          </div>

          <div className="dash-metric-strip" style={{ borderTop: '1px solid var(--border-subtle)', paddingTop: '16px' }}>
            <div className="dash-metric-cell">
              <span className="font-mono dash-metric-label">WORKLOAD</span>
              <span className="font-mono" style={{ fontSize: '15px', fontWeight: 600 }}>{job.workload}</span>
            </div>
            <div className="dash-metric-cell">
              <span className="font-mono dash-metric-label">RANGE</span>
              <span className="font-mono" style={{ fontSize: '15px', fontWeight: 600 }}>
                {job.rangeStart !== undefined && job.rangeEnd !== undefined
                  ? `${job.rangeStart.toLocaleString()} → ${job.rangeEnd.toLocaleString()}`
                  : '—'}
              </span>
            </div>
            <div className="dash-metric-cell">
              <span className="font-mono dash-metric-label">CHUNK SIZE</span>
              <span className="font-mono" style={{ fontSize: '15px', fontWeight: 600 }}>
                {job.chunkSize ? `${job.chunkSize.toLocaleString()} (${job.progress.totalTasks} tasks)` : '—'}
              </span>
            </div>
            <div className="dash-metric-cell">
              <span className="font-mono dash-metric-label">ATTEMPTS / RETRIES</span>
              <span className="font-mono" style={{ fontSize: '15px', fontWeight: 600 }}>
                {job.progress.totalAttempts} total ({retries} extra)
              </span>
            </div>
          </div>

          <div>
            <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: '12px', marginBottom: '8px' }} className="font-mono">
              <span style={{ color: 'var(--text-muted)' }}>
                EXECUTION JOURNEY · {job.progress.completedTasks} / {job.progress.totalTasks} TASKS ACCEPTED
              </span>
              <span style={{ color: 'var(--accent-primary)', fontWeight: 600 }}>{progressPct}%</span>
            </div>
            <ProgressBar
              value={job.progress.completedTasks}
              max={Math.max(1, job.progress.totalTasks)}
              tone={job.state === 'failed' ? 'error' : 'primary'}
            />
          </div>
        </motion.div>
      </div>

      {/* Signature Failed-Attempt vs. Recovered-Attempt Comparison (only when real history exists) */}
      {recoveredComparison && (
        <section className="dash-section" data-route-section>
          <div style={{ display: 'flex', flexWrap: 'wrap', justifyContent: 'space-between', alignItems: 'baseline', gap: '10px', marginBottom: '16px' }}>
            <div>
              <div className="font-mono" style={{ fontSize: '11px', color: 'var(--status-warning)' }}>
                LEASE EXPIRY &amp; RECOVERY COMPARISON · {recoveredComparison.task.taskId}
              </div>
              <h2 className="dash-section-title" style={{ marginTop: '4px' }}>
                Original Failed Attempt vs. Recovered Attempt
              </h2>
            </div>
            {recoveredComparison.task.rangeStart !== undefined && (
              <span className="font-mono" style={{ fontSize: '12px', color: 'var(--text-muted)' }}>
                Partition [{recoveredComparison.task.rangeStart.toLocaleString()} .. {recoveredComparison.task.rangeEnd?.toLocaleString()}]
              </span>
            )}
          </div>

          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(260px, 1fr))', gap: '24px' }}>
            <div style={{ paddingLeft: '16px', borderLeft: '3px solid var(--status-error)' }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', marginBottom: '8px' }}>
                <span className="font-mono" style={{ fontSize: '12.5px', fontWeight: 600 }}>
                  Attempt #{recoveredComparison.failed.attemptNumber} · {recoveredComparison.failed.workerId}
                </span>
                <Badge tone="error">{recoveredComparison.failed.state.toUpperCase()}</Badge>
              </div>
              <div className="font-mono" style={{ fontSize: '12px', color: 'var(--text-muted)', lineHeight: '21px' }}>
                <div>Assigned: {recoveredComparison.failed.createdAt ?? '—'}</div>
                <div>Lease Expired: {recoveredComparison.failed.leaseExpiresAt ?? '—'}</div>
                <div>Reason: {recoveredComparison.failed.failure?.code ?? recoveredComparison.failed.state}</div>
                <div>Output: Discarded (uncommitted)</div>
              </div>
            </div>

            <div style={{ paddingLeft: '16px', borderLeft: '3px solid var(--status-success)' }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', marginBottom: '8px' }}>
                <span className="font-mono" style={{ fontSize: '12.5px', fontWeight: 600 }}>
                  Attempt #{recoveredComparison.recovered.attemptNumber} · {recoveredComparison.recovered.workerId}
                </span>
                <Badge tone="success">RECOVERED · DONE</Badge>
              </div>
              <div className="font-mono" style={{ fontSize: '12px', color: 'var(--text-muted)', lineHeight: '21px' }}>
                <div>Re-leased: {recoveredComparison.recovered.createdAt ?? '—'}</div>
                <div>Completed: {recoveredComparison.recovered.completedAt ?? '—'}</div>
                <div>Accepted Output: {recoveredComparison.recovered.primeCount?.toLocaleString() ?? '—'} primes</div>
              </div>
            </div>
          </div>
        </section>
      )}

      <LiveTaskVisualization job={job} onInspectTask={setInspectedTask} />

      {/* Minimal Borderless Tasks & Attempts Table */}
      <section className="dash-section" data-route-section>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '14px' }}>
          <h2 className="dash-section-title">Tasks &amp; Attempts</h2>
          <span className="font-mono" style={{ fontSize: '12px', color: 'var(--text-muted)' }}>
            Click row to inspect attempt history
          </span>
        </div>

        <div className="dash-ledger-wrap">
          <table className="dash-ledger-table">
            <thead>
              <tr>
                <th>Task</th>
                <th>Range</th>
                <th>Worker</th>
                <th>Attempts</th>
                <th>Result</th>
                <th>State</th>
              </tr>
            </thead>
            <tbody>
              {job.tasks.map((t) => (
                <tr
                  key={t.taskId}
                  className={inspectedTask?.taskId === t.taskId ? 'selected' : ''}
                  onClick={() => setInspectedTask(t)}
                  style={{ cursor: 'pointer' }}
                >
                  <td className="font-mono" style={{ color: 'var(--accent-primary)' }}>{t.taskId}</td>
                  <td className="font-mono">
                    {t.rangeStart !== undefined && t.rangeEnd !== undefined
                      ? `${t.rangeStart.toLocaleString()}..${t.rangeEnd.toLocaleString()}`
                      : '—'}
                  </td>
                  <td className="font-mono">{t.workerId || '—'}</td>
                  <td className="font-mono">
                    {t.attemptCount}
                    {t.attemptCount > 1 ? ` (${t.attemptCount - 1} retry)` : ''}
                  </td>
                  <td className="font-mono">
                    {t.primeCount !== undefined ? t.primeCount.toLocaleString() : '—'}
                  </td>
                  <td>
                    <Badge tone={stateToTone(t.state)}>{t.state}</Badge>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>

        {(taskOffset > 0 || job.tasksTruncated) && (
          <div style={{ display: 'flex', justifyContent: 'flex-end', gap: '8px', marginTop: '14px' }}>
            <Button size="sm" variant="secondary" disabled={taskOffset === 0} onClick={() => setTaskOffset((o) => Math.max(0, o - 50))}>
              Prev Tasks
            </Button>
            <Button size="sm" variant="secondary" disabled={!job.tasksTruncated} onClick={() => setTaskOffset(job.nextTaskOffset)}>
              Next Tasks
            </Button>
          </div>
        )}
      </section>

      {/* Task Inspection Drawer */}
      <Drawer
        open={Boolean(inspectedTask)}
        onClose={() => setInspectedTask(null)}
        title={inspectedTask?.taskId ?? ''}
        subtitle="TASK INSPECTION DRAWER"
      >
        {inspectedTask && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: '16px' }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
              <span className="font-mono" style={{ fontSize: '12px', color: 'var(--text-muted)' }}>State</span>
              <Badge tone={stateToTone(inspectedTask.state)}>{inspectedTask.state}</Badge>
            </div>
            <div className="font-mono" style={{ fontSize: '12px', lineHeight: '22px' }}>
              <div>
                Partition:{' '}
                {inspectedTask.rangeStart !== undefined
                  ? `[${inspectedTask.rangeStart.toLocaleString()} .. ${inspectedTask.rangeEnd?.toLocaleString()}]`
                  : '—'}
              </div>
              <div>
                Accepted Output:{' '}
                {inspectedTask.primeCount !== undefined
                  ? `${inspectedTask.primeCount.toLocaleString()} primes`
                  : 'Pending / None'}
              </div>
            </div>

            <div style={{ paddingTop: '14px', borderTop: '1px solid var(--border-subtle)' }}>
              <div className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)', marginBottom: '10px' }}>
                ATTEMPT HISTORY ({inspectedTask.attempts.length})
              </div>
              <div style={{ display: 'flex', flexDirection: 'column', gap: '10px' }}>
                {inspectedTask.attempts.map((a) => (
                  <div
                    key={a.attemptId}
                    style={{
                      paddingLeft: '12px',
                      borderLeft: `2px solid ${a.state === 'completed' ? 'var(--status-success)' : a.state === 'expired' || a.state === 'failed' ? 'var(--status-error)' : 'var(--border-primary)'}`,
                    }}
                  >
                    <div style={{ display: 'flex', justifyContent: 'space-between', marginBottom: '4px' }}>
                      <span className="font-mono" style={{ fontSize: '12px', fontWeight: 600 }}>
                        Attempt #{a.attemptNumber} · {a.workerId}
                      </span>
                      <Badge tone={stateToTone(a.state)}>{a.state}</Badge>
                    </div>
                    <div className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)', lineHeight: '18px' }}>
                      <div>Principal: {a.principalId}</div>
                      <div>Created: {a.createdAt ?? '—'}</div>
                      {a.completedAt && <div>Ended: {a.completedAt}</div>}
                      {a.failure && <div style={{ color: 'var(--status-error)' }}>Failure: {a.failure.code} — {a.failure.message}</div>}
                    </div>
                  </div>
                ))}
              </div>
            </div>
          </div>
        )}
      </Drawer>
    </div>
  );
};
