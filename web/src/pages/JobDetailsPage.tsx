import React, { useMemo, useState } from 'react';
import { Link, useParams } from 'react-router-dom';
import { motion } from 'motion/react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { ArrowLeft, XCircle } from 'lucide-react';
import { api } from '../api/client';
import { useTheme } from '../app/themeHooks';
import type { TaskStatus } from '../types/api';
import { Badge, Button, Card, ProgressBar } from '../components/UI';
import { stateToTone } from '../components/uiTone';
import { Drawer, ErrorState, LoadingSkeleton } from '../components/Overlay';
import { useToast } from '../components/toastHooks';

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

  if (jobQuery.isLoading) return <LoadingSkeleton rows={6} />;
  if (jobQuery.isError) {
    return <ErrorState message={(jobQuery.error as Error).message} onRetry={() => void jobQuery.refetch()} />;
  }

  const job = jobQuery.data!;
  const isTerminal = job.state === 'completed' || job.state === 'failed' || job.state === 'cancelled';
  const retries = Math.max(0, job.progress.totalAttempts - job.progress.totalTasks);

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: '18px' }}>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: '10px' }}>
        <Link to="/app/jobs" state={{ selectedJobId: job.jobId }}>
          <Button size="sm" variant="secondary">
            <ArrowLeft size={14} /> Back to Jobs
          </Button>
        </Link>

        <div style={{ display: 'flex', gap: '8px', alignItems: 'center' }}>
          <Badge tone={stateToTone(job.state)}>
            {isTerminal ? `TERMINAL · ${job.state.toUpperCase()}` : job.state.toUpperCase()}
          </Badge>
          {!isTerminal && (
            <Button
              size="sm"
              variant="danger"
              disabled={cancelMutation.isPending}
              onClick={() => cancelMutation.mutate()}
            >
              <XCircle size={13} /> Cancel Job
            </Button>
          )}
        </div>
      </div>

      {/* Header Summary Card (shared-element target from JobsPage) */}
      <div style={{ position: 'relative' }}>
        <motion.div
          layoutId={reducedMotion ? undefined : `job-summary-bg-${job.jobId}`}
          transition={{ duration: 0.22, ease: [0.22, 1, 0.36, 1] }}
          className="tech-frame tech-brackets"
          style={{
            position: 'absolute',
            inset: 0,
            pointerEvents: 'none',
            zIndex: 0,
          }}
        />
        <motion.div
          initial={reducedMotion ? false : { opacity: 0, y: 4 }}
          animate={{ opacity: 1, y: 0 }}
          transition={{ duration: 0.18, ease: [0.22, 1, 0.36, 1] }}
          style={{ position: 'relative', zIndex: 1, padding: '16px' }}
        >
        <div style={{ display: 'flex', flexWrap: 'wrap', justifyContent: 'space-between', gap: '16px', marginBottom: '16px' }}>
          <div>
            <div style={{ display: 'flex', alignItems: 'center', gap: '8px', marginBottom: '6px' }}>
              <Badge tone="primary">CLIENT-OWNED JOB</Badge>
              <Badge tone={stateToTone(job.state)}>{job.state}</Badge>
            </div>
            <h1
              className="font-display"
              style={{ fontSize: '26px', fontWeight: 700 }}
            >
              {job.jobId}
            </h1>
            <div className="font-mono" style={{ fontSize: '12px', color: 'var(--text-muted)', marginTop: '4px' }}>
              request_id: {job.requestId} · Submitted {job.createdAt ?? '—'}
              {job.completedAt ? ` · Completed ${job.completedAt}` : ''}
            </div>
          </div>

          <div style={{ textAlign: 'right' }}>
            <div className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)' }}>
              {job.primeCount !== undefined ? 'ACCEPTED AGGREGATE' : 'JOB STATUS'}
            </div>
            <div className="font-display tabular-nums" style={{ fontSize: '26px', fontWeight: 700, color: 'var(--accent-primary)' }}>
              {job.primeCount !== undefined
                ? `${job.primeCount.toLocaleString()} primes`
                : job.failure
                  ? job.failure.code
                  : `${job.progress.completedTasks} / ${job.progress.totalTasks} tasks`}
            </div>
          </div>
        </div>

        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(170px, 1fr))', gap: '10px', marginBottom: '16px' }}>
          <div style={{ padding: '10px', border: '1px solid var(--border-subtle)', borderRadius: '4px' }}>
            <div className="font-mono" style={{ fontSize: '10px', color: 'var(--text-muted)' }}>WORKLOAD</div>
            <div className="font-mono" style={{ fontSize: '13px', marginTop: '2px' }}>{job.workload}</div>
          </div>
          <div style={{ padding: '10px', border: '1px solid var(--border-subtle)', borderRadius: '4px' }}>
            <div className="font-mono" style={{ fontSize: '10px', color: 'var(--text-muted)' }}>RANGE</div>
            <div className="font-mono" style={{ fontSize: '13px', marginTop: '2px' }}>
              {job.rangeStart !== undefined && job.rangeEnd !== undefined
                ? `${job.rangeStart.toLocaleString()} → ${job.rangeEnd.toLocaleString()}`
                : '—'}
            </div>
          </div>
          <div style={{ padding: '10px', border: '1px solid var(--border-subtle)', borderRadius: '4px' }}>
            <div className="font-mono" style={{ fontSize: '10px', color: 'var(--text-muted)' }}>CHUNK SIZE</div>
            <div className="font-mono" style={{ fontSize: '13px', marginTop: '2px' }}>
              {job.chunkSize ? `${job.chunkSize.toLocaleString()} (${job.progress.totalTasks} tasks)` : '—'}
            </div>
          </div>
          <div style={{ padding: '10px', border: '1px solid var(--border-subtle)', borderRadius: '4px' }}>
            <div className="font-mono" style={{ fontSize: '10px', color: 'var(--text-muted)' }}>ATTEMPTS / RETRIES</div>
            <div className="font-mono" style={{ fontSize: '13px', marginTop: '2px' }}>
              {job.progress.totalAttempts} total ({retries} extra)
            </div>
          </div>
        </div>

        <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: '12px', marginBottom: '6px' }} className="font-mono">
          <span style={{ color: 'var(--text-muted)' }}>
            OVERALL PROGRESS · {job.progress.completedTasks} / {job.progress.totalTasks} TASKS ACCEPTED
          </span>
          <span style={{ color: 'var(--accent-primary)' }}>
            {job.progress.totalTasks > 0
              ? Math.round((job.progress.completedTasks / job.progress.totalTasks) * 100)
              : 0}%
          </span>
        </div>
        <ProgressBar
          value={job.progress.completedTasks}
          max={Math.max(1, job.progress.totalTasks)}
          tone={job.state === 'failed' ? 'error' : 'primary'}
        />
        </motion.div>
      </div>

      {/* Signature Failed-Attempt vs. Recovered-Attempt Comparison (only when real history exists) */}
      {recoveredComparison && (
        <Card>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '12px' }}>
            <div>
              <div className="font-mono" style={{ fontSize: '11px', color: 'var(--status-warning)' }}>
                LEASE EXPIRY & RECOVERY COMPARISON · {recoveredComparison.task.taskId}
              </div>
              <h2 className="font-display" style={{ fontSize: '18px', fontWeight: 600 }}>
                Original Failed Attempt vs. Recovered Attempt
              </h2>
            </div>
            {recoveredComparison.task.rangeStart !== undefined && (
              <span className="font-mono" style={{ fontSize: '12px', color: 'var(--text-muted)' }}>
                Partition [{recoveredComparison.task.rangeStart.toLocaleString()} .. {recoveredComparison.task.rangeEnd?.toLocaleString()}]
              </span>
            )}
          </div>

          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(260px, 1fr))', gap: '12px' }}>
            <div style={{ padding: '14px', borderRadius: '4px', border: '1px solid rgba(239, 68, 68, 0.5)', backgroundColor: 'var(--bg-canvas)' }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', marginBottom: '8px' }}>
                <span className="font-mono" style={{ fontSize: '12px', fontWeight: 600 }}>
                  Attempt #{recoveredComparison.failed.attemptNumber} · {recoveredComparison.failed.workerId}
                </span>
                <Badge tone="error">{recoveredComparison.failed.state.toUpperCase()}</Badge>
              </div>
              <div className="font-mono" style={{ fontSize: '12px', color: 'var(--text-muted)', lineHeight: '20px' }}>
                <div>Assigned: {recoveredComparison.failed.createdAt ?? '—'}</div>
                <div>Lease Expired: {recoveredComparison.failed.leaseExpiresAt ?? '—'}</div>
                <div>Reason: {recoveredComparison.failed.failure?.code ?? recoveredComparison.failed.state}</div>
                <div>Output: Discarded (uncommitted)</div>
              </div>
            </div>

            <div style={{ padding: '14px', borderRadius: '4px', border: '1px solid rgba(16, 185, 129, 0.5)', backgroundColor: 'var(--bg-canvas)' }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', marginBottom: '8px' }}>
                <span className="font-mono" style={{ fontSize: '12px', fontWeight: 600 }}>
                  Attempt #{recoveredComparison.recovered.attemptNumber} · {recoveredComparison.recovered.workerId}
                </span>
                <Badge tone="success">RECOVERED · DONE</Badge>
              </div>
              <div className="font-mono" style={{ fontSize: '12px', color: 'var(--text-muted)', lineHeight: '20px' }}>
                <div>Re-leased: {recoveredComparison.recovered.createdAt ?? '—'}</div>
                <div>Completed: {recoveredComparison.recovered.completedAt ?? '—'}</div>
                <div>Accepted Output: {recoveredComparison.recovered.primeCount?.toLocaleString() ?? '—'} primes</div>
              </div>
            </div>
          </div>
        </Card>
      )}

      {/* Tasks & Attempts Table */}
      <Card>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '12px' }}>
          <h2 className="font-display" style={{ fontSize: '16px', fontWeight: 600 }}>
            Tasks & Attempts
          </h2>
          <span className="font-mono" style={{ fontSize: '12px', color: 'var(--text-muted)' }}>
            Click row to inspect attempt history
          </span>
        </div>

        <div style={{ overflowX: 'auto' }}>
          <table style={{ width: '100%', borderCollapse: 'collapse', fontSize: '13px' }}>
            <thead>
              <tr className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)', textAlign: 'left', borderBottom: '1px solid var(--border-primary)' }}>
                <th style={{ padding: '8px' }}>TASK</th>
                <th style={{ padding: '8px' }}>RANGE</th>
                <th style={{ padding: '8px' }}>WORKER</th>
                <th style={{ padding: '8px' }}>ATTEMPTS</th>
                <th style={{ padding: '8px' }}>RESULT</th>
                <th style={{ padding: '8px' }}>STATE</th>
              </tr>
            </thead>
            <tbody>
              {job.tasks.map((t) => (
                <tr
                  key={t.taskId}
                  onClick={() => setInspectedTask(t)}
                  style={{
                    borderBottom: '1px solid var(--border-subtle)',
                    cursor: 'pointer',
                    backgroundColor: inspectedTask?.taskId === t.taskId ? 'var(--bg-elevated)' : 'transparent',
                  }}
                >
                  <td className="font-mono" style={{ padding: '10px 8px', color: 'var(--accent-primary)' }}>
                    {t.taskId}
                  </td>
                  <td className="font-mono" style={{ padding: '10px 8px' }}>
                    {t.rangeStart !== undefined && t.rangeEnd !== undefined
                      ? `${t.rangeStart.toLocaleString()}..${t.rangeEnd.toLocaleString()}`
                      : '—'}
                  </td>
                  <td className="font-mono" style={{ padding: '10px 8px' }}>{t.workerId || '—'}</td>
                  <td className="font-mono" style={{ padding: '10px 8px' }}>
                    {t.attemptCount}
                    {t.attemptCount > 1 ? ` (${t.attemptCount - 1} retry)` : ''}
                  </td>
                  <td className="font-mono" style={{ padding: '10px 8px' }}>
                    {t.primeCount !== undefined ? t.primeCount.toLocaleString() : '—'}
                  </td>
                  <td style={{ padding: '10px 8px' }}>
                    <Badge tone={stateToTone(t.state)}>{t.state}</Badge>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>

        {(taskOffset > 0 || job.tasksTruncated) && (
          <div style={{ display: 'flex', justifyContent: 'flex-end', gap: '8px', marginTop: '12px' }}>
            <Button size="sm" variant="secondary" disabled={taskOffset === 0} onClick={() => setTaskOffset((o) => Math.max(0, o - 50))}>
              Prev Tasks
            </Button>
            <Button size="sm" variant="secondary" disabled={!job.tasksTruncated} onClick={() => setTaskOffset(job.nextTaskOffset)}>
              Next Tasks
            </Button>
          </div>
        )}
      </Card>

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

            <div>
              <div className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)', marginBottom: '8px' }}>
                ATTEMPT HISTORY ({inspectedTask.attempts.length})
              </div>
              <div style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
                {inspectedTask.attempts.map((a) => (
                  <div
                    key={a.attemptId}
                    style={{
                      padding: '10px 12px',
                      border: '1px solid var(--border-primary)',
                      borderRadius: '4px',
                      backgroundColor: 'var(--bg-canvas)',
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
