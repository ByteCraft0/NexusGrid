import React, { useState } from 'react';
import { AnimatePresence, motion } from 'motion/react';
import { ChevronDown, ChevronUp } from 'lucide-react';
import type { WorkerSummary } from '../types/api';
import { useTheme } from '../app/themeHooks';
import { Badge } from './UI';
import { stateToTone } from './uiTone';

export const WorkerFanOutGroup: React.FC<{
  workers: WorkerSummary[];
  onSelectWorker?: (w: WorkerSummary) => void;
}> = ({ workers, onSelectWorker }) => {
  const [expanded, setExpanded] = useState(false);
  const { reducedMotion } = useTheme();

  if (workers.length === 0) {
    return (
      <div className="font-mono" style={{ fontSize: '12px', color: 'var(--text-muted)' }}>
        No registered workers in fleet.
      </div>
    );
  }

  const totalFree = workers.reduce((acc, w) => acc + Math.max(0, w.totalSlots - w.occupiedSlots), 0);
  const totalSlots = workers.reduce((acc, w) => acc + w.totalSlots, 0);

  const stateColor = (state: string) =>
    state === 'busy'
      ? 'var(--accent-primary)'
      : state === 'idle'
        ? 'var(--accent-secondary)'
        : 'var(--status-error)';

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: '10px' }}>
      <button
        type="button"
        aria-expanded={expanded}
        onClick={() => setExpanded((v) => !v)}
        style={{
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: '12px',
          width: '100%',
          padding: '10px 12px',
          borderRadius: '4px',
          border: `1px solid ${expanded ? 'var(--accent-primary)' : 'var(--border-primary)'}`,
          backgroundColor: 'var(--bg-canvas)',
          color: 'var(--text-primary)',
          cursor: 'pointer',
          textAlign: 'left',
          transition: reducedMotion ? 'none' : 'border-color 140ms var(--ease-out)',
        }}
      >
        <div style={{ display: 'flex', alignItems: 'center', gap: '12px', minWidth: 0 }}>
          {/* Compact stacked worker indicator group */}
          <div style={{ display: 'flex', alignItems: 'center' }} aria-hidden="true">
            {workers.slice(0, 4).map((w, idx) => (
              <span
                key={`${w.principalId}:${w.workerId}`}
                className="font-mono"
                style={{
                  display: 'inline-flex',
                  alignItems: 'center',
                  gap: '5px',
                  padding: '3px 7px',
                  fontSize: '11px',
                  fontWeight: 600,
                  borderRadius: '4px',
                  backgroundColor: 'var(--bg-elevated)',
                  border: `1px solid ${stateColor(w.activityState)}`,
                  color: 'var(--text-primary)',
                  marginLeft: idx === 0 ? 0 : expanded ? '6px' : '-10px',
                  zIndex: 10 - idx,
                  boxShadow: '0 2px 6px rgba(0, 0, 0, 0.2)',
                  transition: reducedMotion ? 'none' : 'margin-left 220ms var(--ease-out)',
                }}
              >
                <span
                  style={{
                    width: '6px',
                    height: '6px',
                    borderRadius: '9999px',
                    backgroundColor: stateColor(w.activityState),
                  }}
                />
                {w.workerId}
              </span>
            ))}
            {workers.length > 4 && (
              <span
                className="font-mono"
                style={{
                  marginLeft: expanded ? '6px' : '-6px',
                  padding: '3px 6px',
                  fontSize: '10px',
                  borderRadius: '4px',
                  backgroundColor: 'var(--bg-surface)',
                  border: '1px solid var(--border-primary)',
                  color: 'var(--text-muted)',
                  transition: reducedMotion ? 'none' : 'margin-left 220ms var(--ease-out)',
                }}
              >
                +{workers.length - 4}
              </span>
            )}
          </div>

          <span className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)', whiteSpace: 'nowrap' }}>
            {workers.length} {workers.length === 1 ? 'worker' : 'workers'} · {totalFree}/{totalSlots} free
          </span>
        </div>

        <span style={{ display: 'inline-flex', alignItems: 'center', gap: '4px', color: 'var(--accent-primary)', fontSize: '11px' }} className="font-mono">
          {expanded ? 'Collapse' : 'Fan out'}
          {expanded ? <ChevronUp size={14} /> : <ChevronDown size={14} />}
        </span>
      </button>

      <AnimatePresence initial={false}>
        {expanded && (
          <motion.div
            initial={reducedMotion ? false : { opacity: 0, height: 0 }}
            animate={{ opacity: 1, height: 'auto' }}
            exit={reducedMotion ? undefined : { opacity: 0, height: 0 }}
            transition={{ duration: reducedMotion ? 0 : 0.22 }}
            style={{ overflow: 'hidden' }}
          >
            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(210px, 1fr))', gap: '8px', paddingTop: '2px' }}>
              {workers.map((w, idx) => {
                const freeSlots = Math.max(0, w.totalSlots - w.occupiedSlots);
                const connected = w.activityState === 'busy' || w.activityState === 'idle';
                return (
                  <motion.div
                    key={`${w.principalId}:${w.workerId}`}
                    initial={reducedMotion ? false : { opacity: 0, y: -6, scale: 0.96 }}
                    animate={{ opacity: 1, y: 0, scale: 1 }}
                    transition={{
                      duration: reducedMotion ? 0 : 0.18,
                      delay: reducedMotion ? 0 : Math.min(idx * 0.04, 0.28),
                    }}
                    onClick={onSelectWorker ? () => onSelectWorker(w) : undefined}
                    role={onSelectWorker ? 'button' : undefined}
                    tabIndex={onSelectWorker ? 0 : undefined}
                    onKeyDown={
                      onSelectWorker
                        ? (e) => {
                            if (e.key === 'Enter' || e.key === ' ') {
                              e.preventDefault();
                              onSelectWorker(w);
                            }
                          }
                        : undefined
                    }
                    style={{
                      padding: '10px 12px',
                      borderRadius: '4px',
                      border: '1px solid var(--border-primary)',
                      backgroundColor: 'var(--bg-elevated)',
                      cursor: onSelectWorker ? 'pointer' : 'default',
                      display: 'flex',
                      flexDirection: 'column',
                      gap: '6px',
                    }}
                  >
                    <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '6px' }}>
                      <span className="font-mono" style={{ fontSize: '12px', fontWeight: 600, color: 'var(--accent-primary)' }}>
                        {w.workerId}
                      </span>
                      <Badge tone={stateToTone(w.activityState)}>{w.activityState}</Badge>
                    </div>
                    <div className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)', lineHeight: '18px' }}>
                      <div>
                        Slots: <span style={{ color: 'var(--text-primary)' }}>{freeSlots} free</span> ({w.occupiedSlots}/{w.totalSlots} used)
                      </div>
                      <div style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                        Session: {connected ? 'CONNECTED' : 'STALE'} · {w.sessionId}
                      </div>
                      <div>
                        Heartbeat: {w.lastHeartbeatAt ? new Date(w.lastHeartbeatAt).toISOString().slice(11, 19) + 'Z' : '—'}
                      </div>
                    </div>
                  </motion.div>
                );
              })}
            </div>
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  );
};
