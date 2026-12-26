import React, { useRef, useState } from 'react';
import { Link } from 'react-router-dom';
import { ExternalLink, XCircle, RotateCcw } from 'lucide-react';
import type { JobSummary } from '../types/api';
import { useTheme } from '../app/themeHooks';
import { Badge, Button } from './UI';
import { stateToTone } from './uiTone';

export const SwipeableJobRow: React.FC<{
  job: JobSummary;
  selected: boolean;
  onSelect: () => void;
  onRequestCancel: (jobId: string) => void;
}> = ({ job, selected, onSelect, onRequestCancel }) => {
  const { reducedMotion } = useTheme();
  const isEligibleForCancel = job.state === 'pending' || job.state === 'running';
  const maxReveal = isEligibleForCancel ? 156 : 86;

  const [offsetX, setOffsetX] = useState(0);
  const [swiping, setSwiping] = useState(false);
  const justSwipedRef = useRef(false);
  const dragRef = useRef<{
    pointerId: number;
    startX: number;
    startY: number;
    startOffset: number;
    decided: 'none' | 'horizontal' | 'vertical';
  } | null>(null);

  const dismiss = () => setOffsetX(0);

  const cancelGesture = (el?: HTMLElement, pointerId?: number) => {
    const d = dragRef.current;
    if (el && pointerId !== undefined && el.hasPointerCapture?.(pointerId)) {
      el.releasePointerCapture(pointerId);
    }
    dragRef.current = null;
    setSwiping(false);
    if (d) {
      setOffsetX(d.startOffset);
    }
  };

  return (
    <div
      data-swipe-job-row={job.jobId}
      data-swipe-open={offsetX < -20 ? 'true' : 'false'}
      style={{
        position: 'relative',
        overflow: 'hidden',
        borderRadius: '4px',
        border: `1px solid ${selected ? 'var(--accent-primary)' : 'var(--border-primary)'}`,
        backgroundColor: 'var(--bg-elevated)',
      }}
    >
      {/* Revealed action tray behind the row */}
      <div
        aria-hidden={offsetX === 0}
        style={{
          position: 'absolute',
          top: 0,
          right: 0,
          bottom: 0,
          width: `${maxReveal}px`,
          display: 'flex',
          alignItems: 'stretch',
          backgroundColor: 'var(--bg-elevated)',
          borderLeft: '1px solid var(--border-subtle)',
        }}
      >
        <Link
          to={`/app/jobs/${encodeURIComponent(job.jobId)}`}
          tabIndex={offsetX === 0 ? -1 : 0}
          style={{
            flex: 1,
            display: 'flex',
            flexDirection: 'column',
            alignItems: 'center',
            justifyContent: 'center',
            gap: '4px',
            fontSize: '11px',
            color: 'var(--accent-primary)',
            backgroundColor: 'var(--accent-primary-container)',
          }}
          className="font-mono"
        >
          <ExternalLink size={14} />
          <span>Inspect</span>
        </Link>
        {isEligibleForCancel && (
          <button
            type="button"
            tabIndex={offsetX === 0 ? -1 : 0}
            onClick={() => {
              onRequestCancel(job.jobId);
              dismiss();
            }}
            style={{
              flex: 1,
              display: 'flex',
              flexDirection: 'column',
              alignItems: 'center',
              justifyContent: 'center',
              gap: '4px',
              fontSize: '11px',
              border: 'none',
              cursor: 'pointer',
              color: 'var(--badge-error-fg)',
              backgroundColor: 'rgba(239, 68, 68, 0.16)',
            }}
            className="font-mono"
          >
            <XCircle size={14} />
            <span>Cancel</span>
          </button>
        )}
      </div>

      {/* Foreground swipeable row */}
      <div
        onDragStart={(e) => e.preventDefault()}
        onPointerDown={(e) => {
          if (e.pointerType === 'mouse' && e.button !== 0) return;
          if ((e.target as HTMLElement).closest('a, button, input, select, textarea')) return;
          dragRef.current = {
            pointerId: e.pointerId,
            startX: e.clientX,
            startY: e.clientY,
            startOffset: offsetX,
            decided: 'none',
          };
          setSwiping(true);
        }}
        onPointerMove={(e) => {
          const d = dragRef.current;
          if (!d || d.pointerId !== e.pointerId) return;
          const dx = e.clientX - d.startX;
          const dy = e.clientY - d.startY;
          if (d.decided === 'none') {
            if (Math.hypot(dx, dy) < 8) return;
            if (Math.abs(dx) > Math.abs(dy) * 1.15) {
              d.decided = 'horizontal';
              window.getSelection()?.removeAllRanges();
              e.currentTarget.setPointerCapture?.(e.pointerId);
            } else {
              d.decided = 'vertical';
              dragRef.current = null;
              setSwiping(false);
              return;
            }
          }
          if (d.decided === 'horizontal') {
            window.getSelection()?.removeAllRanges();
            const next = Math.max(-maxReveal, Math.min(0, d.startOffset + dx));
            setOffsetX(next);
          }
        }}
        onPointerUp={(e) => {
          const d = dragRef.current;
          if (!d || d.pointerId !== e.pointerId) return;
          if (e.currentTarget.hasPointerCapture?.(e.pointerId)) {
            e.currentTarget.releasePointerCapture(e.pointerId);
          }
          dragRef.current = null;
          setSwiping(false);
          if (d.decided !== 'horizontal') return;
          justSwipedRef.current = true;
          setOffsetX((curr) => (curr <= -40 ? -maxReveal : 0));
        }}
        onPointerCancel={(e) => {
          if (dragRef.current?.pointerId === e.pointerId) {
            cancelGesture(e.currentTarget, e.pointerId);
          }
        }}
        onLostPointerCapture={(e) => {
          if (dragRef.current?.pointerId === e.pointerId) {
            cancelGesture(e.currentTarget, e.pointerId);
          }
        }}
        onClick={() => {
          if (justSwipedRef.current) {
            justSwipedRef.current = false;
            return;
          }
          if (offsetX < 0) {
            dismiss();
            return;
          }
          onSelect();
        }}
        style={{
          position: 'relative',
          zIndex: 1,
          padding: '12px',
          backgroundColor: selected ? 'var(--bg-elevated)' : 'var(--bg-surface)',
          transform: `translateX(${offsetX}px)`,
          transition: swiping || reducedMotion ? 'none' : 'transform 180ms var(--ease-out)',
          touchAction: 'pan-y',
          userSelect: swiping ? 'none' : 'text',
          WebkitUserSelect: swiping ? 'none' : 'text',
          cursor: swiping ? 'grabbing' : 'pointer',
          display: 'flex',
          flexDirection: 'column',
          gap: '8px',
        }}
      >
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '8px' }}>
          <span className="font-mono" style={{ fontSize: '13px', fontWeight: 600, color: 'var(--accent-primary)' }}>
            {job.jobId}
          </span>
          <Badge tone={stateToTone(job.state)}>{job.state}</Badge>
        </div>

        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '8px', flexWrap: 'wrap' }}>
          <span className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)' }}>
            {job.progress.completedTasks}/{job.progress.totalTasks} tasks · {job.progress.totalAttempts} attempts
          </span>

          {/* Accessible non-swipe button alternatives */}
          <div style={{ display: 'flex', alignItems: 'center', gap: '6px' }}>
            <Link to={`/app/jobs/${encodeURIComponent(job.jobId)}`} onClick={(e) => e.stopPropagation()}>
              <Button size="sm" variant="secondary">
                Inspect
              </Button>
            </Link>
            {isEligibleForCancel && (
              <Button
                size="sm"
                variant="danger"
                onClick={(e) => {
                  e.stopPropagation();
                  onRequestCancel(job.jobId);
                }}
              >
                Cancel
              </Button>
            )}
            {offsetX < 0 && (
              <Button
                size="sm"
                variant="ghost"
                onClick={(e) => {
                  e.stopPropagation();
                  dismiss();
                }}
                aria-label={`Dismiss actions for ${job.jobId}`}
              >
                <RotateCcw size={12} /> Dismiss
              </Button>
            )}
          </div>
        </div>
      </div>
    </div>
  );
};
