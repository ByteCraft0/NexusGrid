import React, { useState } from 'react';
import { useOutletContext } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { Search, LayoutGrid, List as ListIcon } from 'lucide-react';
import { api } from '../api/client';
import { useTheme } from '../app/themeHooks';
import type { ControllerInfo, WorkerSummary } from '../types/api';
import { Badge, Button, Card } from '../components/UI';
import { stateToTone } from '../components/uiTone';
import { Drawer, EmptyState, ErrorState, LoadingSkeleton } from '../components/Overlay';

interface OutletCtx {
  controllerInfo?: ControllerInfo;
}

export const WorkersPage: React.FC = () => {
  const { controllerInfo } = useOutletContext<OutletCtx>();
  const { refreshIntervalMs } = useTheme();
  const [search, setSearch] = useState('');
  const [activityFilter, setActivityFilter] = useState('all');
  const [viewMode, setViewMode] = useState<'table' | 'cards'>('table');
  const [selectedWorker, setSelectedWorker] = useState<WorkerSummary | null>(null);

  const hasObserver = Boolean(controllerInfo?.hasObserverIdentity);

  const workersQuery = useQuery({
    queryKey: ['workers', search, activityFilter],
    queryFn: ({ signal }) =>
      api.listWorkers({ search, activity: activityFilter, pageSize: 100, offset: 0 }, signal),
    enabled: hasObserver,
    refetchInterval: () => (document.visibilityState === 'visible' ? refreshIntervalMs : false),
  });

  const workerDetailQuery = useQuery({
    queryKey: ['worker-detail', selectedWorker?.workerId, selectedWorker?.principalId],
    queryFn: ({ signal }) =>
      api.getWorker(selectedWorker!.workerId, selectedWorker!.principalId, signal),
    enabled: hasObserver && Boolean(selectedWorker),
  });

  if (!hasObserver) {
    return (
      <ErrorState
        kind="denied"
        title="Observer scope required"
        message={`Principal ${controllerInfo?.callerPrincipal ?? 'client'} is restricted to client-owned jobs. Configure an explicit nexusgrid://observer/<id> certificate on the gateway to inspect cluster workers.`}
      />
    );
  }

  const workers = workersQuery.data?.workers ?? [];
  const busyCount = workers.filter((w) => w.activityState === 'busy').length;
  const idleCount = workers.filter((w) => w.activityState === 'idle').length;
  const expiredCount = workers.filter((w) => w.activityState === 'expired').length;
  const unavailCount = workers.filter((w) => w.activityState === 'unavailable').length;

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: '16px' }}>
      <h1 className="sr-only">Workers Monitoring</h1>
      <Card style={{ padding: '12px 16px', display: 'flex', flexWrap: 'wrap', justifyContent: 'space-between', alignItems: 'center', gap: '10px' }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: '10px', flexWrap: 'wrap', fontSize: '13px' }}>
          <Badge tone="secondary">OPERATOR READ-ONLY</Badge>
          <span>Authenticated worker sessions and slot capacities. Hardware CPU/RAM metrics are not exposed.</span>
        </div>
        <div className="font-mono" style={{ fontSize: '12px', color: 'var(--text-muted)' }}>
          {busyCount} BUSY · {idleCount} IDLE · {expiredCount} EXPIRED · {unavailCount} UNAVAILABLE
        </div>
      </Card>

      <div style={{ display: 'flex', flexWrap: 'wrap', justifyContent: 'space-between', gap: '10px', alignItems: 'center' }}>
        <div style={{ display: 'flex', flexWrap: 'wrap', gap: '8px', alignItems: 'center', flex: '1 1 300px' }}>
          <div style={{ position: 'relative', flex: '1 1 220px', maxWidth: '320px' }}>
            <Search size={14} style={{ position: 'absolute', left: '10px', top: '11px', color: 'var(--text-muted)' }} />
            <input
              aria-label="Filter by worker ID or session"
              placeholder="Filter by worker ID or session..."
              value={search}
              onChange={(e) => setSearch(e.target.value)}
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
          {(['all', 'busy', 'idle', 'expired', 'unavailable'] as const).map((st) => (
            <Button
              key={st}
              size="sm"
              variant={activityFilter === st ? 'primary' : 'secondary'}
              onClick={() => setActivityFilter(st)}
            >
              {st.toUpperCase()}
            </Button>
          ))}
        </div>

        <div style={{ display: 'flex', gap: '4px' }}>
          <Button size="sm" variant={viewMode === 'table' ? 'primary' : 'secondary'} onClick={() => setViewMode('table')}>
            <ListIcon size={14} /> Table
          </Button>
          <Button size="sm" variant={viewMode === 'cards' ? 'primary' : 'secondary'} onClick={() => setViewMode('cards')}>
            <LayoutGrid size={14} /> Cards
          </Button>
        </div>
      </div>

      {workersQuery.isLoading ? (
        <LoadingSkeleton rows={5} />
      ) : workersQuery.isError ? (
        <ErrorState message={(workersQuery.error as Error).message} onRetry={() => void workersQuery.refetch()} />
      ) : workers.length === 0 ? (
        <EmptyState
          title="No workers available"
          description="Submitted jobs remain queued in the store until an authenticated worker registers."
        />
      ) : viewMode === 'table' ? (
        <Card style={{ overflowX: 'auto' }}>
          <table style={{ width: '100%', borderCollapse: 'collapse', fontSize: '13px' }}>
            <thead>
              <tr className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)', textAlign: 'left', borderBottom: '1px solid var(--border-primary)' }}>
                <th style={{ padding: '8px' }}>WORKER ID</th>
                <th style={{ padding: '8px' }}>STATE</th>
                <th style={{ padding: '8px' }}>SLOTS</th>
                <th style={{ padding: '8px' }}>ACTIVE JOBS</th>
                <th style={{ padding: '8px' }}>LAST HEARTBEAT</th>
              </tr>
            </thead>
            <tbody>
              {workers.map((w) => (
                <tr
                  key={`${w.principalId}:${w.workerId}`}
                  onClick={() => setSelectedWorker(w)}
                  style={{
                    borderBottom: '1px solid var(--border-subtle)',
                    cursor: 'pointer',
                    backgroundColor: selectedWorker?.workerId === w.workerId ? 'var(--bg-elevated)' : 'transparent',
                  }}
                >
                  <td className="font-mono" style={{ padding: '10px 8px', color: 'var(--accent-primary)' }}>
                    {w.workerId}
                  </td>
                  <td style={{ padding: '10px 8px' }}>
                    <Badge tone={stateToTone(w.activityState)}>{w.activityState}</Badge>
                  </td>
                  <td className="font-mono" style={{ padding: '10px 8px' }}>
                    {w.occupiedSlots} / {w.totalSlots} used
                  </td>
                  <td className="font-mono" style={{ padding: '10px 8px' }}>
                    {(w.activeJobIds ?? []).length > 0 ? w.activeJobIds.join(', ') : 'None'}
                  </td>
                  <td className="font-mono" style={{ padding: '10px 8px', color: 'var(--text-muted)' }}>
                    {w.lastHeartbeatAt ?? '—'}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </Card>
      ) : (
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(260px, 1fr))', gap: '12px' }}>
          {workers.map((w) => (
            <Card key={`${w.principalId}:${w.workerId}`}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '8px' }}>
                <span className="font-mono" style={{ fontWeight: 600, color: 'var(--accent-primary)' }}>
                  {w.workerId}
                </span>
                <Badge tone={stateToTone(w.activityState)}>{w.activityState}</Badge>
              </div>
              <div className="font-mono" style={{ fontSize: '12px', color: 'var(--text-muted)', lineHeight: '20px' }}>
                <div>Slots: {w.occupiedSlots} / {w.totalSlots}</div>
                <div>Session: {w.sessionId}</div>
                <div>Heartbeat: {w.lastHeartbeatAt ?? '—'}</div>
              </div>
              <Button size="sm" variant="secondary" style={{ marginTop: '10px', width: '100%' }} onClick={() => setSelectedWorker(w)}>
                Inspect Worker
              </Button>
            </Card>
          ))}
        </div>
      )}

      <Drawer
        open={Boolean(selectedWorker)}
        onClose={() => setSelectedWorker(null)}
        title={selectedWorker?.workerId ?? ''}
        subtitle="WORKER INSPECTION"
      >
        {selectedWorker && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: '14px' }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
              <span className="font-mono" style={{ fontSize: '12px', color: 'var(--text-muted)' }}>Activity State</span>
              <Badge tone={stateToTone(selectedWorker.activityState)}>{selectedWorker.activityState}</Badge>
            </div>
            <div className="font-mono" style={{ fontSize: '12px', lineHeight: '22px', wordBreak: 'break-all' }}>
              <div>Session ID: {selectedWorker.sessionId}</div>
              <div>Principal: {selectedWorker.principalUri || selectedWorker.principalId}</div>
              <div>Workloads: {selectedWorker.supportedWorkloads.join(', ')}</div>
              <div>Registered: {selectedWorker.registeredAt ?? '—'}</div>
              <div>Last Heartbeat: {selectedWorker.lastHeartbeatAt ?? '—'}</div>
              <div style={{ color: 'var(--text-muted)' }}>CPU / Memory: Unavailable (not exposed)</div>
            </div>

            <div>
              <div className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)', marginBottom: '6px' }}>
                SLOT FAN-OUT ({selectedWorker.occupiedSlots} / {selectedWorker.totalSlots} occupied)
              </div>
              <div style={{ display: 'grid', gridTemplateColumns: `repeat(${Math.max(1, selectedWorker.totalSlots)}, 1fr)`, gap: '4px' }}>
                {Array.from({ length: selectedWorker.totalSlots }).map((_, idx) => (
                  <div
                    key={idx}
                    style={{
                      height: '8px',
                      borderRadius: '2px',
                      backgroundColor: idx < selectedWorker.occupiedSlots ? 'var(--accent-secondary)' : 'var(--bg-elevated)',
                      border: '1px solid var(--border-primary)',
                    }}
                  />
                ))}
              </div>
            </div>

            {workerDetailQuery.data && workerDetailQuery.data.slots.length > 0 && (
              <div>
                <div className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)', marginBottom: '6px' }}>
                  ACTIVE SLOT ASSIGNMENTS
                </div>
                <div style={{ display: 'flex', flexDirection: 'column', gap: '6px' }}>
                  {workerDetailQuery.data.slots.map((sl) => (
                    <div key={sl.slotId} style={{ padding: '8px 10px', border: '1px solid var(--border-subtle)', borderRadius: '4px', fontSize: '12px' }} className="font-mono">
                      <div>{sl.slotId} → {sl.taskId}</div>
                      <div style={{ color: 'var(--text-muted)', fontSize: '11px' }}>
                        job: {sl.jobId} · lease expires: {sl.leaseExpiresAt ?? '—'}
                      </div>
                    </div>
                  ))}
                </div>
              </div>
            )}
          </div>
        )}
      </Drawer>
    </div>
  );
};
