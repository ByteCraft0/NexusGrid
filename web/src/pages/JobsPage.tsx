import React, { useMemo, useRef, useState } from 'react';
import { Link, useLocation } from 'react-router-dom';
import { AnimatePresence, motion } from 'motion/react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Send, Search, ExternalLink, XCircle, ChevronDown, ChevronUp } from 'lucide-react';
import { api, GatewayError } from '../api/client';
import { useTheme } from '../app/themeHooks';
import { useReportRouteLoading } from '../app/navigationLoadingHooks';
import { Button, Input, Select, StatusIndicator } from '../components/UI';
import { ActionControl } from '../components/controls/ControlSystem';
import { PageHeader, UnderlineTabs } from '../components/DashboardPrimitives';
import { SwipeableJobRow } from '../components/SwipeableJobRow';
import { stateToTone } from '../components/uiTone';
import { EmptyState, ErrorState } from '../components/Overlay';
import { JobsTableSkeleton } from '../components/PageSkeletons';
import { useToast } from '../components/toastHooks';

const STATE_FILTERS = ['all', 'running', 'pending', 'completed', 'failed', 'cancelled'] as const;
const PAGE_SIZE = 10;

export const JobsPage: React.FC = () => {
  const queryClient = useQueryClient();
  const { refreshIntervalMs, reducedMotion } = useTheme();
  const { pushToast } = useToast();

  // Submission form state
  const [composerOpen, setComposerOpen] = useState(true);
  const [rangeStart, setRangeStart] = useState('1');
  const [rangeEnd, setRangeEnd] = useState('100000');
  const [chunkSize, setChunkSize] = useState('25000');
  const [requestId, setRequestId] = useState('');
  const [formError, setFormError] = useState('');
  const [justSubmitted, setJustSubmitted] = useState(false);
  // Preserve requestId across ambiguous/retryable network failures so retries never duplicate jobs.
  const pendingReqIdRef = useRef<string | null>(null);

  // List filters & selection
  const location = useLocation();
  const initialSelectedJobId = (location.state as { selectedJobId?: string } | null)?.selectedJobId ?? null;
  const [search, setSearch] = useState('');
  const [stateFilter, setStateFilter] = useState<string>('all');
  const [offset, setOffset] = useState(0);
  const [selectedJobId, setSelectedJobId] = useState<string | null>(initialSelectedJobId);
  const [pendingCancelJobId, setPendingCancelJobId] = useState<string | null>(null);

  const estimatedTasks = useMemo(() => {
    const s = Number(rangeStart);
    const e = Number(rangeEnd);
    const c = Number(chunkSize);
    if (!Number.isInteger(s) || !Number.isInteger(e) || !Number.isInteger(c)) return null;
    if (s < 1 || e < s || c <= 0) return null;
    return Math.ceil((e - s + 1) / c);
  }, [rangeStart, rangeEnd, chunkSize]);

  const listQuery = useQuery({
    queryKey: ['jobs', 'list', search, stateFilter, offset],
    queryFn: ({ signal }) =>
      api.listJobs({ search, state: stateFilter, pageSize: PAGE_SIZE, offset }, signal),
    refetchInterval: () => (document.visibilityState === 'visible' ? refreshIntervalMs : false),
    placeholderData: (prev) => prev,
  });

  const activeSelectionId = selectedJobId ?? listQuery.data?.jobs[0]?.jobId ?? null;

  const detailQuery = useQuery({
    queryKey: ['job-preview', activeSelectionId],
    queryFn: ({ signal }) => api.getJob(activeSelectionId!, { maxTasks: 10 }, signal),
    enabled: Boolean(activeSelectionId),
    refetchInterval: () => (document.visibilityState === 'visible' ? refreshIntervalMs : false),
  });

  useReportRouteLoading(listQuery.isLoading, 'jobs-data', 'Opening Jobs');

  const submitMutation = useMutation({
    mutationFn: async () => {
      const s = Number(rangeStart);
      const e = Number(rangeEnd);
      const c = Number(chunkSize);
      if (!Number.isInteger(s) || s < 1 || !Number.isInteger(e) || e < s || !Number.isInteger(c) || c <= 0) {
        throw new Error('Invalid range or chunk size. Range start must be >= 1, end >= start, chunk > 0.');
      }
      if (!pendingReqIdRef.current) {
        pendingReqIdRef.current =
          requestId.trim() || `req_web_${Date.now()}_${Math.random().toString(36).slice(2, 8)}`;
      }
      return api.submitJob({
        requestId: pendingReqIdRef.current,
        workload: 'count_primes_v1',
        rangeStart: s,
        rangeEnd: e,
        chunkSize: c,
      });
    },
    onSuccess: (res) => {
      pendingReqIdRef.current = null;
      setFormError('');
      setRequestId('');
      setSelectedJobId(res.jobId);
      setJustSubmitted(true);
      window.setTimeout(() => setJustSubmitted(false), 2200);
      pushToast({
        tone: 'success',
        title: res.deduplicated ? 'Idempotent job returned' : 'Job submitted',
        detail: `${res.jobId} (${res.state})`,
      });
      void queryClient.invalidateQueries({ queryKey: ['jobs'] });
    },
    onError: (err) => {
      const msg = err instanceof GatewayError ? err.message : (err as Error).message;
      // Only clear pending requestId on definitive validation errors (400), preserve on 504/network failure!
      if (err instanceof GatewayError && err.status === 400) {
        pendingReqIdRef.current = null;
      }
      setFormError(msg);
      pushToast({ tone: 'error', title: 'Submission failed', detail: msg });
    },
  });

  const cancelMutation = useMutation({
    mutationFn: (jobId: string) => api.cancelJob(jobId),
    onSuccess: (res) => {
      pushToast({ tone: 'warning', title: 'Job cancelled', detail: res.jobId });
      void queryClient.invalidateQueries({ queryKey: ['jobs'] });
      void queryClient.invalidateQueries({ queryKey: ['job-preview', res.jobId] });
    },
    onError: (err) => {
      pushToast({ tone: 'error', title: 'Cancel failed', detail: (err as Error).message });
    },
  });

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    setFormError('');
    submitMutation.mutate();
  };

  const selectedDetail = detailQuery.data;
  const canCancelSelected =
    selectedDetail && (selectedDetail.state === 'pending' || selectedDetail.state === 'running');

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: '24px' }}>
      <PageHeader
        eyebrow="EXECUTION LEDGER"
        title="Jobs & Workload"
        accent="Submission"
        subtitle="Partition deterministic compute ranges across authenticated workers with idempotent request keys."
        actions={
          <ActionControl
            variant="corner-bracket"
            size="sm"
            onClick={() => setComposerOpen((v) => !v)}
            icon={composerOpen ? <ChevronUp size={14} /> : <ChevronDown size={14} />}
          >
            {composerOpen ? 'Hide Composer' : 'New Workload'}
          </ActionControl>
        }
      />

      {/* Expanding Open-Canvas Workload Submission Interface */}
      <AnimatePresence initial={false}>
        {composerOpen && (
          <motion.section
            data-route-section
            initial={reducedMotion ? false : { opacity: 0, height: 0 }}
            animate={{ opacity: 1, height: 'auto' }}
            exit={reducedMotion ? undefined : { opacity: 0, height: 0 }}
            transition={{ duration: 0.24, ease: [0.22, 1, 0.36, 1] }}
            style={{ overflow: 'hidden', paddingBottom: '20px', borderBottom: '1px solid var(--border-subtle)' }}
          >
            <div style={{ display: 'flex', flexWrap: 'wrap', justifyContent: 'space-between', alignItems: 'baseline', gap: '10px', marginBottom: '14px' }}>
              <h2 className="dash-section-title">Submit Workload</h2>
              <div className="font-mono" style={{ fontSize: '12.5px', color: 'var(--accent-primary)' }}>
                Estimated Tasks:{' '}
                <motion.span
                  key={String(estimatedTasks)}
                  initial={reducedMotion ? false : { opacity: 0.4, y: -3 }}
                  animate={{ opacity: 1, y: 0 }}
                  transition={{ duration: 0.16 }}
                  style={{ display: 'inline-block', fontWeight: 600 }}
                >
                  {estimatedTasks !== null ? estimatedTasks.toLocaleString() : 'Invalid input'}
                </motion.span>
              </div>
            </div>

            <form onSubmit={handleSubmit} style={{ display: 'flex', flexDirection: 'column', gap: '14px' }}>
              <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(160px, 1fr))', gap: '12px', alignItems: 'end' }}>
                <Select label="Workload" value="count_primes_v1" disabled>
                  <option value="count_primes_v1">count_primes_v1</option>
                </Select>
                <Input
                  label="Range Start"
                  type="number"
                  min={1}
                  value={rangeStart}
                  onChange={(e) => {
                    pendingReqIdRef.current = null;
                    setRangeStart(e.target.value);
                  }}
                />
                <Input
                  label="Range End"
                  type="number"
                  min={1}
                  value={rangeEnd}
                  onChange={(e) => {
                    pendingReqIdRef.current = null;
                    setRangeEnd(e.target.value);
                  }}
                />
                <Input
                  label="Chunk Size"
                  type="number"
                  min={1}
                  value={chunkSize}
                  onChange={(e) => {
                    pendingReqIdRef.current = null;
                    setChunkSize(e.target.value);
                  }}
                />
                <ActionControl
                  type="submit"
                  variant="chamfered"
                  loading={submitMutation.isPending}
                  success={justSubmitted}
                  icon={<Send size={14} />}
                >
                  {justSubmitted ? 'Submitted' : submitMutation.isPending ? 'Submitting...' : 'Submit Job'}
                </ActionControl>
              </div>

              <div style={{ maxWidth: '420px' }}>
                <Input
                  label="Optional Request ID (idempotency key)"
                  placeholder="Auto-generated if omitted"
                  value={requestId}
                  onChange={(e) => {
                    pendingReqIdRef.current = null;
                    setRequestId(e.target.value);
                  }}
                />
              </div>

              {formError && (
                <div style={{ fontSize: '12.5px', color: 'var(--status-error)' }}>
                  {formError}
                </div>
              )}
            </form>
          </motion.section>
        )}
      </AnimatePresence>

      {/* Wide Open Execution Ledger + Integrated Inspection Region */}
      <div
        data-route-section
        style={{
          display: 'grid',
          gridTemplateColumns: 'repeat(auto-fit, minmax(340px, 1fr))',
          gap: '28px',
          alignItems: 'start',
        }}
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: '14px', minWidth: 0 }}>
          <div style={{ display: 'flex', flexWrap: 'wrap', gap: '12px', justifyContent: 'space-between', alignItems: 'center' }}>
            <div className="nx-field-control-wrap" style={{ position: 'relative', flex: '1 1 220px' }}>
              <Search size={14} style={{ position: 'absolute', left: '2px', top: '11px', color: 'var(--text-muted)' }} />
              <input
                aria-label="Search Job ID or request_id"
                placeholder="Search Job ID or request_id..."
                value={search}
                onChange={(e) => {
                  setSearch(e.target.value);
                  setOffset(0);
                }}
                className="nx-field-input"
                style={{ paddingLeft: '24px' }}
              />
            </div>
            <span className="font-mono" style={{ fontSize: '12px', color: 'var(--text-muted)' }}>
              {listQuery.data ? `${listQuery.data.jobs.length} of ${listQuery.data.totalCount}` : '—'}
            </span>
          </div>

          <UnderlineTabs
            id="jobs-state-filter"
            items={STATE_FILTERS.map((st) => ({ key: st, label: st }))}
            activeKey={stateFilter}
            onChange={(st) => {
              setStateFilter(st);
              setOffset(0);
            }}
          />

          {listQuery.isLoading ? (
            <JobsTableSkeleton rows={5} />
          ) : listQuery.isError ? (
            <ErrorState message={(listQuery.error as Error).message} onRetry={() => void listQuery.refetch()} />
          ) : (listQuery.data?.jobs.length ?? 0) === 0 ? (
            <EmptyState
              title="No matching jobs"
              description="Submit a new count_primes_v1 workload above or clear your search filters."
            />
          ) : (
            <>
              {pendingCancelJobId && (
                <div
                  role="alertdialog"
                  aria-label="Confirm job cancellation"
                  style={{
                    padding: '12px 14px',
                    borderLeft: '3px solid var(--status-error)',
                    backgroundColor: 'rgba(239, 68, 68, 0.08)',
                    display: 'flex',
                    flexWrap: 'wrap',
                    alignItems: 'center',
                    justifyContent: 'space-between',
                    gap: '10px',
                  }}
                >
                  <div className="font-mono" style={{ fontSize: '12px' }}>
                    Confirm cancellation of <strong style={{ color: 'var(--text-primary)' }}>{pendingCancelJobId}</strong>?
                  </div>
                  <div style={{ display: 'flex', gap: '8px' }}>
                    <Button size="sm" variant="secondary" onClick={() => setPendingCancelJobId(null)}>
                      Keep Job
                    </Button>
                    <ActionControl
                      size="sm"
                      variant="destructive"
                      disabled={cancelMutation.isPending}
                      onClick={() => {
                        const target = pendingCancelJobId;
                        setPendingCancelJobId(null);
                        cancelMutation.mutate(target);
                      }}
                    >
                      Confirm Cancel
                    </ActionControl>
                  </div>
                </div>
              )}

              <div className="jobs-mobile-list">
                {listQuery.data!.jobs.map((j) => (
                  <SwipeableJobRow
                    key={j.jobId}
                    job={j}
                    selected={j.jobId === activeSelectionId}
                    onSelect={() => setSelectedJobId(j.jobId)}
                    onRequestCancel={(id) => setPendingCancelJobId(id)}
                  />
                ))}
              </div>

              <div className="jobs-desktop-table dash-ledger-wrap">
                <table className="dash-ledger-table">
                  <thead>
                    <tr>
                      <th>Job ID</th>
                      <th>State</th>
                      <th>Tasks</th>
                      <th>Attempts</th>
                      <th style={{ textAlign: 'right' }}>Action</th>
                    </tr>
                  </thead>
                  <tbody>
                    {listQuery.data!.jobs.map((j) => {
                      const active = j.jobId === activeSelectionId;
                      return (
                        <tr
                          key={j.jobId}
                          className={active ? 'selected' : ''}
                          onClick={() => setSelectedJobId(j.jobId)}
                          style={{ cursor: 'pointer' }}
                        >
                          <td className="font-mono" style={{ color: 'var(--accent-primary)' }}>
                            {j.jobId}
                          </td>
                          <td>
                            <StatusIndicator tone={stateToTone(j.state)}>{j.state}</StatusIndicator>
                          </td>
                          <td className="font-mono">
                            {j.progress.completedTasks} / {j.progress.totalTasks}
                          </td>
                          <td className="font-mono">{j.progress.totalAttempts}</td>
                          <td style={{ textAlign: 'right' }}>
                            <Link
                              to={`/app/jobs/${encodeURIComponent(j.jobId)}`}
                              onClick={(e) => e.stopPropagation()}
                            >
                              <ActionControl variant="corner-bracket" size="sm">
                                {active ? 'Inspecting' : 'Inspect'}
                              </ActionControl>
                            </Link>
                          </td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>

              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', paddingTop: '8px' }}>
                <span className="font-mono" style={{ fontSize: '12px', color: 'var(--text-muted)' }}>
                  Offset {offset}
                </span>
                <div style={{ display: 'flex', gap: '8px' }}>
                  <Button
                    size="sm"
                    variant="secondary"
                    disabled={offset === 0}
                    onClick={() => setOffset((o) => Math.max(0, o - PAGE_SIZE))}
                  >
                    Prev
                  </Button>
                  <Button
                    size="sm"
                    variant="secondary"
                    disabled={!listQuery.data?.hasMore}
                    onClick={() => setOffset(listQuery.data?.nextOffset ?? offset + PAGE_SIZE)}
                  >
                    Next
                  </Button>
                </div>
              </div>
            </>
          )}
        </div>

        {/* Integrated Open Inspection Region with shared-element target */}
        <div
          style={{
            position: 'relative',
            paddingLeft: '24px',
            borderLeft: '1px solid var(--border-subtle)',
            minWidth: 0,
          }}
        >
          {!activeSelectionId ? (
            <EmptyState title="Select a job" description="Click any job row to inspect its progress and recovery history." />
          ) : detailQuery.isLoading ? (
            <JobsTableSkeleton rows={3} />
          ) : selectedDetail ? (
            <div style={{ position: 'relative' }}>
              <motion.div
                layoutId={reducedMotion ? undefined : `job-summary-bg-${selectedDetail.jobId}`}
                transition={{ duration: 0.24, ease: [0.22, 1, 0.36, 1] }}
                style={{
                  position: 'absolute',
                  inset: '-8px -12px',
                  borderRadius: 'var(--radius-md)',
                  backgroundColor: 'color-mix(in srgb, var(--bg-surface) 45%, transparent)',
                  border: '1px solid var(--border-subtle)',
                  pointerEvents: 'none',
                  zIndex: 0,
                }}
              />
              <motion.div
                key={selectedDetail.jobId}
                initial={reducedMotion ? false : { opacity: 0, y: 4 }}
                animate={{ opacity: 1, y: 0 }}
                transition={{ duration: 0.18, ease: [0.22, 1, 0.36, 1] }}
                style={{ position: 'relative', zIndex: 1, padding: '8px 4px', display: 'flex', flexDirection: 'column', gap: '16px' }}
              >
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: '10px' }}>
                  <div>
                    <div className="font-mono" style={{ fontSize: '11px', color: 'var(--accent-secondary)' }}>
                      {selectedDetail.state.toUpperCase()} · AUTHORITATIVE
                    </div>
                    <h2 className="font-display" style={{ fontSize: '22px', fontWeight: 600, marginTop: '2px' }}>
                      {selectedDetail.jobId}
                    </h2>
                  </div>
                  {canCancelSelected && (
                    <ActionControl
                      size="sm"
                      variant="destructive"
                      disabled={cancelMutation.isPending}
                      icon={<XCircle size={13} />}
                      onClick={() => setPendingCancelJobId(selectedDetail.jobId)}
                    >
                      Cancel Job
                    </ActionControl>
                  )}
                </div>

                <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: '16px', padding: '12px 0', borderTop: '1px solid var(--border-subtle)', borderBottom: '1px solid var(--border-subtle)' }}>
                  <div>
                    <div className="font-mono" style={{ fontSize: '10px', color: 'var(--text-subtle)' }}>WORKLOAD</div>
                    <div className="font-mono" style={{ fontSize: '13.5px', marginTop: '3px' }}>{selectedDetail.workload}</div>
                  </div>
                  <div style={{ paddingLeft: '14px', borderLeft: '1px solid var(--border-subtle)' }}>
                    <div className="font-mono" style={{ fontSize: '10px', color: 'var(--text-subtle)' }}>AGGREGATE</div>
                    <div className="font-display tabular-nums" style={{ fontSize: '18px', fontWeight: 600, marginTop: '2px', color: 'var(--accent-primary)' }}>
                      {selectedDetail.primeCount !== undefined
                        ? `${selectedDetail.primeCount.toLocaleString()} primes`
                        : `${selectedDetail.progress.completedTasks}/${selectedDetail.progress.totalTasks} tasks`}
                    </div>
                  </div>
                </div>

                <div>
                  <div className="font-mono" style={{ fontSize: '11px', color: 'var(--text-subtle)', marginBottom: '8px' }}>
                    TASK &amp; RECOVERY PREVIEW
                  </div>
                  <div style={{ display: 'flex', flexDirection: 'column' }}>
                    {selectedDetail.tasks.slice(0, 4).map((t) => (
                      <div
                        key={t.taskId}
                        style={{
                          padding: '9px 0',
                          borderBottom: '1px solid var(--border-subtle)',
                          display: 'flex',
                          justifyContent: 'space-between',
                          alignItems: 'center',
                        }}
                      >
                        <div className="font-mono" style={{ fontSize: '12px' }}>
                          {t.taskId} · Attempt #{t.attemptCount}
                          <div style={{ fontSize: '11px', color: 'var(--text-muted)' }}>
                            {t.workerId || 'unassigned'}
                            {t.primeCount !== undefined ? ` · ${t.primeCount.toLocaleString()} primes` : ''}
                          </div>
                        </div>
                        <StatusIndicator tone={stateToTone(t.state)}>{t.state}</StatusIndicator>
                      </div>
                    ))}
                  </div>
                </div>

                <Link to={`/app/jobs/${encodeURIComponent(selectedDetail.jobId)}`}>
                  <ActionControl
                    variant="split-capsule"
                    icon={<ExternalLink size={13} />}
                    style={{ width: '100%', justifyContent: 'space-between' }}
                  >
                    Open Full Execution Explorer
                  </ActionControl>
                </Link>
              </motion.div>
            </div>
          ) : null}
        </div>
      </div>
    </div>
  );
};
