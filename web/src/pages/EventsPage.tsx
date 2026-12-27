import React, { useState } from 'react';
import { useOutletContext } from 'react-router-dom';
import { AnimatePresence, motion } from 'motion/react';
import { useQuery } from '@tanstack/react-query';
import { ChevronDown, ChevronUp, Search } from 'lucide-react';
import { api } from '../api/client';
import { useTheme } from '../app/themeHooks';
import { useReportRouteLoading } from '../app/navigationLoadingHooks';
import type { ControllerInfo } from '../types/api';
import { Badge, Button, Select, StatusIndicator } from '../components/UI';
import { SegmentedCapsule } from '../components/controls/ControlSystem';
import { PageHeader } from '../components/DashboardPrimitives';
import { stateToTone } from '../components/uiTone';
import { EmptyState, ErrorState } from '../components/Overlay';
import { EventsSkeleton } from '../components/PageSkeletons';

interface OutletCtx {
  controllerInfo?: ControllerInfo;
}

const PAGE_SIZE = 20;

export const EventsPage: React.FC = () => {
  const { controllerInfo } = useOutletContext<OutletCtx>();
  const { refreshIntervalMs, reducedMotion } = useTheme();
  const [scope, setScope] = useState<'client' | 'cluster'>('client');
  const [search, setSearch] = useState('');
  const [severity, setSeverity] = useState('all');
  const [eventType, setEventType] = useState('');
  const [offset, setOffset] = useState(0);
  const [expandedId, setExpandedId] = useState<string | null>(null);

  const canCluster = Boolean(controllerInfo?.hasObserverIdentity);
  const effectiveScope = scope === 'cluster' && canCluster ? 'cluster' : 'client';

  const eventsQuery = useQuery({
    queryKey: ['events', effectiveScope, search, severity, eventType, offset],
    queryFn: ({ signal }) => {
      const params = { search, severity, eventType, pageSize: PAGE_SIZE, offset };
      return effectiveScope === 'cluster'
        ? api.listClusterActivity(params, signal)
        : api.listClientActivity(params, signal);
    },
    refetchInterval: () => (document.visibilityState === 'visible' ? refreshIntervalMs : false),
  });

  useReportRouteLoading(eventsQuery.isLoading, 'events-data', 'Loading event stream');

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: '24px' }}>
      <PageHeader
        eyebrow="CHRONOLOGICAL LEDGER"
        title="Events &"
        accent="Activity"
        subtitle="Persisted authoritative records alongside computed derived summaries. Not a complete security audit-log archive."
        actions={
          <div style={{ display: 'flex', alignItems: 'center', gap: '12px', flexWrap: 'wrap' }}>
            <StatusIndicator tone="success">AUTHORITATIVE</StatusIndicator>
            <StatusIndicator tone="primary">DERIVED</StatusIndicator>
            {canCluster && (
              <SegmentedCapsule
                id="events-scope"
                ariaLabel="Event scope"
                value={effectiveScope}
                onChange={(next) => {
                  setScope(next);
                  setOffset(0);
                }}
                options={[
                  { key: 'client', label: 'Client Scope' },
                  { key: 'cluster', label: 'Observer Cluster Scope' },
                ]}
              />
            )}
          </div>
        }
      />

      <div data-route-section style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(180px, 1fr))', gap: '16px', alignItems: 'end' }}>
        <div className="nx-field-control-wrap" style={{ position: 'relative' }}>
          <Search size={14} style={{ position: 'absolute', left: '2px', top: '11px', color: 'var(--text-muted)' }} />
          <input
            aria-label="Search job ID, task, or worker"
            placeholder="Search job ID, task, worker..."
            value={search}
            onChange={(e) => { setSearch(e.target.value); setOffset(0); }}
            className="nx-field-input"
            style={{ paddingLeft: '24px' }}
          />
        </div>
        <Select value={severity} onChange={(e) => { setSeverity(e.target.value); setOffset(0); }} aria-label="Filter by severity">
          <option value="all">All Severities</option>
          <option value="info">Info</option>
          <option value="warning">Warning</option>
          <option value="error">Error</option>
        </Select>
        <Select value={eventType} onChange={(e) => { setEventType(e.target.value); setOffset(0); }} aria-label="Filter by event type">
          <option value="">All Event Types</option>
          <option value="job_submitted">job_submitted</option>
          <option value="job_completed">job_completed</option>
          <option value="job_failed">job_failed</option>
          <option value="job_cancelled">job_cancelled</option>
          <option value="attempt_leased">attempt_leased</option>
          <option value="attempt_completed">attempt_completed</option>
          <option value="attempt_expired">attempt_expired</option>
          <option value="worker_registered">worker_registered</option>
          <option value="session_expired">session_expired</option>
        </Select>
      </div>

      {eventsQuery.isLoading ? (
        <EventsSkeleton rows={5} />
      ) : eventsQuery.isError ? (
        <ErrorState message={(eventsQuery.error as Error).message} onRetry={() => void eventsQuery.refetch()} />
      ) : (eventsQuery.data?.events.length ?? 0) === 0 ? (
        <EmptyState title="No matching events" description="No activity records match the current filters." />
      ) : (
        <div
          data-route-section
          style={{
            position: 'relative',
            paddingLeft: '22px',
            borderLeft: '1px solid var(--border-primary)',
            display: 'flex',
            flexDirection: 'column',
          }}
        >
          {eventsQuery.data!.events.map((ev) => {
            const isOpen = expandedId === ev.eventId;
            return (
              <div
                key={ev.eventId}
                style={{
                  position: 'relative',
                  padding: '14px 0',
                  borderBottom: '1px solid var(--border-subtle)',
                }}
              >
                {/* Timeline node dot */}
                <span
                  aria-hidden="true"
                  style={{
                    position: 'absolute',
                    left: '-27px',
                    top: '20px',
                    width: '9px',
                    height: '9px',
                    borderRadius: '9999px',
                    backgroundColor:
                      ev.severity === 'error'
                        ? 'var(--status-error)'
                        : ev.severity === 'warning'
                          ? 'var(--status-warning)'
                          : 'var(--accent-primary)',
                    border: '2px solid var(--bg-canvas)',
                  }}
                />

                <div style={{ display: 'flex', flexWrap: 'wrap', justifyContent: 'space-between', alignItems: 'center', gap: '8px' }}>
                  <div style={{ display: 'flex', alignItems: 'center', gap: '10px', flexWrap: 'wrap' }}>
                    <StatusIndicator tone={stateToTone(ev.severity)}>{ev.eventType.replace(/_/g, ' ')}</StatusIndicator>
                    <span style={{ fontSize: '14px', fontWeight: 500 }}>{ev.summary}</span>
                  </div>
                  <div style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
                    <Badge tone={stateToTone(ev.source)}>{ev.source}</Badge>
                    <span className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)' }}>
                      {ev.timestamp ?? '—'}
                    </span>
                    <Button
                      size="sm"
                      variant="ghost"
                      aria-expanded={isOpen}
                      aria-label={isOpen ? 'Collapse event details' : 'Expand event details'}
                      onClick={() => setExpandedId(isOpen ? null : ev.eventId)}
                      style={{ height: '26px', padding: '0 6px' }}
                    >
                      {isOpen ? <ChevronUp size={14} /> : <ChevronDown size={14} />}
                    </Button>
                  </div>
                </div>
                {ev.detail && (
                  <div className="font-mono" style={{ fontSize: '12px', color: 'var(--text-muted)', marginTop: '6px' }}>
                    {ev.detail}
                  </div>
                )}
                <AnimatePresence initial={false}>
                  {isOpen && (
                    <motion.div
                      initial={reducedMotion ? false : { opacity: 0, height: 0 }}
                      animate={{ opacity: 1, height: 'auto' }}
                      exit={reducedMotion ? undefined : { opacity: 0, height: 0 }}
                      transition={{ duration: reducedMotion ? 0 : 0.18, ease: [0.22, 1, 0.36, 1] }}
                      style={{ overflow: 'hidden' }}
                    >
                      <div
                        className="font-mono"
                        style={{
                          marginTop: '10px',
                          padding: '10px 14px',
                          borderLeft: '2px solid var(--accent-primary)',
                          backgroundColor: 'color-mix(in srgb, var(--bg-elevated) 55%, transparent)',
                          fontSize: '11.5px',
                          color: 'var(--text-muted)',
                          display: 'flex',
                          flexWrap: 'wrap',
                          gap: '16px',
                        }}
                      >
                        <span>event_id: {ev.eventId}</span>
                        <span>source: {ev.source}</span>
                        <span>severity: {ev.severity}</span>
                        {ev.jobId && <span>job: {ev.jobId}</span>}
                        {ev.workerId && <span>worker: {ev.workerId}</span>}
                      </div>
                    </motion.div>
                  )}
                </AnimatePresence>
              </div>
            );
          })}

          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginTop: '14px' }}>
            <span className="font-mono" style={{ fontSize: '12px', color: 'var(--text-muted)' }}>
              Total: {eventsQuery.data!.totalCount}
            </span>
            <div style={{ display: 'flex', gap: '8px' }}>
              <Button size="sm" variant="secondary" disabled={offset === 0} onClick={() => setOffset((o) => Math.max(0, o - PAGE_SIZE))}>
                Prev
              </Button>
              <Button size="sm" variant="secondary" disabled={!eventsQuery.data!.hasMore} onClick={() => setOffset(eventsQuery.data!.nextOffset)}>
                Next
              </Button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
};
