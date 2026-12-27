import React, { useEffect, useMemo, useRef, useState } from 'react';
import { Link } from 'react-router-dom';
import { AnimatePresence, motion } from 'motion/react';
import { useQuery } from '@tanstack/react-query';
import {
  Activity,
  AlertTriangle,
  ArrowUpRight,
  ChevronDown,
  ChevronUp,
  Loader2,
  WifiOff,
  X,
  XCircle,
} from 'lucide-react';
import { api } from '../api/client';
import type { JobSummary } from '../types/api';
import { useAuth } from '../app/authHooks';
import { useTheme } from '../app/themeHooks';
import { AnimatedCheckmark, Badge } from './UI';
import { stateToTone } from './uiTone';
import { useToast } from './toastHooks';
import { applyFaviconState, type FaviconState } from '../utils/faviconController';

interface LiveExecutionCapsuleProps {
  controllerConnected: boolean;
  pathname: string;
  sidebarOffsetPx: number;
}

function getRouteTitleLabel(pathname: string): string {
  if (pathname === '/app' || pathname === '/app/') return 'Overview';
  const seg = pathname.replace(/^\/app\/?/, '').split('/')[0];
  const map: Record<string, string> = {
    jobs: 'Jobs',
    workers: 'Workers',
    cluster: 'Cluster',
    events: 'Events',
    settings: 'Settings',
  };
  return map[seg ?? ''] ?? 'Overview';
}

export const LiveExecutionCapsule: React.FC<LiveExecutionCapsuleProps> = ({
  controllerConnected,
  pathname,
  sidebarOffsetPx,
}) => {
  const { authenticated } = useAuth();
  const { refreshIntervalMs, reducedMotion } = useTheme();
  const { pushToast } = useToast();

  const [expanded, setExpanded] = useState(false);
  const [dismissedTerminalIds, setDismissedTerminalIds] = useState<Set<string>>(new Set());
  const [recentTerminalJobId, setRecentTerminalJobId] = useState<string | null>(null);
  const [faviconPhase, setFaviconPhase] = useState(0);

  const baselineSeededRef = useRef(false);
  const prevStatesRef = useRef<Map<string, JobSummary['state']>>(new Map());
  const prevConnectedRef = useRef<boolean | null>(null);
  const lastTitleRef = useRef<string>('');

  const jobsQuery = useQuery({
    queryKey: ['jobs', 'live-capsule'],
    queryFn: ({ signal }) => api.listJobs({ pageSize: 15, offset: 0 }, signal),
    enabled: authenticated,
    refetchInterval: () => (document.visibilityState === 'visible' ? refreshIntervalMs : false),
    retry: 1,
  });

  const jobs = useMemo(() => jobsQuery.data?.jobs ?? [], [jobsQuery.data]);

  // Seed baseline silently on first fetch; emit deduplicated notifications only on live transitions.
  useEffect(() => {
    if (!authenticated) {
      baselineSeededRef.current = false;
      prevStatesRef.current.clear();
      prevConnectedRef.current = null;
      return;
    }

    if (prevConnectedRef.current !== null && prevConnectedRef.current !== controllerConnected) {
      if (!controllerConnected) {
        pushToast({
          tone: 'error',
          title: 'Controller disconnected',
          detail: 'Gateway lost connection to the controller.',
          eventKey: `ctrl-disc-${Math.floor(Date.now() / 10000)}`,
        });
      } else {
        pushToast({
          tone: 'success',
          title: 'Controller recovered',
          detail: 'Connection to controller restored.',
          eventKey: `ctrl-rec-${Math.floor(Date.now() / 10000)}`,
        });
      }
    }
    prevConnectedRef.current = controllerConnected;

    if (!jobsQuery.isSuccess) return;

    if (!baselineSeededRef.current) {
      for (const j of jobs) {
        prevStatesRef.current.set(j.jobId, j.state);
      }
      baselineSeededRef.current = true;
      return;
    }

    for (const j of jobs) {
      const prev = prevStatesRef.current.get(j.jobId);
      if (prev === undefined) {
        prevStatesRef.current.set(j.jobId, j.state);
        if (j.state === 'pending' || j.state === 'running') {
          pushToast({
            tone: 'info',
            title: 'Workload submitted',
            detail: `${j.jobId} · ${j.workload}`,
            linkTo: `/app/jobs/${j.jobId}`,
            eventKey: `job-sub-${j.jobId}`,
          });
        } else if (j.state === 'completed') {
          setRecentTerminalJobId(j.jobId);
          setDismissedTerminalIds((s) => {
            const next = new Set(s);
            next.delete(j.jobId);
            return next;
          });
          pushToast({
            tone: 'success',
            title: 'Workload completed',
            detail:
              j.primeCount !== undefined
                ? `${j.jobId} · Accepted aggregate: ${j.primeCount.toLocaleString()}`
                : `${j.jobId} completed`,
            linkTo: `/app/jobs/${j.jobId}`,
            eventKey: `job-done-${j.jobId}`,
          });
        } else if (j.state === 'failed') {
          setRecentTerminalJobId(j.jobId);
          pushToast({
            tone: 'error',
            title: 'Workload failed',
            detail: j.failure?.message ? `${j.jobId} · ${j.failure.message}` : j.jobId,
            linkTo: `/app/jobs/${j.jobId}`,
            eventKey: `job-fail-${j.jobId}`,
          });
        }
      } else if (prev !== j.state) {
        prevStatesRef.current.set(j.jobId, j.state);
        if (j.state === 'completed') {
          setRecentTerminalJobId(j.jobId);
          setDismissedTerminalIds((s) => {
            const next = new Set(s);
            next.delete(j.jobId);
            return next;
          });
          pushToast({
            tone: 'success',
            title: 'Workload completed',
            detail:
              j.primeCount !== undefined
                ? `${j.jobId} · Accepted aggregate: ${j.primeCount.toLocaleString()}`
                : `${j.jobId} completed`,
            linkTo: `/app/jobs/${j.jobId}`,
            eventKey: `job-done-${j.jobId}`,
          });
        } else if (j.state === 'failed') {
          setRecentTerminalJobId(j.jobId);
          pushToast({
            tone: 'error',
            title: 'Workload failed',
            detail: j.failure?.message ? `${j.jobId} · ${j.failure.message}` : j.jobId,
            linkTo: `/app/jobs/${j.jobId}`,
            eventKey: `job-fail-${j.jobId}`,
          });
        } else if (j.state === 'cancelled') {
          setRecentTerminalJobId(j.jobId);
          pushToast({
            tone: 'warning',
            title: 'Workload cancelled',
            detail: j.jobId,
            linkTo: `/app/jobs/${j.jobId}`,
            eventKey: `job-cancel-${j.jobId}`,
          });
        }
      }
    }
  }, [authenticated, controllerConnected, jobs, jobsQuery.isSuccess, pushToast]);

  const activeJobs = useMemo(
    () => jobs.filter((j) => j.state === 'running' || j.state === 'pending'),
    [jobs],
  );

  const featuredJob = useMemo(() => {
    if (activeJobs.length > 0) return activeJobs[0];
    if (recentTerminalJobId) {
      const found = jobs.find((j) => j.jobId === recentTerminalJobId);
      if (found && !dismissedTerminalIds.has(found.jobId)) return found;
    }
    return null;
  }, [activeJobs, recentTerminalJobId, jobs, dismissedTerminalIds]);

  // Animated favicon state
  const faviconState: FaviconState = !controllerConnected
    ? 'disconnected'
    : activeJobs.length > 0
      ? 'running'
      : featuredJob?.state === 'completed'
        ? 'completed'
        : 'idle';

  useEffect(() => {
    if (faviconState !== 'running' || reducedMotion) {
      applyFaviconState(faviconState, 0);
      return;
    }
    applyFaviconState('running', faviconPhase);
    const id = window.setInterval(() => {
      setFaviconPhase((p) => (p + 1) % 2);
    }, 750);
    return () => window.clearInterval(id);
  }, [faviconState, faviconPhase, reducedMotion]);

  useEffect(() => {
    return () => {
      applyFaviconState('idle', 0);
    };
  }, []);

  // Live browser tab title (only updates when string changes, never exposes sensitive job IDs)
  useEffect(() => {
    const nextTitle =
      activeJobs.length > 0
        ? 'NexusGrid — Workload running'
        : featuredJob?.state === 'completed'
          ? 'NexusGrid — Execution completed'
          : `NexusGrid — ${getRouteTitleLabel(pathname)}`;

    if (lastTitleRef.current !== nextTitle) {
      document.title = nextTitle;
      lastTitleRef.current = nextTitle;
    }
  }, [activeJobs.length, featuredJob?.state, pathname]);

  if (!featuredJob && controllerConnected) {
    return null;
  }

  const job = featuredJob;
  const retries = job ? Math.max(0, job.progress.totalAttempts - job.progress.totalTasks) : 0;
  const hasMeasurableProgress = Boolean(job && job.progress.totalTasks > 0);
  const progressPct =
    job && hasMeasurableProgress
      ? Math.round((job.progress.completedTasks / job.progress.totalTasks) * 100)
      : null;

  const stateLabel = !controllerConnected
    ? 'Disconnected'
    : !job
      ? 'Idle'
      : job.state === 'pending'
        ? 'Pending dispatch'
        : job.state === 'running'
          ? retries > 0 || job.progress.retryingTasks > 0
            ? 'Retrying'
            : 'Running'
          : job.state === 'completed'
            ? 'Completed'
            : job.state === 'failed'
              ? 'Failed'
              : 'Cancelled';

  const isTerminal = job ? job.state === 'completed' || job.state === 'failed' || job.state === 'cancelled' : false;

  return (
    <AnimatePresence>
      <motion.aside
        aria-label="Live execution status"
        data-testid="live-execution-capsule"
        initial={reducedMotion ? false : { opacity: 0, y: 18, scale: 0.96 }}
        animate={{ opacity: 1, y: 0, scale: 1 }}
        exit={reducedMotion ? undefined : { opacity: 0, y: 16, scale: 0.96 }}
        transition={{ duration: reducedMotion ? 0 : 0.22, ease: [0.22, 1, 0.36, 1] }}
        style={{
          position: 'fixed',
          bottom: '18px',
          left: `calc(50% + ${sidebarOffsetPx / 2}px)`,
          transform: 'translateX(-50%)',
          zIndex: 1140,
          width: 'min(480px, calc(100vw - 32px))',
          borderRadius: expanded ? '20px' : '9999px',
          border: `1px solid ${
            !controllerConnected
              ? 'var(--status-error)'
              : job?.state === 'completed'
                ? 'var(--status-success)'
                : 'var(--border-primary)'
          }`,
          backgroundColor: 'color-mix(in srgb, var(--bg-surface) 92%, transparent)',
          backdropFilter: 'blur(16px)',
          boxShadow: 'var(--shadow-lg)',
          padding: expanded ? '14px 16px' : '8px 14px',
          transition: 'border-radius 220ms ease, padding 220ms ease, left 260ms cubic-bezier(0.22, 1, 0.36, 1)',
        }}
      >
        {/* Compact Header Row */}
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: '10px' }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: '9px', minWidth: 0 }}>
            <span style={{ display: 'inline-flex', alignItems: 'center', flexShrink: 0 }}>
              {!controllerConnected ? (
                <WifiOff size={15} color="var(--status-error)" />
              ) : job?.state === 'completed' ? (
                <AnimatedCheckmark size={15} />
              ) : job?.state === 'failed' ? (
                <AlertTriangle size={15} color="var(--status-error)" />
              ) : job?.state === 'cancelled' ? (
                <XCircle size={15} color="var(--status-warning)" />
              ) : (
                <Loader2 size={15} className="nx-spin-loop" color="var(--accent-primary)" />
              )}
            </span>

            <div style={{ minWidth: 0 }}>
              <div style={{ display: 'flex', alignItems: 'center', gap: '7px', flexWrap: 'wrap' }}>
                <span style={{ fontSize: '12.5px', fontWeight: 600, color: 'var(--text-primary)' }}>
                  {stateLabel}
                </span>
                {job && (
                  <span
                    className="font-mono"
                    style={{
                      fontSize: '11px',
                      color: 'var(--accent-primary)',
                      overflow: 'hidden',
                      textOverflow: 'ellipsis',
                      whiteSpace: 'nowrap',
                      maxWidth: '130px',
                    }}
                  >
                    {job.jobId}
                  </span>
                )}
              </div>
              {job && (
                <div className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)' }}>
                  {job.workload} ·{' '}
                  {hasMeasurableProgress
                    ? `${job.progress.completedTasks}/${job.progress.totalTasks} tasks (${progressPct}%)`
                    : 'Indeterminate progress'}
                  {job.state === 'completed' && job.primeCount !== undefined
                    ? ` · ${job.primeCount.toLocaleString()} primes`
                    : ''}
                </div>
              )}
            </div>
          </div>

          <div style={{ display: 'flex', alignItems: 'center', gap: '6px', flexShrink: 0 }}>
            {job && (
              <Link
                to={`/app/jobs/${job.jobId}`}
                aria-label={`Open details for ${job.jobId}`}
                style={{
                  display: 'inline-flex',
                  alignItems: 'center',
                  gap: '3px',
                  fontSize: '11.5px',
                  fontWeight: 500,
                  color: 'var(--accent-primary)',
                  padding: '3px 8px',
                  borderRadius: '9999px',
                  backgroundColor: 'color-mix(in srgb, var(--accent-primary) 12%, transparent)',
                }}
              >
                Inspect <ArrowUpRight size={12} />
              </Link>
            )}
            {job && (
              <button
                type="button"
                onClick={() => setExpanded((v) => !v)}
                aria-expanded={expanded}
                aria-label={expanded ? 'Collapse execution capsule' : 'Expand execution capsule'}
                style={{
                  background: 'none',
                  border: 'none',
                  color: 'var(--text-muted)',
                  cursor: 'pointer',
                  padding: '4px',
                  display: 'inline-flex',
                  borderRadius: '9999px',
                }}
              >
                {expanded ? <ChevronDown size={14} /> : <ChevronUp size={14} />}
              </button>
            )}
            {isTerminal && job && (
              <button
                type="button"
                onClick={() => {
                  setDismissedTerminalIds((prev) => new Set(prev).add(job.jobId));
                  setExpanded(false);
                }}
                aria-label="Dismiss execution notification"
                style={{
                  background: 'none',
                  border: 'none',
                  color: 'var(--text-muted)',
                  cursor: 'pointer',
                  padding: '4px',
                  display: 'inline-flex',
                  borderRadius: '9999px',
                }}
              >
                <X size={14} />
              </button>
            )}
          </div>
        </div>

        {/* Authoritative Progress Bar */}
        {job && (
          <div
            aria-hidden="true"
            style={{
              marginTop: '7px',
              height: '3px',
              borderRadius: '9999px',
              backgroundColor: 'var(--bg-sunken)',
              overflow: 'hidden',
            }}
          >
            <div
              style={{
                width: hasMeasurableProgress ? `${progressPct}%` : '35%',
                height: '100%',
                backgroundColor:
                  job.state === 'failed'
                    ? 'var(--status-error)'
                    : job.state === 'completed'
                      ? 'var(--status-success)'
                      : 'var(--accent-primary)',
                transition: 'width 260ms ease',
              }}
            />
          </div>
        )}

        {/* Expanded Details & Multiple Active Jobs */}
        <AnimatePresence initial={false}>
          {expanded && job && (
            <motion.div
              initial={reducedMotion ? false : { opacity: 0, height: 0 }}
              animate={{ opacity: 1, height: 'auto' }}
              exit={reducedMotion ? undefined : { opacity: 0, height: 0 }}
              transition={{ duration: reducedMotion ? 0 : 0.18 }}
              style={{ overflow: 'hidden' }}
            >
              <div
                style={{
                  marginTop: '10px',
                  paddingTop: '10px',
                  borderTop: '1px solid var(--border-subtle)',
                  display: 'flex',
                  flexDirection: 'column',
                  gap: '8px',
                  fontSize: '12px',
                }}
              >
                <div style={{ display: 'flex', justifyContent: 'space-between', flexWrap: 'wrap', gap: '8px' }}>
                  <span style={{ color: 'var(--text-muted)' }}>
                    Retries: <strong className="font-mono" style={{ color: 'var(--text-primary)' }}>{retries}</strong>
                  </span>
                  <span style={{ color: 'var(--text-muted)' }}>
                    Leased: <strong className="font-mono" style={{ color: 'var(--text-primary)' }}>{job.progress.leasedTasks}</strong>
                  </span>
                  <span style={{ color: 'var(--text-muted)' }}>
                    Pending: <strong className="font-mono" style={{ color: 'var(--text-primary)' }}>{job.progress.pendingTasks}</strong>
                  </span>
                </div>

                {activeJobs.length > 1 && (
                  <div style={{ display: 'flex', flexDirection: 'column', gap: '4px', marginTop: '4px' }}>
                    <div className="font-mono" style={{ fontSize: '10px', color: 'var(--text-subtle)' }}>
                      ACTIVE JOBS ({activeJobs.length})
                    </div>
                    {activeJobs.slice(0, 4).map((aj) => (
                      <Link
                        key={aj.jobId}
                        to={`/app/jobs/${aj.jobId}`}
                        style={{
                          display: 'flex',
                          alignItems: 'center',
                          justifyContent: 'space-between',
                          padding: '5px 8px',
                          borderRadius: '8px',
                          backgroundColor: 'var(--bg-sunken)',
                          fontSize: '11.5px',
                        }}
                      >
                        <span className="font-mono" style={{ color: 'var(--text-primary)' }}>
                          <Activity size={11} style={{ marginRight: '5px', verticalAlign: 'middle' }} />
                          {aj.jobId}
                        </span>
                        <Badge tone={stateToTone(aj.state)}>
                          {aj.progress.completedTasks}/{aj.progress.totalTasks}
                        </Badge>
                      </Link>
                    ))}
                  </div>
                )}
              </div>
            </motion.div>
          )}
        </AnimatePresence>
      </motion.aside>
    </AnimatePresence>
  );
};
