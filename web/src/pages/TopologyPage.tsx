import React, { useMemo, useRef, useState } from 'react';
import { useOutletContext } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { ZoomIn, ZoomOut, Maximize2, List, Network, RotateCcw } from 'lucide-react';
import { api } from '../api/client';
import { useTheme } from '../app/themeHooks';
import type { ControllerInfo, WorkerSummary } from '../types/api';
import { Badge, Button, Card } from '../components/UI';
import { WorkerFanOutGroup } from '../components/WorkerFanOutGroup';
import { stateToTone } from '../components/uiTone';
import { ErrorState, LoadingSkeleton } from '../components/Overlay';

interface OutletCtx {
  controllerInfo?: ControllerInfo;
}

type SelectedNode =
  | { kind: 'controller' }
  | { kind: 'store' }
  | { kind: 'worker'; worker: WorkerSummary };

export const TopologyPage: React.FC = () => {
  const { controllerInfo } = useOutletContext<OutletCtx>();
  const { refreshIntervalMs, reducedMotion } = useTheme();
  const hasObserver = Boolean(controllerInfo?.hasObserverIdentity);

  const [filter, setFilter] = useState<'all' | 'active' | 'expired'>('all');
  const [listMode, setListMode] = useState(false);
  const [selected, setSelected] = useState<SelectedNode>({ kind: 'controller' });

  // Viewport pan & zoom state — preserved across polling refreshes.
  const [zoom, setZoom] = useState(1);
  const [pan, setPan] = useState({ x: 0, y: 0 });
  const dragRef = useRef<{ x: number; y: number; startPanX: number; startPanY: number } | null>(null);

  // Presentation-only drag-lift state for topology worker nodes.
  const [nodeOffsets, setNodeOffsets] = useState<Record<string, { x: number; y: number }>>({});
  const [draggingNodeKey, setDraggingNodeKey] = useState<string | null>(null);
  const svgRef = useRef<SVGSVGElement | null>(null);
  const nodeDragRef = useRef<{
    key: string;
    worker: WorkerSummary;
    startClientX: number;
    startClientY: number;
    origX: number;
    origY: number;
    moved: boolean;
  } | null>(null);

  const hasCustomOffsets = Object.values(nodeOffsets).some((o) => o.x !== 0 || o.y !== 0);

  const toSvgDelta = (dxPx: number, dyPx: number) => {
    const svg = svgRef.current;
    if (!svg) return { dx: dxPx / zoom, dy: dyPx / zoom };
    const rect = svg.getBoundingClientRect();
    const scaleX = rect.width > 0 ? 760 / rect.width : 1;
    const scaleY = rect.height > 0 ? 400 / rect.height : 1;
    return { dx: (dxPx * scaleX) / zoom, dy: (dyPx * scaleY) / zoom };
  };

  const workersQuery = useQuery({
    queryKey: ['topology-workers'],
    queryFn: ({ signal }) => api.listWorkers({ pageSize: 100, offset: 0 }, signal),
    enabled: hasObserver,
    refetchInterval: () => (document.visibilityState === 'visible' ? refreshIntervalMs : false),
  });

  const clusterQuery = useQuery({
    queryKey: ['topology-cluster'],
    queryFn: ({ signal }) => api.getClusterSummary(signal),
    enabled: hasObserver,
    refetchInterval: () => (document.visibilityState === 'visible' ? refreshIntervalMs : false),
  });

  const visibleWorkers = useMemo(() => {
    const all = workersQuery.data?.workers ?? [];
    if (filter === 'active') return all.filter((w) => w.activityState === 'busy' || w.activityState === 'idle');
    if (filter === 'expired') return all.filter((w) => w.activityState === 'expired' || w.activityState === 'unavailable');
    return all.slice(0, 16); // Bound graph complexity
  }, [workersQuery.data, filter]);

  if (!hasObserver) {
    return (
      <ErrorState
        kind="denied"
        title="Observer scope required"
        message={`Principal ${controllerInfo?.callerPrincipal ?? 'client'} cannot inspect cluster topology without an explicit nexusgrid://observer/<id> identity.`}
      />
    );
  }

  const storeBackend = clusterQuery.data?.storeBackend ?? controllerInfo?.storeBackend ?? 'memory';
  const schemaVer = clusterQuery.data?.schemaVersion ?? controllerInfo?.schemaVersion ?? 0;

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: '16px' }}>
      <h1 className="sr-only">Cluster Topology</h1>
      <div style={{ display: 'flex', flexWrap: 'wrap', justifyContent: 'space-between', alignItems: 'center', gap: '10px' }}>
        <div style={{ display: 'flex', gap: '6px', flexWrap: 'wrap', alignItems: 'center' }}>
          <span className="font-mono" style={{ fontSize: '12px', color: 'var(--accent-primary)', marginRight: '6px' }}>
            LIVE TOPOLOGY
          </span>
          {(['all', 'active', 'expired'] as const).map((f) => (
            <Button key={f} size="sm" variant={filter === f ? 'primary' : 'secondary'} onClick={() => setFilter(f)}>
              {f.toUpperCase()}
            </Button>
          ))}
        </div>

        <div style={{ display: 'flex', gap: '6px', alignItems: 'center' }}>
          <Button size="sm" variant="secondary" onClick={() => setListMode((v) => !v)}>
            {listMode ? <Network size={14} /> : <List size={14} />}
            {listMode ? 'Graph View' : 'Accessible List View'}
          </Button>
          {!listMode && (
            <>
              <Button size="sm" variant="secondary" aria-label="Zoom in" onClick={() => setZoom((z) => Math.min(2, +(z + 0.2).toFixed(2)))}>
                <ZoomIn size={14} />
              </Button>
              <Button size="sm" variant="secondary" aria-label="Zoom out" onClick={() => setZoom((z) => Math.max(0.6, +(z - 0.2).toFixed(2)))}>
                <ZoomOut size={14} />
              </Button>
              <Button
                size="sm"
                variant="secondary"
                onClick={() => {
                  setZoom(1);
                  setPan({ x: 0, y: 0 });
                }}
              >
                <Maximize2 size={14} /> Fit
              </Button>
              <Button
                size="sm"
                variant="secondary"
                onClick={() => {
                  setNodeOffsets({});
                  setDraggingNodeKey(null);
                }}
                disabled={!hasCustomOffsets}
              >
                <RotateCcw size={14} /> Reset Layout
              </Button>
            </>
          )}
        </div>
      </div>

      {workersQuery.isLoading ? (
        <LoadingSkeleton rows={5} />
      ) : workersQuery.isError ? (
        <ErrorState message={(workersQuery.error as Error).message} onRetry={() => void workersQuery.refetch()} />
      ) : (
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(320px, 1fr))', gap: '16px', alignItems: 'start' }}>
          {listMode ? (
            <Card style={{ gridColumn: 'span 1' }}>
              <h2 className="font-display" style={{ fontSize: '15px', fontWeight: 600, marginBottom: '10px' }}>
                Cluster Nodes (Accessible List)
              </h2>
              <div style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
                <button
                  onClick={() => setSelected({ kind: 'controller' })}
                  style={{
                    textAlign: 'left',
                    padding: '10px 12px',
                    borderRadius: '4px',
                    border: '1px solid var(--accent-primary)',
                    backgroundColor: 'var(--bg-canvas)',
                    color: 'var(--text-primary)',
                    cursor: 'pointer',
                  }}
                >
                  <div className="font-mono" style={{ fontSize: '13px', fontWeight: 600 }}>
                    Controller ({controllerInfo?.controllerEndpoint ?? 'ctrl'})
                  </div>
                  <div className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)' }}>
                    Primary Controller & Scheduler · {controllerInfo?.securityMode}
                  </div>
                </button>
                <button
                  onClick={() => setSelected({ kind: 'store' })}
                  style={{
                    textAlign: 'left',
                    padding: '10px 12px',
                    borderRadius: '4px',
                    border: '1px solid var(--border-primary)',
                    backgroundColor: 'var(--bg-canvas)',
                    color: 'var(--text-primary)',
                    cursor: 'pointer',
                  }}
                >
                  <div className="font-mono" style={{ fontSize: '13px', fontWeight: 600 }}>
                    {storeBackend === 'postgres' ? 'PostgreSQL Store' : 'MemoryStore (Volatile)'}
                  </div>
                  <div className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)' }}>
                    {storeBackend === 'postgres' ? `Durable State · Schema v${schemaVer}` : 'In-memory volatile store'}
                  </div>
                </button>
                {visibleWorkers.map((w) => (
                  <button
                    key={`${w.principalId}:${w.workerId}`}
                    onClick={() => setSelected({ kind: 'worker', worker: w })}
                    style={{
                      textAlign: 'left',
                      padding: '10px 12px',
                      borderRadius: '4px',
                      border: '1px solid var(--border-primary)',
                      backgroundColor: 'var(--bg-canvas)',
                      color: 'var(--text-primary)',
                      cursor: 'pointer',
                      display: 'flex',
                      justifyContent: 'space-between',
                      alignItems: 'center',
                    }}
                  >
                    <div>
                      <div className="font-mono" style={{ fontSize: '13px', fontWeight: 600 }}>{w.workerId}</div>
                      <div className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)' }}>
                        {w.occupiedSlots}/{w.totalSlots} slots
                      </div>
                    </div>
                    <Badge tone={stateToTone(w.activityState)}>{w.activityState}</Badge>
                  </button>
                ))}
              </div>
            </Card>
          ) : (
            <Card
              style={{ padding: 0, overflow: 'hidden', position: 'relative', userSelect: 'none' }}
            >
              <div
                onPointerDown={(e) => {
                  if (nodeDragRef.current) return;
                  dragRef.current = { x: e.clientX, y: e.clientY, startPanX: pan.x, startPanY: pan.y };
                }}
                onPointerMove={(e) => {
                  if (nodeDragRef.current) {
                    const nd = nodeDragRef.current;
                    const dxPx = e.clientX - nd.startClientX;
                    const dyPx = e.clientY - nd.startClientY;
                    if (!nd.moved && Math.hypot(dxPx, dyPx) > 4) {
                      nd.moved = true;
                      setDraggingNodeKey(nd.key);
                    }
                    if (nd.moved) {
                      const { dx, dy } = toSvgDelta(dxPx, dyPx);
                      setNodeOffsets((prev) => ({
                        ...prev,
                        [nd.key]: { x: nd.origX + dx, y: nd.origY + dy },
                      }));
                    }
                    return;
                  }
                  if (!dragRef.current) return;
                  setPan({
                    x: dragRef.current.startPanX + (e.clientX - dragRef.current.x),
                    y: dragRef.current.startPanY + (e.clientY - dragRef.current.y),
                  });
                }}
                onPointerUp={() => {
                  if (nodeDragRef.current) {
                    const nd = nodeDragRef.current;
                    nodeDragRef.current = null;
                    setDraggingNodeKey(null);
                    if (!nd.moved) {
                      setSelected({ kind: 'worker', worker: nd.worker });
                    }
                    return;
                  }
                  dragRef.current = null;
                }}
                onPointerCancel={() => {
                  nodeDragRef.current = null;
                  setDraggingNodeKey(null);
                  dragRef.current = null;
                }}
                className="tech-grid-bg"
                style={{ height: '420px', cursor: draggingNodeKey ? 'grabbing' : 'grab', touchAction: 'none' }}
              >
                <svg
                  ref={svgRef}
                  viewBox="0 0 760 400"
                  width="100%"
                  height="100%"
                  role="img"
                  aria-label="Interactive cluster topology diagram"
                >
                  <g transform={`translate(${pan.x}, ${pan.y}) scale(${zoom})`}>
                    {/* Storage -> Controller link */}
                    <line x1="210" y1="88" x2="330" y2="88" stroke="var(--accent-secondary)" strokeWidth="1.5" strokeDasharray="4 4" />

                    {/* Controller -> Worker links */}
                    {visibleWorkers.map((w, idx) => {
                      const nodeKey = `${w.principalId}:${w.workerId}`;
                      const cols = Math.max(1, Math.min(4, visibleWorkers.length));
                      const col = idx % cols;
                      const row = Math.floor(idx / cols);
                      const baseWx = 110 + col * 170;
                      const baseWy = 230 + row * 85;
                      const offset = nodeOffsets[nodeKey] ?? { x: 0, y: 0 };
                      const wx = baseWx + offset.x;
                      const wy = baseWy + offset.y;
                      const isDragging = draggingNodeKey === nodeKey;
                      const isSelected = selected.kind === 'worker' && selected.worker.workerId === w.workerId;
                      const isExpired = w.activityState === 'expired' || w.activityState === 'unavailable';
                      const stroke = isExpired
                        ? 'var(--status-error)'
                        : w.activityState === 'busy'
                          ? 'var(--accent-primary)'
                          : 'var(--accent-secondary)';
                      const cx = wx + 70;
                      const cy = wy + 28;
                      return (
                        <g key={nodeKey}>
                          <line
                            x1="400"
                            y1="118"
                            x2={wx + 70}
                            y2={wy}
                            stroke={stroke}
                            strokeWidth={isDragging ? 2 : 1.5}
                            strokeDasharray="4 4"
                          />
                          <g
                            data-topology-worker={w.workerId}
                            data-dragging={isDragging ? 'true' : 'false'}
                            tabIndex={0}
                            role="button"
                            aria-label={`Worker ${w.workerId}, ${w.activityState}, ${w.occupiedSlots} of ${w.totalSlots} slots`}
                            onKeyDown={(e) => {
                              if (e.key === 'Enter' || e.key === ' ') {
                                e.preventDefault();
                                setSelected({ kind: 'worker', worker: w });
                              }
                            }}
                            onPointerDown={(e) => {
                              e.stopPropagation();
                              e.currentTarget.setPointerCapture?.(e.pointerId);
                              nodeDragRef.current = {
                                key: nodeKey,
                                worker: w,
                                startClientX: e.clientX,
                                startClientY: e.clientY,
                                origX: offset.x,
                                origY: offset.y,
                                moved: false,
                              };
                            }}
                            transform={
                              isDragging && !reducedMotion
                                ? `translate(${cx}, ${cy - 4}) scale(1.04) translate(${-cx}, ${-cy})`
                                : undefined
                            }
                            style={{
                              cursor: isDragging ? 'grabbing' : 'grab',
                              filter:
                                isDragging && !reducedMotion
                                  ? 'drop-shadow(0 10px 16px rgba(0, 0, 0, 0.38))'
                                  : undefined,
                            }}
                          >
                            <rect
                              x={wx}
                              y={wy}
                              width="140"
                              height="56"
                              rx="4"
                              fill="var(--bg-surface)"
                              stroke={isDragging ? 'var(--accent-primary)' : stroke}
                              strokeWidth={isDragging ? 2.2 : isSelected ? 2 : 1.2}
                            />
                            <text x={wx + 70} y={wy + 22} textAnchor="middle" fill="var(--text-primary)" fontSize="11" fontFamily="Geist Mono, monospace">
                              {w.workerId}
                            </text>
                            <text x={wx + 70} y={wy + 40} textAnchor="middle" fill={stroke} fontSize="10" fontFamily="Geist Mono, monospace">
                              {w.activityState.toUpperCase()} · {w.occupiedSlots}/{w.totalSlots} slots
                            </text>
                          </g>
                        </g>
                      );
                    })}

                    {/* Storage Node */}
                    <g onClick={() => setSelected({ kind: 'store' })} style={{ cursor: 'pointer' }}>
                      <rect
                        x="60"
                        y="60"
                        width="150"
                        height="56"
                        rx="4"
                        fill="var(--bg-surface)"
                        stroke="var(--accent-secondary)"
                        strokeWidth={selected.kind === 'store' ? 2 : 1.2}
                      />
                      <text x="135" y="83" textAnchor="middle" fill="var(--accent-secondary)" fontSize="11" fontFamily="Geist Mono, monospace">
                        {storeBackend === 'postgres' ? 'POSTGRESQL' : 'MEMORY STORE'}
                      </text>
                      <text x="135" y="100" textAnchor="middle" fill="var(--text-muted)" fontSize="9.5" fontFamily="Geist Mono, monospace">
                        {storeBackend === 'postgres' ? `DURABLE · SCHEMA v${schemaVer}` : 'VOLATILE'}
                      </text>
                    </g>

                    {/* Controller Node */}
                    <g onClick={() => setSelected({ kind: 'controller' })} style={{ cursor: 'pointer' }}>
                      <rect
                        x="330"
                        y="58"
                        width="170"
                        height="60"
                        rx="4"
                        fill="var(--accent-primary-container)"
                        stroke="var(--accent-primary)"
                        strokeWidth={selected.kind === 'controller' ? 2 : 1.5}
                      />
                      <text x="415" y="83" textAnchor="middle" fill="var(--accent-primary)" fontSize="12" fontWeight="600" fontFamily="Geist Mono, monospace">
                        CONTROLLER
                      </text>
                      <text x="415" y="102" textAnchor="middle" fill="var(--text-primary)" fontSize="9.5" fontFamily="Geist Mono, monospace">
                        {controllerInfo?.securityMode ?? 'mtls'} · Scheduler Active
                      </text>
                    </g>
                  </g>
                </svg>
              </div>
              <div
                style={{
                  padding: '8px 14px',
                  borderTop: '1px solid var(--border-primary)',
                  display: 'flex',
                  justifyContent: 'space-between',
                  fontSize: '11px',
                  color: 'var(--text-muted)',
                }}
                className="font-mono"
              >
                <span>Click node to inspect · Drag node to lift · Drag canvas to pan</span>
                <span>Zoom: {Math.round(zoom * 100)}%</span>
              </div>
            </Card>
          )}

          {/* Selected Node Inspector + Operational Worker Fan-Out */}
          <div style={{ display: 'flex', flexDirection: 'column', gap: '16px' }}>
          <Card>
            {selected.kind === 'controller' && (
              <div style={{ display: 'flex', flexDirection: 'column', gap: '10px' }}>
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                  <span className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)' }}>SELECTED NODE</span>
                  <Badge tone="success">ONLINE</Badge>
                </div>
                <h2 className="font-display" style={{ fontSize: '20px', fontWeight: 600 }}>Controller</h2>
                <div className="font-mono" style={{ fontSize: '12px', color: 'var(--text-muted)', lineHeight: '22px' }}>
                  <div>Endpoint: {controllerInfo?.controllerEndpoint}</div>
                  <div>Transport: gRPC over {controllerInfo?.securityMode} {controllerInfo?.negotiatedTlsVersion}</div>
                  <div>Store: {storeBackend} (epoch {clusterQuery.data?.authorityEpoch ?? 0})</div>
                  <div>Workers: {clusterQuery.data?.totalWorkers ?? 0} registered</div>
                  <div>Network Latency: Unavailable (not measured)</div>
                </div>
              </div>
            )}
            {selected.kind === 'store' && (
              <div style={{ display: 'flex', flexDirection: 'column', gap: '10px' }}>
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                  <span className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)' }}>SELECTED NODE</span>
                  <Badge tone="secondary">{storeBackend.toUpperCase()}</Badge>
                </div>
                <h2 className="font-display" style={{ fontSize: '20px', fontWeight: 600 }}>
                  {storeBackend === 'postgres' ? 'PostgreSQL Store' : 'MemoryStore'}
                </h2>
                <div className="font-mono" style={{ fontSize: '12px', color: 'var(--text-muted)', lineHeight: '22px' }}>
                  <div>Backend: {storeBackend}</div>
                  <div>Schema Version: v{schemaVer}</div>
                  <div>Authority Epoch: {clusterQuery.data?.authorityEpoch ?? 0}</div>
                </div>
              </div>
            )}
            {selected.kind === 'worker' && (
              <div style={{ display: 'flex', flexDirection: 'column', gap: '10px' }}>
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                  <span className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)' }}>SELECTED WORKER</span>
                  <Badge tone={stateToTone(selected.worker.activityState)}>{selected.worker.activityState}</Badge>
                </div>
                <h2 className="font-display" style={{ fontSize: '20px', fontWeight: 600 }}>
                  {selected.worker.workerId}
                </h2>
                <div className="font-mono" style={{ fontSize: '12px', color: 'var(--text-muted)', lineHeight: '22px', wordBreak: 'break-all' }}>
                  <div>Principal: {selected.worker.principalUri || selected.worker.principalId}</div>
                  <div>Session: {selected.worker.sessionId}</div>
                  <div>Slots: {selected.worker.occupiedSlots} / {selected.worker.totalSlots} occupied</div>
                  <div>Last Heartbeat: {selected.worker.lastHeartbeatAt ?? '—'}</div>
                  <div>Network Latency: Unavailable (not measured)</div>
                </div>
              </div>
            )}
          </Card>

          <Card>
            <div className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)', marginBottom: '8px' }}>
              OPERATIONAL WORKER FLEET
            </div>
            <WorkerFanOutGroup
              workers={visibleWorkers}
              onSelectWorker={(w) => setSelected({ kind: 'worker', worker: w })}
            />
          </Card>
          </div>
        </div>
      )}
    </div>
  );
};
