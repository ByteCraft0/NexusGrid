import React, { useState } from 'react';
import { useOutletContext } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { Search } from 'lucide-react';
import { api } from '../api/client';
import { useTheme } from '../app/themeHooks';
import type { ControllerInfo } from '../types/api';
import { Badge, Button, Card, Select } from '../components/UI';
import { stateToTone } from '../components/uiTone';
import { EmptyState, ErrorState, LoadingSkeleton } from '../components/Overlay';

interface OutletCtx {
  controllerInfo?: ControllerInfo;
}

const PAGE_SIZE = 20;

export const EventsPage: React.FC = () => {
  const { controllerInfo } = useOutletContext<OutletCtx>();
  const { refreshIntervalMs } = useTheme();
  const [scope, setScope] = useState<'client' | 'cluster'>('client');
  const [search, setSearch] = useState('');
  const [severity, setSeverity] = useState('all');
  const [eventType, setEventType] = useState('');
  const [offset, setOffset] = useState(0);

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

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: '16px' }}>
      <h1 className="sr-only">Events &amp; Activity</h1>
      <Card style={{ padding: '12px 16px', display: 'flex', flexWrap: 'wrap', justifyContent: 'space-between', alignItems: 'center', gap: '10px' }}>
        <div style={{ fontSize: '13px', display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: '8px' }}>
          <span>Displays persisted records</span>
          <Badge tone="success">AUTHORITATIVE</Badge>
          <span>and computed summaries</span>
          <Badge tone="primary">DERIVED</Badge>
          <span style={{ color: 'var(--text-muted)' }}>· Not a complete security audit-log archive.</span>
        </div>

        {canCluster && (
          <div style={{ display: 'flex', gap: '6px' }}>
            <Button size="sm" variant={effectiveScope === 'client' ? 'primary' : 'secondary'} onClick={() => { setScope('client'); setOffset(0); }}>
              Client Scope
            </Button>
            <Button size="sm" variant={effectiveScope === 'cluster' ? 'primary' : 'secondary'} onClick={() => { setScope('cluster'); setOffset(0); }}>
              Observer Cluster Scope
            </Button>
          </div>
        )}
      </Card>

      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(180px, 1fr))', gap: '10px' }}>
        <div style={{ position: 'relative' }}>
          <Search size={14} style={{ position: 'absolute', left: '10px', top: '11px', color: 'var(--text-muted)' }} />
          <input
            aria-label="Search job ID, task, or worker"
            placeholder="Search job ID, task, worker..."
            value={search}
            onChange={(e) => { setSearch(e.target.value); setOffset(0); }}
            style={{
              width: '100%',
              height: '36px',
              padding: '0 10px 0 32px',
              borderRadius: '4px',
              border: '1px solid var(--border-primary)',
              backgroundColor: 'var(--bg-surface)',
              color: 'var(--text-primary)',
              fontSize: '13px',
            }}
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
        <LoadingSkeleton rows={5} />
      ) : eventsQuery.isError ? (
        <ErrorState message={(eventsQuery.error as Error).message} onRetry={() => void eventsQuery.refetch()} />
      ) : (eventsQuery.data?.events.length ?? 0) === 0 ? (
        <EmptyState title="No matching events" description="No activity records match the current filters." />
      ) : (
        <div style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
          {eventsQuery.data!.events.map((ev) => (
            <Card key={ev.eventId} style={{ padding: '12px 14px' }}>
              <div style={{ display: 'flex', flexWrap: 'wrap', justifyContent: 'space-between', alignItems: 'center', gap: '8px' }}>
                <div style={{ display: 'flex', alignItems: 'center', gap: '10px', flexWrap: 'wrap' }}>
                  <Badge tone={stateToTone(ev.severity)}>{ev.eventType.replace(/_/g, ' ')}</Badge>
                  <span style={{ fontSize: '13px', fontWeight: 500 }}>{ev.summary}</span>
                </div>
                <div style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
                  <Badge tone={stateToTone(ev.source)}>{ev.source}</Badge>
                  <span className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)' }}>
                    {ev.timestamp ?? '—'}
                  </span>
                </div>
              </div>
              {ev.detail && (
                <div className="font-mono" style={{ fontSize: '12px', color: 'var(--text-muted)', marginTop: '6px' }}>
                  {ev.detail}
                </div>
              )}
            </Card>
          ))}

          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginTop: '8px' }}>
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
