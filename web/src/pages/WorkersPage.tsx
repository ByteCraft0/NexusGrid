import React, { useState } from 'react';
import { useOutletContext } from 'react-router-dom';
import { motion } from 'motion/react';
import { useQuery } from '@tanstack/react-query';
import { Search, LayoutGrid, List as ListIcon } from 'lucide-react';
import { api } from '../api/client';
import { useTheme } from '../app/themeHooks';
import { useReportRouteLoading } from '../app/navigationLoadingHooks';
import type { ControllerInfo, WorkerSummary } from '../types/api';
import { Badge, StatusIndicator } from '../components/UI';
import { ActionControl, SegmentedCapsule } from '../components/controls/ControlSystem';
import { PageHeader, UnderlineTabs } from '../components/DashboardPrimitives';
import { stateToTone } from '../components/uiTone';
import { Drawer, EmptyState, ErrorState } from '../components/Overlay';
import { WorkersSkeleton } from '../components/PageSkeletons';

interface OutletCtx {
  controllerInfo?: ControllerInfo;
}

const ACTIVITY_FILTERS = ['all', 'busy', 'idle', 'expired', 'unavailable'] as const;

export const WorkersPage: React.FC = () => {
  const { controllerInfo } = useOutletContext<OutletCtx>();
  const { refreshIntervalMs, reducedMotion } = useTheme();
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

  useReportRouteLoading(hasObserver && workersQuery.isLoading, 'workers-data', 'Loading workers');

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
    <div style={{ display: 'flex', flexDirection: 'column', gap: '24px' }}>
      <PageHeader
        eyebrow="OPERATOR READ-ONLY · OBSERVER SCOPE"
        title="Compute"
        accent="Workers"
        subtitle="Authenticated worker sessions, heartbeats, and slot capacities. Hardware CPU/RAM metrics are not exposed."
        actions={
          <div className="font-mono" style={{ fontSize: '12px', color: 'var(--text-muted)' }}>
            {busyCount} BUSY · {idleCount} IDLE · {expiredCount} EXPIRED · {unavailCount} UNAVAILABLE
          </div>
        }
      />

      <div data-route-section style={{ display: 'flex', flexWrap: 'wrap', justifyContent: 'space-between', gap: '12px', alignItems: 'center' }}>
        <div className="nx-field-control-wrap" style={{ position: 'relative', flex: '1 1 240px', maxWidth: '340px' }}>
          <Search size={14} style={{ position: 'absolute', left: '2px', top: '11px', color: 'var(--text-muted)' }} />
          <input
            aria-label="Filter by worker ID or session"
            placeholder="Filter by worker ID or session..."
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            className="nx-field-input"
            style={{ paddingLeft: '24px' }}
          />
        </div>

        <SegmentedCapsule
          id="workers-view-mode"
          ariaLabel="Workers view mode"
          value={viewMode}
          onChange={setViewMode}
          options={[
            { key: 'table', label: 'Table', icon: <ListIcon size={13} /> },
            { key: 'cards', label: 'Grid', icon: <LayoutGrid size={13} /> },
          ]}
        />
      </div>

      <div data-route-section>
        <UnderlineTabs
          id="workers-activity-filter"
          items={ACTIVITY_FILTERS.map((st) => ({ key: st, label: st }))}
          activeKey={activityFilter}
          onChange={setActivityFilter}
        />
      </div>

      {workersQuery.isLoading ? (
        <WorkersSkeleton rows={5} />
      ) : workersQuery.isError ? (
        <ErrorState message={(workersQuery.error as Error).message} onRetry={() => void workersQuery.refetch()} />
      ) : workers.length === 0 ? (
        <EmptyState
          title="No workers available"
          description="Submitted jobs remain queued in the store until an authenticated worker registers."
        />
      ) : viewMode === 'table' ? (
        <div className="dash-ledger-wrap" data-route-section>
          <table className="dash-ledger-table">
            <thead>
              <tr>
                <th>Worker ID</th>
                <th>State</th>
                <th>Slot Capacity</th>
                <th>Active Jobs</th>
                <th>Last Heartbeat</th>
              </tr>
            </thead>
            <tbody>
              {workers.map((w) => (
                <tr
                  key={`${w.principalId}:${w.workerId}`}
                  className={selectedWorker?.workerId === w.workerId ? 'selected' : ''}
                  onClick={() => setSelectedWorker(w)}
                  style={{ cursor: 'pointer' }}
                >
                  <td className="font-mono" style={{ color: 'var(--accent-primary)', fontWeight: 500 }}>
                    {w.workerId}
                  </td>
                  <td>
                    <StatusIndicator tone={stateToTone(w.activityState)}>{w.activityState}</StatusIndicator>
                  </td>
                  <td>
                    <div style={{ display: 'flex', alignItems: 'center', gap: '10px' }}>
                      <div style={{ display: 'flex', gap: '3px' }} aria-hidden="true">
                        {Array.from({ length: Math.max(1, w.totalSlots) }).map((_, idx) => (
                          <span
                            key={idx}
                            style={{
                              width: '12px',
                              height: '6px',
                              borderRadius: '1px',
                              backgroundColor: idx < w.occupiedSlots ? 'var(--accent-primary)' : 'var(--border-primary)',
                            }}
                          />
                        ))}
                      </div>
                      <span className="font-mono" style={{ fontSize: '12px' }}>
                        {w.occupiedSlots} / {w.totalSlots} used
                      </span>
                    </div>
                  </td>
                  <td className="font-mono">
                    {(w.activeJobIds ?? []).length > 0 ? w.activeJobIds.join(', ') : 'None'}
                  </td>
                  <td className="font-mono" style={{ color: 'var(--text-muted)' }}>
                    {w.lastHeartbeatAt ?? '—'}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : (
        <div
          data-route-section
          style={{
            display: 'grid',
            gridTemplateColumns: 'repeat(auto-fit, minmax(260px, 1fr))',
            gap: '24px',
          }}
        >
          {workers.map((w) => (
            <motion.div
              key={`${w.principalId}:${w.workerId}`}
              whileHover={reducedMotion ? undefined : { y: -2 }}
              transition={{ duration: 0.16 }}
              onClick={() => setSelectedWorker(w)}
              style={{
                padding: '16px 0 16px 16px',
                borderLeft: `2px solid ${w.activityState === 'busy' ? 'var(--accent-primary)' : w.activityState === 'idle' ? 'var(--accent-secondary)' : 'var(--border-primary)'}`,
                borderBottom: '1px solid var(--border-subtle)',
                cursor: 'pointer',
              }}
            >
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '10px' }}>
                <span className="font-mono" style={{ fontSize: '14px', fontWeight: 600, color: 'var(--accent-primary)' }}>
                  {w.workerId}
                </span>
                <StatusIndicator tone={stateToTone(w.activityState)}>{w.activityState}</StatusIndicator>
              </div>
              <div className="font-mono" style={{ fontSize: '12px', color: 'var(--text-muted)', lineHeight: '21px' }}>
                <div>Slots: {w.occupiedSlots} / {w.totalSlots}</div>
                <div>Session: {w.sessionId}</div>
                <div>Heartbeat: {w.lastHeartbeatAt ?? '—'}</div>
              </div>
              <div style={{ marginTop: '12px' }}>
                <ActionControl
                  size="sm"
                  variant="corner-bracket"
                  onClick={(e) => {
                    e.stopPropagation();
                    setSelectedWorker(w);
                  }}
                >
                  Inspect Worker
                </ActionControl>
              </div>
            </motion.div>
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
          <div style={{ display: 'flex', flexDirection: 'column', gap: '16px' }}>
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

            <div style={{ paddingTop: '12px', borderTop: '1px solid var(--border-subtle)' }}>
              <div className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)', marginBottom: '8px' }}>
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
              <div style={{ paddingTop: '12px', borderTop: '1px solid var(--border-subtle)' }}>
                <div className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)', marginBottom: '8px' }}>
                  ACTIVE SLOT ASSIGNMENTS
                </div>
                <div style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
                  {workerDetailQuery.data.slots.map((sl) => (
                    <div key={sl.slotId} style={{ paddingLeft: '10px', borderLeft: '2px solid var(--accent-primary)', fontSize: '12px' }} className="font-mono">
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
