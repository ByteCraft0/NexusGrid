import React, { useCallback, useContext, useEffect, useRef, useState } from 'react';
import { Link } from 'react-router-dom';
import { AnimatePresence, motion } from 'motion/react';
import { X, AlertTriangle, RefreshCw, ShieldAlert, WifiOff, Info, ArrowUpRight } from 'lucide-react';
import { useTheme } from '../app/themeHooks';
import { AuthContext } from '../app/authHooks';
import { AnimatedCheckmark, Button } from './UI';
import { ToastContext, type ToastItem } from './toastHooks';
import { playUiSound } from '../utils/soundEffects';

export const Drawer: React.FC<{
  open: boolean;
  onClose: () => void;
  title: string;
  subtitle?: string;
  children: React.ReactNode;
}> = ({ open, onClose, title, subtitle, children }) => {
  const { reducedMotion } = useTheme();

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [open, onClose]);

  return (
    <AnimatePresence>
      {open && (
        <motion.div
          role="dialog"
          aria-modal="true"
          aria-label={title}
          initial={reducedMotion ? false : { opacity: 0 }}
          animate={{ opacity: 1 }}
          exit={reducedMotion ? undefined : { opacity: 0 }}
          transition={{ duration: 0.2 }}
          style={{
            position: 'fixed',
            inset: 0,
            zIndex: 1000,
            display: 'flex',
            justifyContent: 'flex-end',
            backgroundColor: 'var(--backdrop-scrim)',
            backdropFilter: 'blur(3px)',
          }}
          onClick={onClose}
        >
          <motion.div
            onClick={(e) => e.stopPropagation()}
            initial={reducedMotion ? false : { x: 40, opacity: 0 }}
            animate={{ x: 0, opacity: 1 }}
            exit={reducedMotion ? undefined : { x: 40, opacity: 0 }}
            transition={{ duration: 0.26, ease: [0.22, 1, 0.36, 1] }}
            style={{
              width: 'min(480px, 100vw)',
              height: '100%',
              backgroundColor: 'var(--bg-surface)',
              borderLeft: '1px solid var(--border-primary)',
              boxShadow: 'var(--shadow-lg)',
              display: 'flex',
              flexDirection: 'column',
              overflow: 'hidden',
            }}
          >
            <div
              style={{
                padding: '18px 22px',
                borderBottom: '1px solid var(--border-subtle)',
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
                gap: '12px',
              }}
            >
              <div>
                <h3 className="font-display" style={{ fontSize: '17px', fontWeight: 600 }}>
                  {title}
                </h3>
                {subtitle && (
                  <div className="font-mono" style={{ fontSize: '12px', color: 'var(--text-muted)' }}>
                    {subtitle}
                  </div>
                )}
              </div>
              <Button variant="ghost" size="sm" onClick={onClose} aria-label="Close drawer">
                <X size={16} />
              </Button>
            </div>
            <div style={{ padding: '22px', overflowY: 'auto', flex: 1 }}>{children}</div>
          </motion.div>
        </motion.div>
      )}
    </AnimatePresence>
  );
};

const MAX_HISTORY = 25;
const MAX_SEEN_KEYS = 120;

export const ToastProvider: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const [toasts, setToasts] = useState<ToastItem[]>([]);
  const [history, setHistory] = useState<ToastItem[]>([]);
  const [unreadCount, setUnreadCount] = useState(0);
  const seenKeysRef = useRef<Set<string>>(new Set());
  const { reducedMotion, soundEnabled } = useTheme();
  const auth = useContext(AuthContext);
  const authenticated = auth ? auth.authenticated : true;

  const clearHistory = useCallback(() => {
    setToasts([]);
    setHistory([]);
    setUnreadCount(0);
    seenKeysRef.current.clear();
  }, []);

  // Principal isolation: clear all notification state on logout or auth expiry.
  useEffect(() => {
    if (!authenticated) {
      clearHistory();
    }
  }, [authenticated, clearHistory]);

  const markAllRead = useCallback(() => {
    setUnreadCount(0);
  }, []);

  const pushToast = useCallback(
    (t: Omit<ToastItem, 'id' | 'timestamp'>) => {
      if (t.eventKey) {
        if (seenKeysRef.current.has(t.eventKey)) return;
        seenKeysRef.current.add(t.eventKey);
        if (seenKeysRef.current.size > MAX_SEEN_KEYS) {
          const oldest = seenKeysRef.current.values().next().value;
          if (oldest) seenKeysRef.current.delete(oldest);
        }
      }

      const id = Date.now() + Math.floor(Math.random() * 1000);
      const entry: ToastItem = { ...t, id, timestamp: Date.now() };
      setToasts((prev) => [...prev.slice(-2), entry]);
      setHistory((prev) => [entry, ...prev].slice(0, MAX_HISTORY));
      setUnreadCount((c) => Math.min(MAX_HISTORY, c + 1));

      if (soundEnabled) {
        if (t.tone === 'error') playUiSound('error', true);
        else if (t.tone === 'success') playUiSound('complete', true);
        else playUiSound('notify', true);
      }

      window.setTimeout(() => {
        setToasts((prev) => prev.filter((item) => item.id !== id));
      }, 4800);
    },
    [soundEnabled],
  );

  const renderToneIcon = (tone?: ToastItem['tone']) => {
    if (tone === 'success') return <AnimatedCheckmark size={14} />;
    if (tone === 'error') return <ShieldAlert size={14} color="var(--status-error)" />;
    if (tone === 'warning') return <AlertTriangle size={14} color="var(--status-warning)" />;
    return <Info size={14} color="var(--accent-primary)" />;
  };

  return (
    <ToastContext.Provider value={{ pushToast, history, unreadCount, markAllRead, clearHistory }}>
      {children}
      <div
        aria-live="polite"
        style={{
          position: 'fixed',
          bottom: '20px',
          right: '20px',
          zIndex: 1200,
          display: 'flex',
          flexDirection: 'column',
          gap: '8px',
          maxWidth: '360px',
        }}
      >
        {reducedMotion ? (
          toasts.map((t) => (
            <div
              key={t.id}
              className="tech-frame"
              style={{
                padding: '12px 14px',
                backgroundColor: 'var(--bg-elevated)',
                borderRadius: '14px',
                borderColor:
                  t.tone === 'error'
                    ? 'var(--status-error)'
                    : t.tone === 'success'
                      ? 'var(--status-success)'
                      : t.tone === 'warning'
                        ? 'var(--status-warning)'
                        : 'var(--border-primary)',
                display: 'flex',
                alignItems: 'flex-start',
                justifyContent: 'space-between',
                gap: '10px',
              }}
            >
              <div style={{ display: 'flex', alignItems: 'flex-start', gap: '8px', minWidth: 0 }}>
                <span style={{ marginTop: '2px', flexShrink: 0 }}>{renderToneIcon(t.tone)}</span>
                <div style={{ minWidth: 0 }}>
                  <div style={{ fontSize: '13px', fontWeight: 600 }}>{t.title}</div>
                  {t.detail && (
                    <div style={{ fontSize: '12px', color: 'var(--text-muted)', marginTop: '2px', wordBreak: 'break-word' }}>
                      {t.detail}
                    </div>
                  )}
                  {t.linkTo && (
                    <Link
                      to={t.linkTo}
                      style={{
                        display: 'inline-flex',
                        alignItems: 'center',
                        gap: '3px',
                        fontSize: '11.5px',
                        color: 'var(--accent-primary)',
                        marginTop: '4px',
                      }}
                    >
                      Inspect <ArrowUpRight size={11} />
                    </Link>
                  )}
                </div>
              </div>
              <button
                onClick={() => setToasts((prev) => prev.filter((x) => x.id !== t.id))}
                aria-label="Dismiss notification"
                style={{
                  background: 'none',
                  border: 'none',
                  color: 'var(--text-muted)',
                  cursor: 'pointer',
                  padding: '2px',
                }}
              >
                <X size={14} />
              </button>
            </div>
          ))
        ) : (
          <AnimatePresence initial={false}>
            {toasts.map((t) => (
              <motion.div
                key={t.id}
                layout
                initial={{ opacity: 0, y: 12, scale: 0.96 }}
                animate={{ opacity: 1, y: 0, scale: 1 }}
                exit={{ opacity: 0, height: 0, marginTop: 0, marginBottom: 0, paddingTop: 0, paddingBottom: 0, overflow: 'hidden' }}
                transition={{ duration: 0.2 }}
                className="tech-frame"
                style={{
                  padding: '12px 14px',
                  backgroundColor: 'var(--bg-elevated)',
                  borderRadius: '14px',
                  borderColor:
                    t.tone === 'error'
                      ? 'var(--status-error)'
                      : t.tone === 'success'
                        ? 'var(--status-success)'
                        : t.tone === 'warning'
                          ? 'var(--status-warning)'
                          : 'var(--border-primary)',
                  display: 'flex',
                  alignItems: 'flex-start',
                  justifyContent: 'space-between',
                  gap: '10px',
                }}
              >
                <div style={{ display: 'flex', alignItems: 'flex-start', gap: '8px', minWidth: 0 }}>
                  <span style={{ marginTop: '2px', flexShrink: 0 }}>{renderToneIcon(t.tone)}</span>
                  <div style={{ minWidth: 0 }}>
                    <div style={{ fontSize: '13px', fontWeight: 600 }}>{t.title}</div>
                    {t.detail && (
                      <div style={{ fontSize: '12px', color: 'var(--text-muted)', marginTop: '2px', wordBreak: 'break-word' }}>
                        {t.detail}
                      </div>
                    )}
                    {t.linkTo && (
                      <Link
                        to={t.linkTo}
                        style={{
                          display: 'inline-flex',
                          alignItems: 'center',
                          gap: '3px',
                          fontSize: '11.5px',
                          color: 'var(--accent-primary)',
                          marginTop: '4px',
                        }}
                      >
                        Inspect <ArrowUpRight size={11} />
                      </Link>
                    )}
                  </div>
                </div>
                <button
                  onClick={() => setToasts((prev) => prev.filter((x) => x.id !== t.id))}
                  aria-label="Dismiss notification"
                  style={{
                    background: 'none',
                    border: 'none',
                    color: 'var(--text-muted)',
                    cursor: 'pointer',
                    padding: '2px',
                  }}
                >
                  <X size={14} />
                </button>
              </motion.div>
            ))}
          </AnimatePresence>
        )}
      </div>
    </ToastContext.Provider>
  );
};

export const LoadingSkeleton: React.FC<{ rows?: number }> = ({ rows = 4 }) => (
  <div style={{ display: 'flex', flexDirection: 'column', gap: '12px', padding: '12px 0' }}>
    {Array.from({ length: rows }).map((_, i) => (
      <div
        key={i}
        className="skeleton-line"
        style={{ height: '16px', width: `${88 - i * 9}%` }}
      />
    ))}
  </div>
);

export const EmptyState: React.FC<{
  title: string;
  description: string;
  action?: React.ReactNode;
}> = ({ title, description, action }) => (
  <div
    style={{
      textAlign: 'center',
      padding: '52px 24px',
      borderTop: '1px solid var(--border-subtle)',
      borderBottom: '1px solid var(--border-subtle)',
    }}
  >
    <h3 className="font-display" style={{ fontSize: '18px', fontWeight: 600 }}>
      {title}
    </h3>
    <p style={{ fontSize: '13.5px', color: 'var(--text-muted)', margin: '8px auto 18px', maxWidth: '460px' }}>
      {description}
    </p>
    {action}
  </div>
);

export const ErrorState: React.FC<{
  title?: string;
  message: string;
  kind?: 'disconnected' | 'denied' | 'generic';
  onRetry?: () => void;
}> = ({ title = 'Unable to load data', message, kind = 'generic', onRetry }) => {
  const Icon =
    kind === 'disconnected' ? WifiOff : kind === 'denied' ? ShieldAlert : AlertTriangle;
  const accent = kind === 'denied' ? 'var(--status-warning)' : 'var(--status-error)';
  return (
    <div
      style={{
        padding: '18px 20px',
        borderLeft: `3px solid ${accent}`,
        borderTop: '1px solid var(--border-subtle)',
        borderBottom: '1px solid var(--border-subtle)',
        backgroundColor: 'color-mix(in srgb, var(--bg-surface) 55%, transparent)',
        display: 'flex',
        flexDirection: 'column',
        gap: '10px',
      }}
    >
      <div style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
        <Icon size={16} color={accent} />
        <span className="font-display" style={{ fontSize: '16px', fontWeight: 600 }}>
          {title}
        </span>
      </div>
      <div style={{ fontSize: '13.5px', color: 'var(--text-muted)', maxWidth: '64ch' }}>{message}</div>
      {onRetry && (
        <div>
          <Button size="sm" variant="secondary" onClick={onRetry}>
            <RefreshCw size={13} />
            Retry
          </Button>
        </div>
      )}
    </div>
  );
};
