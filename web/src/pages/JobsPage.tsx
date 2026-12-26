import React, { useMemo, useRef, useState } from 'react';
import { Link, useLocation } from 'react-router-dom';
import { motion } from 'motion/react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Send, Search, ExternalLink, XCircle } from 'lucide-react';
import { api, GatewayError } from '../api/client';
import { useTheme } from '../app/themeHooks';
import { Badge, Button, Card, Input, Select } from '../components/UI';
import { SwipeableJobRow } from '../components/SwipeableJobRow';
import { stateToTone } from '../components/uiTone';
import { EmptyState, ErrorState, LoadingSkeleton } from '../components/Overlay';
import { useToast } from '../components/toastHooks';

const STATE_FILTERS = ['all', 'running', 'pending', 'completed', 'failed', 'cancelled'] as const;
const PAGE_SIZE = 10;

export const JobsPage: React.FC = () => {
  const queryClient = useQueryClient();
  const { refreshIntervalMs, reducedMotion } = useTheme();
  const { pushToast } = useToast();

  // Submission form state
  const [rangeStart, setRangeStart] = useState('1');
  const [rangeEnd, setRangeEnd] = useState('100000');
  const [chunkSize, setChunkSize] = useState('25000');
  const [requestId, setRequestId] = useState('');
  const [formError, setFormError] = useState('');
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
    <div style={{ display: 'flex', flexDirection: 'column', gap: '20px' }}>
      {/* Submit Workload Card */}
      <Card>
        <div style={{ display: 'flex', flexWrap: 'wrap', justifyContent: 'space-between', alignItems: 'center', gap: '10px', marginBottom: '14px' }}>
          <div>
            <h1 className="font-display" style={{ fontSize: '18px', fontWeight: 600 }}>
              Submit Workload
            </h1>
            <div style={{ fontSize: '12px', color: 'var(--text-muted)' }}>
              Partition a supported workload across authenticated workers
            </div>
          </div>
          <div className="font-mono" style={{ fontSize: '12px', color: 'var(--accent-primary)' }}>
            Estimated Tasks: {estimatedTasks !== null ? estimatedTasks.toLocaleString() : 'Invalid input'}
          </div>
        </div>

        <form onSubmit={handleSubmit} style={{ display: 'flex', flexDirection: 'column', gap: '12px' }}>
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
            <Button type="submit" variant="primary" disabled={submitMutation.isPending}>
              <Send size={14} />
              {submitMutation.isPending ? 'Submitting...' : 'Submit Job'}
            </Button>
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
            <div style={{ fontSize: '12px', color: 'var(--status-error)' }}>
              {formError}
            </div>
          )}
        </form>
      </Card>

      {/* Jobs Table + Quick Inspection Split */}
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(340px, 1fr))', gap: '16px', alignItems: 'start' }}>
        <Card style={{ gridColumn: 'span 1' }}>
          <div style={{ display: 'flex', flexWrap: 'wrap', gap: '10px', justifyContent: 'space-between', alignItems: 'center', marginBottom: '12px' }}>
            <div style={{ position: 'relative', flex: '1 1 200px' }}>
              <Search size={14} style={{ position: 'absolute', left: '10px', top: '11px', color: 'var(--text-muted)' }} />
              <input
                aria-label="Search Job ID or request_id"
                placeholder="Search Job ID or request_id..."
                value={search}
                onChange={(e) => {
                  setSearch(e.target.value);
                  setOffset(0);
                }}
                style={{
                  width: '100%',
                  height: '36px',
                  padding: '0 10px 0 32px',
                  borderRadius: '4px',
                  border: '1px solid var(--border-primary)',
                  backgroundColor: 'var(--bg-canvas)',
                  color: 'var(--text-primary)',
                  fontSize: '13px',
                }}
              />
            </div>
            <span className="font-mono" style={{ fontSize: '12px', color: 'var(--text-muted)' }}>
              {listQuery.data ? `${listQuery.data.jobs.length} of ${listQuery.data.totalCount}` : '—'}
            </span>
          </div>

          <div style={{ display: 'flex', flexWrap: 'wrap', gap: '6px', marginBottom: '14px' }}>
            {STATE_FILTERS.map((st) => (
              <Button
                key={st}
                size="sm"
                variant={stateFilter === st ? 'primary' : 'secondary'}
                onClick={() => {
                  setStateFilter(st);
                  setOffset(0);
                }}
              >
                {st.toUpperCase()}
              </Button>
            ))}
          </div>

          {listQuery.isLoading ? (
            <LoadingSkeleton rows={5} />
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
                    marginBottom: '12px',
                    borderRadius: '4px',
                    border: '1px solid rgba(239, 68, 68, 0.5)',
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
                    <Button
                      size="sm"
                      variant="secondary"
                      onClick={() => setPendingCancelJobId(null)}
                    >
                      Keep Job
                    </Button>
                    <Button
                      size="sm"
                      variant="danger"
                      disabled={cancelMutation.isPending}
                      onClick={() => {
                        const target = pendingCancelJobId;
                        setPendingCancelJobId(null);
                        cancelMutation.mutate(target);
                      }}
                    >
                      Confirm Cancel
                    </Button>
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

              <div className="jobs-desktop-table" style={{ overflowX: 'auto' }}>
                <table style={{ width: '100%', borderCollapse: 'collapse', fontSize: '13px' }}>
                  <thead>
                    <tr className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)', textAlign: 'left', borderBottom: '1px solid var(--border-primary)' }}>
                      <th style={{ padding: '8px' }}>JOB ID</th>
                      <th style={{ padding: '8px' }}>STATE</th>
                      <th style={{ padding: '8px' }}>TASKS</th>
                      <th style={{ padding: '8px' }}>ATTEMPTS</th>
                      <th style={{ padding: '8px', textAlign: 'right' }}>ACTION</th>
                    </tr>
                  </thead>
                  <tbody>
                    {listQuery.data!.jobs.map((j) => {
                      const active = j.jobId === activeSelectionId;
                      return (
                        <tr
                          key={j.jobId}
                          onClick={() => setSelectedJobId(j.jobId)}
                          style={{
                            borderBottom: '1px solid var(--border-subtle)',
                            backgroundColor: active ? 'var(--bg-elevated)' : 'transparent',
                            cursor: 'pointer',
                          }}
                        >
                          <td className="font-mono" style={{ padding: '10px 8px', color: 'var(--accent-primary)' }}>
                            {j.jobId}
                          </td>
                          <td style={{ padding: '10px 8px' }}>
                            <Badge tone={stateToTone(j.state)}>{j.state}</Badge>
                          </td>
                          <td className="font-mono" style={{ padding: '10px 8px' }}>
                            {j.progress.completedTasks} / {j.progress.totalTasks}
                          </td>
                          <td className="font-mono" style={{ padding: '10px 8px' }}>
                            {j.progress.totalAttempts}
                          </td>
                          <td style={{ padding: '10px 8px', textAlign: 'right' }}>
                            <Link
                              to={`/app/jobs/${encodeURIComponent(j.jobId)}`}
                              onClick={(e) => e.stopPropagation()}
                              className="font-mono"
                              style={{ fontSize: '12px', color: 'var(--accent-primary)' }}
                            >
                              {active ? 'Inspecting' : 'Inspect'}
                            </Link>
                          </td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>

              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginTop: '12px' }}>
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
        </Card>

        {/* Quick Inspection Panel */}
        <Card style={{ padding: 0, position: 'relative', border: selectedDetail ? 'none' : undefined, backgroundColor: selectedDetail ? 'transparent' : undefined }}>
          {!activeSelectionId ? (
            <div style={{ padding: '16px' }}>
              <EmptyState title="Select a job" description="Click any job row to inspect its progress and recovery history." />
            </div>
          ) : detailQuery.isLoading ? (
            <div style={{ padding: '16px' }}>
              <LoadingSkeleton rows={4} />
            </div>
          ) : selectedDetail ? (
            <div style={{ position: 'relative' }}>
              <motion.div
                layoutId={reducedMotion ? undefined : `job-summary-bg-${selectedDetail.jobId}`}
                transition={{ duration: 0.22, ease: [0.22, 1, 0.36, 1] }}
                className="tech-frame"
                style={{
                  position: 'absolute',
                  inset: 0,
                  pointerEvents: 'none',
                  zIndex: 0,
                }}
              />
              <motion.div
                key={selectedDetail.jobId}
                initial={reducedMotion ? false : { opacity: 0, y: 4 }}
                animate={{ opacity: 1, y: 0 }}
                transition={{ duration: 0.18, ease: [0.22, 1, 0.36, 1] }}
                style={{ position: 'relative', zIndex: 1, padding: '16px', display: 'flex', flexDirection: 'column', gap: '14px' }}
              >
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: '10px' }}>
                <div>
                  <div className="font-mono" style={{ fontSize: '11px', color: 'var(--accent-secondary)' }}>
                    {selectedDetail.state.toUpperCase()} · AUTHORITATIVE
                  </div>
                  <h2
                    className="font-display"
                    style={{ fontSize: '20px', fontWeight: 600 }}
                  >
                    {selectedDetail.jobId}
                  </h2>
                </div>
                {canCancelSelected && (
                  <Button
                    size="sm"
                    variant="danger"
                    disabled={cancelMutation.isPending}
                    onClick={() => setPendingCancelJobId(selectedDetail.jobId)}
                  >
                    <XCircle size={13} /> Cancel Job
                  </Button>
                )}
              </div>

              <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: '10px' }}>
                <div style={{ padding: '10px', border: '1px solid var(--border-subtle)', borderRadius: '4px' }}>
                  <div className="font-mono" style={{ fontSize: '10px', color: 'var(--text-muted)' }}>WORKLOAD</div>
                  <div className="font-mono" style={{ fontSize: '13px', marginTop: '2px' }}>{selectedDetail.workload}</div>
                </div>
                <div style={{ padding: '10px', border: '1px solid var(--border-subtle)', borderRadius: '4px' }}>
                  <div className="font-mono" style={{ fontSize: '10px', color: 'var(--text-muted)' }}>AGGREGATE</div>
                  <div className="font-mono" style={{ fontSize: '13px', marginTop: '2px', color: 'var(--accent-primary)' }}>
                    {selectedDetail.primeCount !== undefined
                      ? `${selectedDetail.primeCount.toLocaleString()} primes`
                      : `${selectedDetail.progress.completedTasks}/${selectedDetail.progress.totalTasks} tasks`}
                  </div>
                </div>
              </div>

              <div>
                <div className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)', marginBottom: '8px' }}>
                  TASK & RECOVERY PREVIEW
                </div>
                <div style={{ display: 'flex', flexDirection: 'column', gap: '6px' }}>
                  {selectedDetail.tasks.slice(0, 4).map((t) => (
                    <div
                      key={t.taskId}
                      style={{
                        padding: '8px 10px',
                        border: '1px solid var(--border-subtle)',
                        borderRadius: '4px',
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
                      <Badge tone={stateToTone(t.state)}>{t.state}</Badge>
                    </div>
                  ))}
                </div>
              </div>

              <Link to={`/app/jobs/${encodeURIComponent(selectedDetail.jobId)}`}>
                <Button variant="secondary" style={{ width: '100%' }}>
                  Open Full Execution Explorer <ExternalLink size={14} />
                </Button>
              </Link>
              </motion.div>
            </div>
          ) : null}
        </Card>
      </div>
    </div>
  );
};
