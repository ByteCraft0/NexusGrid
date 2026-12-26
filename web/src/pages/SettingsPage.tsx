import React from 'react';
import { useOutletContext } from 'react-router-dom';
import type { ControllerInfo } from '../types/api';
import { useTheme } from '../app/themeHooks';
import { Badge, Button, Card, Select } from '../components/UI';

interface OutletCtx {
  controllerInfo?: ControllerInfo;
  controllerConnected: boolean;
}

export const SettingsPage: React.FC = () => {
  const { controllerInfo, controllerConnected } = useOutletContext<OutletCtx>();
  const { theme, toggleTheme, reducedMotion, setReducedMotion, refreshIntervalMs, setRefreshIntervalMs } = useTheme();

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: '20px' }}>
      <Card>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '14px' }}>
          <div>
            <h1 className="font-display" style={{ fontSize: '18px', fontWeight: 600 }}>
              Controller & Identity
            </h1>
            <div style={{ fontSize: '12px', color: 'var(--text-muted)' }}>
              Private keys, tokens, and database connection strings are never exposed in the UI.
            </div>
          </div>
          <Badge tone="neutral">READ-ONLY</Badge>
        </div>

        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(260px, 1fr))', gap: '12px' }}>
          <div style={{ padding: '12px', border: '1px solid var(--border-subtle)', borderRadius: '4px' }}>
            <div className="font-mono" style={{ fontSize: '10px', color: 'var(--text-muted)' }}>CONTROLLER ENDPOINT</div>
            <div className="font-mono" style={{ fontSize: '13px', marginTop: '4px' }}>
              {controllerInfo?.controllerEndpoint ?? '—'} ({controllerConnected ? 'Connected' : 'Disconnected'})
            </div>
          </div>
          <div style={{ padding: '12px', border: '1px solid var(--border-subtle)', borderRadius: '4px' }}>
            <div className="font-mono" style={{ fontSize: '10px', color: 'var(--text-muted)' }}>AUTHENTICATION MODE</div>
            <div className="font-mono" style={{ fontSize: '13px', marginTop: '4px', color: 'var(--accent-primary)' }}>
              {controllerInfo?.securityMode === 'mtls'
                ? `Mutual TLS (${controllerInfo.negotiatedTlsVersion || 'TLS 1.2+'})`
                : controllerInfo?.securityMode ?? '—'}
            </div>
          </div>
          <div style={{ padding: '12px', border: '1px solid var(--border-subtle)', borderRadius: '4px' }}>
            <div className="font-mono" style={{ fontSize: '10px', color: 'var(--text-muted)' }}>AUTHENTICATED PRINCIPAL</div>
            <div className="font-mono" style={{ fontSize: '13px', marginTop: '4px', wordBreak: 'break-all' }}>
              {controllerInfo?.callerUri || controllerInfo?.callerPrincipal || '—'}
            </div>
          </div>
          <div style={{ padding: '12px', border: '1px solid var(--border-subtle)', borderRadius: '4px' }}>
            <div className="font-mono" style={{ fontSize: '10px', color: 'var(--text-muted)' }}>CERTIFICATE VALIDITY</div>
            <div className="font-mono" style={{ fontSize: '13px', marginTop: '4px' }}>
              {controllerInfo?.certNotAfter ? `Valid until ${controllerInfo.certNotAfter}` : 'Unavailable (loopback mode)'}
            </div>
          </div>
          <div style={{ padding: '12px', border: '1px solid var(--border-subtle)', borderRadius: '4px' }}>
            <div className="font-mono" style={{ fontSize: '10px', color: 'var(--text-muted)' }}>APPLICATION VERSION</div>
            <div className="font-mono" style={{ fontSize: '13px', marginTop: '4px' }}>
              NexusGrid {controllerInfo?.buildVersion ?? '—'}
            </div>
          </div>
          <div style={{ padding: '12px', border: '1px solid var(--border-subtle)', borderRadius: '4px' }}>
            <div className="font-mono" style={{ fontSize: '10px', color: 'var(--text-muted)' }}>PROTOCOL & STORE</div>
            <div className="font-mono" style={{ fontSize: '13px', marginTop: '4px' }}>
              {controllerInfo?.protocolVersion ?? 'nexus.v1'} ({controllerInfo?.storeBackend ?? '—'} · schema v{controllerInfo?.schemaVersion ?? 0})
            </div>
          </div>
        </div>
      </Card>

      <Card>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '14px' }}>
          <div>
            <h2 className="font-display" style={{ fontSize: '16px', fontWeight: 600 }}>
              Authorization Scopes
            </h2>
            <div style={{ fontSize: '12px', color: 'var(--text-muted)' }}>
              Enforced server-side by the controller from verified peer credentials
            </div>
          </div>
          <Badge tone="neutral">ENFORCED</Badge>
        </div>

        <div style={{ display: 'flex', flexWrap: 'wrap', gap: '8px' }}>
          {(controllerInfo?.authorizedScopes ?? []).map((scope) => (
            <Badge key={scope} tone="primary">{scope}</Badge>
          ))}
        </div>
      </Card>

      <Card>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '14px' }}>
          <div>
            <h2 className="font-display" style={{ fontSize: '16px', fontWeight: 600 }}>
              Interface Preferences
            </h2>
            <div style={{ fontSize: '12px', color: 'var(--text-muted)' }}>
              Stored locally in your browser session
            </div>
          </div>
          <Badge tone="secondary">EDITABLE</Badge>
        </div>

        <div style={{ display: 'flex', flexDirection: 'column', gap: '16px' }}>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '12px' }}>
            <div>
              <div style={{ fontSize: '14px', fontWeight: 500 }}>Theme Mode</div>
              <div style={{ fontSize: '12px', color: 'var(--text-muted)' }}>
                Switch between dark slate canvas and warm off-white light theme.
              </div>
            </div>
            <Button variant="secondary" onClick={(e) => toggleTheme({ x: e.clientX, y: e.clientY })}>
              Current: {theme === 'dark' ? 'Dark' : 'Light'}
            </Button>
          </div>

          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '12px' }}>
            <div>
              <div style={{ fontSize: '14px', fontWeight: 500 }}>Reduced Motion</div>
              <div style={{ fontSize: '12px', color: 'var(--text-muted)' }}>
                Disable ink-wipe transitions, text decode, and rolling odometers.
              </div>
            </div>
            <label style={{ display: 'inline-flex', alignItems: 'center', gap: '8px', fontSize: '13px', cursor: 'pointer' }}>
              <input
                type="checkbox"
                checked={reducedMotion}
                onChange={(e) => setReducedMotion(e.target.checked)}
              />
              Enable Reduced Motion
            </label>
          </div>

          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '12px' }}>
            <div>
              <div style={{ fontSize: '14px', fontWeight: 500 }}>Data Refresh Interval</div>
              <div style={{ fontSize: '12px', color: 'var(--text-muted)' }}>
                Visibility-aware polling cadence for job and worker session updates.
              </div>
            </div>
            <div style={{ width: '160px' }}>
              <Select
                aria-label="Data refresh interval"
                value={String(refreshIntervalMs)}
                onChange={(e) => setRefreshIntervalMs(Number(e.target.value))}
              >
                <option value="2000">Every 2 seconds</option>
                <option value="5000">Every 5 seconds</option>
                <option value="10000">Every 10 seconds</option>
                <option value="30000">Every 30 seconds</option>
              </Select>
            </div>
          </div>
        </div>
      </Card>
    </div>
  );
};
