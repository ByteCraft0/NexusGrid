import React, { useCallback, useContext, useEffect, useRef, useState } from 'react';
import { Copy, AlertCircle } from 'lucide-react';
import { AnimatedCheckmark } from './UI';
import { ToastContext } from './toastHooks';

interface CopyButtonProps {
  value: string;
  label?: string;
  ariaLabel?: string;
  size?: 'sm' | 'md';
  compact?: boolean;
}

export const CopyButton: React.FC<CopyButtonProps> = ({
  value,
  label = 'Copy',
  ariaLabel,
  size = 'sm',
  compact = false,
}) => {
  const toast = useContext(ToastContext);
  const [status, setStatus] = useState<'idle' | 'copied' | 'failed'>('idle');
  const timerRef = useRef<number | null>(null);

  useEffect(() => {
    return () => {
      if (timerRef.current !== null) window.clearTimeout(timerRef.current);
    };
  }, []);

  const handleCopy = useCallback(async () => {
    if (timerRef.current !== null) window.clearTimeout(timerRef.current);
    try {
      if (!navigator.clipboard || typeof navigator.clipboard.writeText !== 'function') {
        throw new Error('Clipboard API unavailable');
      }
      await navigator.clipboard.writeText(value);
      setStatus('copied');
      timerRef.current = window.setTimeout(() => setStatus('idle'), 1800);
    } catch {
      setStatus('failed');
      toast?.pushToast({
        tone: 'error',
        title: 'Clipboard write failed',
        detail: 'Browser denied clipboard access.',
      });
      timerRef.current = window.setTimeout(() => setStatus('idle'), 2200);
    }
  }, [value, toast]);

  const iconSize = size === 'sm' ? 12 : 14;

  return (
    <button
      type="button"
      onClick={() => void handleCopy()}
      aria-label={ariaLabel ?? `${label} to clipboard`}
      className="nx-copy-btn"
      data-copy-state={status}
      style={{
        display: 'inline-flex',
        alignItems: 'center',
        gap: '5px',
        padding: compact ? '3px 7px' : '4px 10px',
        borderRadius: 'var(--radius-full)',
        border: `1px solid ${
          status === 'copied'
            ? 'var(--status-success)'
            : status === 'failed'
              ? 'var(--status-error)'
              : 'var(--border-primary)'
        }`,
        backgroundColor:
          status === 'copied'
            ? 'var(--badge-success-bg)'
            : status === 'failed'
              ? 'var(--badge-error-bg)'
              : 'var(--bg-elevated)',
        color:
          status === 'copied'
            ? 'var(--badge-success-fg)'
            : status === 'failed'
              ? 'var(--badge-error-fg)'
              : 'var(--text-muted)',
        fontSize: '11.5px',
        fontFamily: 'var(--font-mono)',
        cursor: 'pointer',
        transition: 'border-color 150ms ease, background-color 150ms ease, color 150ms ease',
      }}
    >
      {status === 'copied' ? (
        <AnimatedCheckmark size={iconSize} />
      ) : status === 'failed' ? (
        <AlertCircle size={iconSize} aria-hidden="true" />
      ) : (
        <Copy size={iconSize} aria-hidden="true" />
      )}
      {!compact && (
        <span>
          {status === 'copied' ? 'Copied' : status === 'failed' ? 'Failed' : label}
        </span>
      )}
    </button>
  );
};
