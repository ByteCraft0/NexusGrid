import React, { useState } from 'react';
import { AnimatePresence, motion } from 'motion/react';
import { ChevronUp, ChevronDown, ShieldCheck, WifiOff, LogOut } from 'lucide-react';
import type { ControllerInfo } from '../types/api';
import { useTheme } from '../app/themeHooks';
import { Button } from './UI';
import { TechnicalTooltip } from './TechnicalTooltip';

interface SessionIndicatorProps {
  info?: ControllerInfo;
  connected: boolean;
  collapsed: boolean;
  onLogout: () => void;
}

export const SessionIndicator: React.FC<SessionIndicatorProps> = ({
  info,
  connected,
  collapsed,
  onLogout,
}) => {
  const { reducedMotion } = useTheme();
  const [expanded, setExpanded] = useState(false);

  if (collapsed) {
    return (
      <div
        data-testid="session-indicator-collapsed"
        style={{
          padding: '10px 8px 12px',
          borderTop: '1px solid var(--border-subtle)',
          display: 'flex',
          flexDirection: 'column',
          alignItems: 'center',
          gap: '8px',
        }}
      >
        <div
          title={
            connected
              ? `Connected · ${info?.callerPrincipal ?? 'authenticated'} (${info?.securityMode ?? 'mTLS'})`
              : 'Controller disconnected'
          }
          aria-label={connected ? 'Session connected' : 'Session disconnected'}
          style={{
            width: '34px',
            height: '34px',
            borderRadius: '9999px',
            border: '1px solid var(--border-primary)',
            backgroundColor: 'var(--bg-elevated)',
            display: 'grid',
            placeItems: 'center',
            position: 'relative',
          }}
        >
          {connected ? (
            <ShieldCheck size={15} color="var(--accent-primary)" />
          ) : (
            <WifiOff size={15} color="var(--status-error)" />
          )}
          <span
            aria-hidden="true"
            style={{
              position: 'absolute',
              bottom: '1px',
              right: '1px',
              width: '8px',
              height: '8px',
              borderRadius: '9999px',
              backgroundColor: connected ? 'var(--status-success)' : 'var(--status-error)',
              border: '1.5px solid var(--bg-surface)',
            }}
          />
        </div>

        <Button size="sm" variant="ghost" onClick={onLogout} aria-label="Sign out">
          <LogOut size={15} />
        </Button>
      </div>
    );
  }

  return (
    <div
      data-testid="session-indicator"
      style={{
        padding: '10px 12px 12px',
        borderTop: '1px solid var(--border-subtle)',
        display: 'flex',
        flexDirection: 'column',
        gap: '6px',
      }}
    >
      <button
        type="button"
        onClick={() => setExpanded((v) => !v)}
        aria-expanded={expanded}
        style={{
          width: '100%',
          textAlign: 'left',
          padding: '8px 10px',
          borderRadius: '14px',
          border: '1px solid var(--border-subtle)',
          backgroundColor: expanded
            ? 'color-mix(in srgb, var(--bg-elevated) 85%, transparent)'
            : 'color-mix(in srgb, var(--bg-sunken) 65%, transparent)',
          cursor: 'pointer',
          display: 'flex',
          flexDirection: 'column',
          gap: '4px',
          transition: 'border-color 150ms ease, background-color 150ms ease',
        }}
      >
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: '6px' }}>
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: '6px', fontSize: '11px', fontWeight: 500, color: 'var(--text-subtle)' }}>
            <span
              aria-hidden="true"
              style={{
                width: '7px',
                height: '7px',
                borderRadius: '9999px',
                backgroundColor: connected ? 'var(--status-success)' : 'var(--status-error)',
                boxShadow: connected ? '0 0 6px var(--status-success)' : 'none',
              }}
            />
            {connected ? 'Connected' : 'Disconnected'}
          </span>
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: '4px' }}>
            <span
              className="font-mono"
              style={{
                fontSize: '10px',
                color: 'var(--accent-primary)',
                textTransform: 'uppercase',
              }}
            >
              {info?.securityMode ?? '—'}
            </span>
            {expanded ? (
              <ChevronDown size={13} color="var(--text-muted)" />
            ) : (
              <ChevronUp size={13} color="var(--text-muted)" />
            )}
          </span>
        </div>

        <div
          className="font-mono"
          style={{
            fontSize: '12px',
            fontWeight: 500,
            color: 'var(--text-primary)',
            overflow: 'hidden',
            textOverflow: 'ellipsis',
            whiteSpace: 'nowrap',
          }}
        >
          {info?.callerPrincipal ?? 'unverified'}
        </div>
      </button>

      <AnimatePresence initial={false}>
        {expanded && (
          <motion.div
            data-testid="session-indicator-details"
            initial={reducedMotion ? false : { opacity: 0, height: 0 }}
            animate={{ opacity: 1, height: 'auto' }}
            exit={reducedMotion ? undefined : { opacity: 0, height: 0 }}
            transition={{ duration: reducedMotion ? 0 : 0.18, ease: [0.22, 1, 0.36, 1] }}
            style={{ overflow: 'hidden' }}
          >
            <div
              className="font-mono"
              style={{
                padding: '9px 10px',
                borderRadius: '12px',
                border: '1px solid var(--border-subtle)',
                backgroundColor: 'var(--bg-sunken)',
                fontSize: '10.5px',
                lineHeight: '16px',
                color: 'var(--text-muted)',
                display: 'flex',
                flexDirection: 'column',
                gap: '5px',
              }}
            >
              <div>
                <span style={{ color: 'var(--text-subtle)' }}>ENDPOINT: </span>
                <span style={{ color: 'var(--text-primary)', wordBreak: 'break-all' }}>
                  {info?.controllerEndpoint ?? 'Unavailable'}
                </span>
              </div>
              <div>
                <span style={{ color: 'var(--text-subtle)' }}>PRINCIPAL: </span>
                <span style={{ color: 'var(--text-primary)', wordBreak: 'break-all' }}>
                  {info?.callerUri || info?.callerPrincipal || 'Unavailable'}
                </span>
              </div>
              <div>
                <span style={{ color: 'var(--text-subtle)' }}>SCOPES: </span>
                <span style={{ color: 'var(--accent-primary)' }}>
                  {info?.authorizedScopes?.length ? info.authorizedScopes.join(', ') : 'None'}
                </span>
              </div>
              <div>
                <TechnicalTooltip term="Observer scope">
                  <span style={{ color: 'var(--text-subtle)' }}>OBSERVER: </span>
                </TechnicalTooltip>
                <span style={{ color: info?.hasObserverIdentity ? 'var(--accent-secondary)' : 'var(--text-muted)' }}>
                  {info?.hasObserverIdentity ? 'Read-Only Active' : 'Not Attached'}
                </span>
              </div>
              {info?.certNotAfter && (
                <div>
                  <span style={{ color: 'var(--text-subtle)' }}>CERT VALID UNTIL: </span>
                  <span style={{ color: 'var(--text-primary)' }}>{info.certNotAfter}</span>
                </div>
              )}
            </div>
          </motion.div>
        )}
      </AnimatePresence>

      <Button
        size="sm"
        variant="ghost"
        onClick={onLogout}
        style={{ justifyContent: 'flex-start', paddingLeft: '8px', marginTop: '2px' }}
      >
        <LogOut size={13} /> Sign out
      </Button>
    </div>
  );
};
