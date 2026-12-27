import React, { useId, useState } from 'react';
import { AnimatePresence, motion } from 'motion/react';
import { HelpCircle } from 'lucide-react';
import { useTheme } from '../app/themeHooks';

const TECHNICAL_GLOSSARY: Record<string, string> = {
  mTLS: 'Mutual TLS: both client and controller present verified X.509 certificates before any RPC is accepted.',
  'URI SAN': 'Uniform Resource Identifier Subject Alternative Name embedded in an X.509 certificate to bind principal identity (e.g. nexusgrid://client/alice).',
  'Idempotency key': 'Client-supplied request_id ensuring retried job submissions return the existing job instead of creating duplicate work.',
  'Task lease': 'Time-bounded execution grant issued to a worker slot, renewed via heartbeats and fenced by a hard deadline.',
  'Worker session': 'Active authenticated registration between a worker node and the controller tracking slot capacity and heartbeats.',
  Attempt: 'A single leased execution try for a task on a specific worker slot. Failed or expired attempts may be retried.',
  Retry: 'Automatic re-queuing of a task after a retryable failure or expired lease, incrementing the attempt count.',
  'Accepted aggregate': 'Final deterministic result computed strictly from completed, controller-accepted task outputs.',
  'Authoritative data': 'State persisted in PostgreSQL and returned directly by the controller API without client-side estimation.',
  'Derived data': 'Client-side summary or visualization computed exclusively from authoritative API snapshots.',
  'Observer scope': 'Read-only cluster visibility (workers, topology, and cluster-wide activity) without mutation privileges.',
  'Slot capacity': 'Maximum concurrent task leases a worker node advertises and can execute simultaneously.',
  'Lease recovery': 'Reclamation of expired task leases after a worker disconnect or controller restart so tasks can be re-dispatched.',
};

interface TechnicalTooltipProps {
  term: keyof typeof TECHNICAL_GLOSSARY | string;
  explanation?: string;
  children?: React.ReactNode;
}

export const TechnicalTooltip: React.FC<TechnicalTooltipProps> = ({
  term,
  explanation,
  children,
}) => {
  const { reducedMotion } = useTheme();
  const [open, setOpen] = useState(false);
  const tooltipId = useId();
  const text = explanation ?? TECHNICAL_GLOSSARY[term] ?? '';

  if (!text) {
    return <>{children ?? term}</>;
  }

  return (
    <span
      className="nx-tooltip-wrap"
      style={{ position: 'relative', display: 'inline-flex', alignItems: 'center', gap: '4px' }}
      onMouseEnter={() => setOpen(true)}
      onMouseLeave={() => setOpen(false)}
    >
      <button
        type="button"
        aria-describedby={open ? tooltipId : undefined}
        aria-expanded={open}
        onClick={(e) => {
          e.stopPropagation();
          setOpen((v) => !v);
        }}
        onFocus={() => setOpen(true)}
        onBlur={() => setOpen(false)}
        onKeyDown={(e) => {
          if (e.key === 'Escape') setOpen(false);
        }}
        style={{
          display: 'inline-flex',
          alignItems: 'center',
          gap: '4px',
          background: 'none',
          border: 'none',
          padding: '0 2px',
          margin: 0,
          color: 'inherit',
          font: 'inherit',
          cursor: 'help',
          borderBottom: '1px dotted var(--border-strong)',
          borderRadius: '2px',
        }}
      >
        <span>{children ?? term}</span>
        <HelpCircle size={12} style={{ color: 'var(--text-subtle)', flexShrink: 0 }} aria-hidden="true" />
      </button>

      <AnimatePresence>
        {open && (
          <motion.span
            id={tooltipId}
            role="tooltip"
            initial={reducedMotion ? false : { opacity: 0, y: 4, scale: 0.97 }}
            animate={{ opacity: 1, y: 0, scale: 1 }}
            exit={reducedMotion ? undefined : { opacity: 0, y: 3, scale: 0.97 }}
            transition={{ duration: reducedMotion ? 0 : 0.14 }}
            style={{
              position: 'absolute',
              bottom: 'calc(100% + 8px)',
              left: '50%',
              transform: 'translateX(-50%)',
              width: 'min(260px, 72vw)',
              padding: '9px 11px',
              borderRadius: 'var(--radius-md)',
              backgroundColor: 'var(--bg-elevated)',
              border: '1px solid var(--border-primary)',
              boxShadow: 'var(--shadow-md)',
              color: 'var(--text-primary)',
              fontSize: '11.5px',
              lineHeight: '16px',
              fontFamily: 'var(--font-sans)',
              fontWeight: 400,
              textAlign: 'left',
              zIndex: 1400,
              pointerEvents: 'none',
            }}
          >
            <span
              className="font-mono"
              style={{
                display: 'block',
                fontSize: '10px',
                fontWeight: 600,
                color: 'var(--accent-primary)',
                marginBottom: '3px',
                letterSpacing: '0.04em',
              }}
            >
              {term}
            </span>
            <span style={{ color: 'var(--text-muted)' }}>{text}</span>
          </motion.span>
        )}
      </AnimatePresence>
    </span>
  );
};
