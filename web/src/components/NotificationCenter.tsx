import React, { useEffect, useRef, useState } from 'react';
import { Link } from 'react-router-dom';
import { AnimatePresence, motion } from 'motion/react';
import { Bell, Trash2, ArrowUpRight, AlertTriangle, ShieldAlert, Info } from 'lucide-react';
import { useTheme } from '../app/themeHooks';
import { useToast } from './toastHooks';
import { AnimatedCheckmark } from './UI';

export const NotificationCenter: React.FC = () => {
  const { reducedMotion } = useTheme();
  const { history, unreadCount, markAllRead, clearHistory } = useToast();
  const [open, setOpen] = useState(false);
  const containerRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    if (!open) return;
    markAllRead();
    const onDown = (e: MouseEvent) => {
      if (containerRef.current && !containerRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false);
    };
    window.addEventListener('mousedown', onDown);
    window.addEventListener('keydown', onKey);
    return () => {
      window.removeEventListener('mousedown', onDown);
      window.removeEventListener('keydown', onKey);
    };
  }, [open, markAllRead]);

  return (
    <div ref={containerRef} style={{ position: 'relative' }}>
      <button
        type="button"
        onClick={() => setOpen((v) => !v)}
        aria-expanded={open}
        aria-label={`Notifications${unreadCount > 0 ? ` (${unreadCount} unread)` : ''}`}
        data-testid="notification-center-trigger"
        style={{
          position: 'relative',
          width: '32px',
          height: '32px',
          borderRadius: '9999px',
          border: '1px solid var(--border-primary)',
          backgroundColor: 'var(--bg-surface)',
          color: 'var(--text-primary)',
          display: 'inline-flex',
          alignItems: 'center',
          justifyContent: 'center',
          cursor: 'pointer',
        }}
      >
        <Bell size={14} />
      </button>
      {unreadCount > 0 && (
        <span
          aria-hidden="true"
          data-testid="notification-unread-badge"
          className="font-mono"
          style={{
            position: 'absolute',
            top: '-4px',
            right: '-4px',
            minWidth: '16px',
            height: '16px',
            padding: '0 4px',
            borderRadius: '9999px',
            backgroundColor: 'var(--accent-primary)',
            color: 'var(--accent-on-primary)',
            fontSize: '10px',
            fontWeight: 700,
            display: 'inline-flex',
            alignItems: 'center',
            justifyContent: 'center',
            pointerEvents: 'none',
          }}
        >
          {unreadCount}
        </span>
      )}

      <AnimatePresence>
        {open && (
          <motion.div
            role="region"
            aria-label="Recent workflow notifications"
            data-testid="notification-center-panel"
            initial={reducedMotion ? false : { opacity: 0, y: 6, scale: 0.97 }}
            animate={{ opacity: 1, y: 0, scale: 1 }}
            exit={reducedMotion ? undefined : { opacity: 0, y: 4, scale: 0.97 }}
            transition={{ duration: reducedMotion ? 0 : 0.16, ease: [0.22, 1, 0.36, 1] }}
            style={{
              position: 'absolute',
              top: 'calc(100% + 8px)',
              right: 0,
              width: 'min(340px, 86vw)',
              borderRadius: '16px',
              border: '1px solid var(--border-primary)',
              backgroundColor: 'var(--bg-surface)',
              boxShadow: 'var(--shadow-lg)',
              zIndex: 1250,
              overflow: 'hidden',
            }}
          >
            <div
              style={{
                padding: '11px 14px',
                borderBottom: '1px solid var(--border-subtle)',
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
              }}
            >
              <span style={{ fontSize: '12.5px', fontWeight: 600 }}>
                Workflow Notifications
              </span>
              {history.length > 0 && (
                <button
                  type="button"
                  onClick={clearHistory}
                  aria-label="Clear notification history"
                  style={{
                    background: 'none',
                    border: 'none',
                    color: 'var(--text-muted)',
                    fontSize: '11px',
                    display: 'inline-flex',
                    alignItems: 'center',
                    gap: '4px',
                    cursor: 'pointer',
                  }}
                >
                  <Trash2 size={12} /> Clear
                </button>
              )}
            </div>

            <div style={{ maxHeight: '300px', overflowY: 'auto', padding: '8px' }}>
              {history.length === 0 ? (
                <div style={{ padding: '20px 12px', textAlign: 'center', fontSize: '12px', color: 'var(--text-muted)' }}>
                  No recent workflow events in this session.
                </div>
              ) : (
                <div style={{ display: 'flex', flexDirection: 'column', gap: '6px' }}>
                  {history.map((item) => (
                    <div
                      key={item.id}
                      style={{
                        padding: '9px 10px',
                        borderRadius: '10px',
                        border: '1px solid var(--border-subtle)',
                        backgroundColor: 'var(--bg-elevated)',
                        display: 'flex',
                        alignItems: 'flex-start',
                        gap: '8px',
                      }}
                    >
                      <span style={{ marginTop: '2px', flexShrink: 0 }}>
                        {item.tone === 'success' ? (
                          <AnimatedCheckmark size={13} />
                        ) : item.tone === 'error' ? (
                          <ShieldAlert size={13} color="var(--status-error)" />
                        ) : item.tone === 'warning' ? (
                          <AlertTriangle size={13} color="var(--status-warning)" />
                        ) : (
                          <Info size={13} color="var(--accent-primary)" />
                        )}
                      </span>
                      <div style={{ minWidth: 0, flex: 1 }}>
                        <div style={{ fontSize: '12.5px', fontWeight: 500 }}>{item.title}</div>
                        {item.detail && (
                          <div style={{ fontSize: '11.5px', color: 'var(--text-muted)', wordBreak: 'break-word' }}>
                            {item.detail}
                          </div>
                        )}
                        {item.linkTo && (
                          <Link
                            to={item.linkTo}
                            onClick={() => setOpen(false)}
                            style={{
                              display: 'inline-flex',
                              alignItems: 'center',
                              gap: '3px',
                              fontSize: '11px',
                              color: 'var(--accent-primary)',
                              marginTop: '4px',
                            }}
                          >
                            View details <ArrowUpRight size={11} />
                          </Link>
                        )}
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </div>
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  );
};
