import React, { useCallback, useState } from 'react';
import { AnimatePresence, motion } from 'motion/react';
import { X, AlertTriangle, RefreshCw, ShieldAlert, WifiOff } from 'lucide-react';
import { useTheme } from '../app/themeHooks';
import { Button, Card } from './UI';
import { ToastContext, type ToastItem } from './toastHooks';

export const Drawer: React.FC<{
  open: boolean;
  onClose: () => void;
  title: string;
  subtitle?: string;
  children: React.ReactNode;
}> = ({ open, onClose, title, subtitle, children }) => {
  if (!open) return null;
  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label={title}
      style={{
        position: 'fixed',
        inset: 0,
        zIndex: 1000,
        display: 'flex',
        justifyContent: 'flex-end',
        backgroundColor: 'rgba(9, 13, 17, 0.65)',
      }}
      onClick={onClose}
    >
      <div
        onClick={(e) => e.stopPropagation()}
        style={{
          width: 'min(480px, 100vw)',
          height: '100%',
          backgroundColor: 'var(--bg-surface)',
          borderLeft: '1px solid var(--border-primary)',
          display: 'flex',
          flexDirection: 'column',
          overflow: 'hidden',
        }}
      >
        <div
          style={{
            padding: '16px 20px',
            borderBottom: '1px solid var(--border-primary)',
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            gap: '12px',
          }}
        >
          <div>
            <h3 className="font-display" style={{ fontSize: '16px', fontWeight: 600 }}>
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
        <div style={{ padding: '20px', overflowY: 'auto', flex: 1 }}>{children}</div>
      </div>
    </div>
  );
};

export const ToastProvider: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const [toasts, setToasts] = useState<ToastItem[]>([]);
  const { reducedMotion } = useTheme();

  const pushToast = useCallback((t: Omit<ToastItem, 'id'>) => {
    const id = Date.now() + Math.floor(Math.random() * 1000);
    setToasts((prev) => [...prev.slice(-3), { ...t, id }]);
    window.setTimeout(() => {
      setToasts((prev) => prev.filter((item) => item.id !== id));
    }, 4500);
  }, []);

  return (
    <ToastContext.Provider value={{ pushToast }}>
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
                borderColor:
                  t.tone === 'error'
                    ? 'var(--status-error)'
                    : t.tone === 'success'
                      ? 'var(--status-success)'
                      : 'var(--border-primary)',
                display: 'flex',
                alignItems: 'flex-start',
                justifyContent: 'space-between',
                gap: '10px',
              }}
            >
              <div>
                <div style={{ fontSize: '13px', fontWeight: 600 }}>{t.title}</div>
                {t.detail && (
                  <div style={{ fontSize: '12px', color: 'var(--text-muted)', marginTop: '2px' }}>
                    {t.detail}
                  </div>
                )}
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
                  borderColor:
                    t.tone === 'error'
                      ? 'var(--status-error)'
                      : t.tone === 'success'
                        ? 'var(--status-success)'
                        : 'var(--border-primary)',
                  display: 'flex',
                  alignItems: 'flex-start',
                  justifyContent: 'space-between',
                  gap: '10px',
                }}
              >
                <div>
                  <div style={{ fontSize: '13px', fontWeight: 600 }}>{t.title}</div>
                  {t.detail && (
                    <div style={{ fontSize: '12px', color: 'var(--text-muted)', marginTop: '2px' }}>
                      {t.detail}
                    </div>
                  )}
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
  <Card style={{ display: 'flex', flexDirection: 'column', gap: '10px' }}>
    {Array.from({ length: rows }).map((_, i) => (
      <div
        key={i}
        className="skeleton-line"
        style={{ height: '16px', width: `${88 - i * 9}%` }}
      />
    ))}
  </Card>
);

export const EmptyState: React.FC<{
  title: string;
  description: string;
  action?: React.ReactNode;
}> = ({ title, description, action }) => (
  <Card style={{ textAlign: 'center', padding: '36px 24px' }}>
    <h3 className="font-display" style={{ fontSize: '16px', fontWeight: 600 }}>
      {title}
    </h3>
    <p style={{ fontSize: '13px', color: 'var(--text-muted)', margin: '8px auto 16px', maxWidth: '440px' }}>
      {description}
    </p>
    {action}
  </Card>
);

export const ErrorState: React.FC<{
  title?: string;
  message: string;
  kind?: 'disconnected' | 'denied' | 'generic';
  onRetry?: () => void;
}> = ({ title = 'Unable to load data', message, kind = 'generic', onRetry }) => {
  const Icon =
    kind === 'disconnected' ? WifiOff : kind === 'denied' ? ShieldAlert : AlertTriangle;
  return (
    <Card
      style={{
        borderColor: kind === 'denied' ? 'var(--status-warning)' : 'var(--status-error)',
        display: 'flex',
        flexDirection: 'column',
        gap: '10px',
      }}
    >
      <div style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
        <Icon size={16} color={kind === 'denied' ? 'var(--status-warning)' : 'var(--status-error)'} />
        <span className="font-display" style={{ fontSize: '15px', fontWeight: 600 }}>
          {title}
        </span>
      </div>
      <div style={{ fontSize: '13px', color: 'var(--text-muted)' }}>{message}</div>
      {onRetry && (
        <div>
          <Button size="sm" variant="secondary" onClick={onRetry}>
            <RefreshCw size={13} />
            Retry
          </Button>
        </div>
      )}
    </Card>
  );
};
