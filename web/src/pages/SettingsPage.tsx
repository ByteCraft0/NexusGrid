import React from 'react';
import { useOutletContext } from 'react-router-dom';
import { Sun, Moon, Volume2, VolumeX, Play } from 'lucide-react';
import { motion } from 'motion/react';
import type { ControllerInfo } from '../types/api';
import { useTheme, type MotionIntensity } from '../app/themeHooks';
import { Select, StatusIndicator } from '../components/UI';
import { ActionControl, ElasticToggle, SegmentedCapsule } from '../components/controls/ControlSystem';
import { PageHeader } from '../components/DashboardPrimitives';
import { SettingsSkeleton } from '../components/PageSkeletons';
import { TechnicalTooltip } from '../components/TechnicalTooltip';
import { playUiSound } from '../utils/soundEffects';

interface OutletCtx {
  controllerInfo?: ControllerInfo;
  controllerConnected: boolean;
}

export const SettingsPage: React.FC = () => {
  const { controllerInfo, controllerConnected } = useOutletContext<OutletCtx>();
  const {
    theme,
    toggleTheme,
    reducedMotion,
    setReducedMotion,
    motionIntensity,
    effectiveMotionIntensity,
    setMotionIntensity,
    soundEnabled,
    setSoundEnabled,
    refreshIntervalMs,
    setRefreshIntervalMs,
  } = useTheme();

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: '30px' }}>
      <PageHeader
        eyebrow="GATEWAY & PREFERENCES"
        title="Controller &"
        accent="Identity"
        subtitle="Private keys, tokens, and database connection strings remain strictly server-side and are never exposed in the UI."
        actions={<StatusIndicator tone="neutral">READ-ONLY BOUNDARY</StatusIndicator>}
      />

      {/* Read-only Security & Identity Section */}
      <section data-route-section>
        {!controllerInfo ? (
          <SettingsSkeleton />
        ) : (
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(260px, 1fr))', gap: '20px 32px' }}>
          <div style={{ paddingBottom: '12px', borderBottom: '1px solid var(--border-subtle)' }}>
            <div className="font-mono" style={{ fontSize: '10.5px', color: 'var(--text-subtle)' }}>CONTROLLER ENDPOINT</div>
            <div className="font-mono" style={{ fontSize: '13.5px', marginTop: '5px' }}>
              {controllerInfo?.controllerEndpoint ?? '—'} ({controllerConnected ? 'Connected' : 'Disconnected'})
            </div>
          </div>

          <div style={{ paddingBottom: '12px', borderBottom: '1px solid var(--border-subtle)' }}>
            <div className="font-mono" style={{ fontSize: '10.5px', color: 'var(--text-subtle)' }}>
              <TechnicalTooltip term="mTLS">AUTHENTICATION MODE</TechnicalTooltip>
            </div>
            <div className="font-mono" style={{ fontSize: '13.5px', marginTop: '5px', color: 'var(--accent-primary)' }}>
              {controllerInfo?.securityMode === 'mtls'
                ? `Mutual TLS (${controllerInfo.negotiatedTlsVersion || 'TLS 1.2+'})`
                : controllerInfo?.securityMode ?? '—'}
            </div>
          </div>

          <div style={{ paddingBottom: '12px', borderBottom: '1px solid var(--border-subtle)' }}>
            <div className="font-mono" style={{ fontSize: '10.5px', color: 'var(--text-subtle)' }}>
              <TechnicalTooltip term="URI SAN">AUTHENTICATED PRINCIPAL</TechnicalTooltip>
            </div>
            <div className="font-mono" style={{ fontSize: '13.5px', marginTop: '5px', wordBreak: 'break-all' }}>
              {controllerInfo?.callerUri || controllerInfo?.callerPrincipal || '—'}
            </div>
          </div>

          <div style={{ paddingBottom: '12px', borderBottom: '1px solid var(--border-subtle)' }}>
            <div className="font-mono" style={{ fontSize: '10.5px', color: 'var(--text-subtle)' }}>CERTIFICATE VALIDITY</div>
            <div className="font-mono" style={{ fontSize: '13.5px', marginTop: '5px' }}>
              {controllerInfo?.certNotAfter ? `Valid until ${controllerInfo.certNotAfter}` : 'Unavailable (loopback mode)'}
            </div>
          </div>

          <div style={{ paddingBottom: '12px', borderBottom: '1px solid var(--border-subtle)' }}>
            <div className="font-mono" style={{ fontSize: '10.5px', color: 'var(--text-subtle)' }}>APPLICATION VERSION</div>
            <div className="font-mono" style={{ fontSize: '13.5px', marginTop: '5px' }}>
              NexusGrid {controllerInfo?.buildVersion ?? '—'}
            </div>
          </div>

          <div style={{ paddingBottom: '12px', borderBottom: '1px solid var(--border-subtle)' }}>
            <div className="font-mono" style={{ fontSize: '10.5px', color: 'var(--text-subtle)' }}>PROTOCOL &amp; STORE</div>
            <div className="font-mono" style={{ fontSize: '13.5px', marginTop: '5px' }}>
              {controllerInfo?.protocolVersion ?? 'nexus.v1'} ({controllerInfo?.storeBackend ?? '—'} · schema v{controllerInfo?.schemaVersion ?? 0})
            </div>
          </div>
        </div>
        )}
      </section>

      {/* Enforced Authorization Scopes */}
      <section className="dash-section" data-route-section>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '14px' }}>
          <div>
            <h2 className="dash-section-title">Authorization Scopes</h2>
            <div style={{ fontSize: '12px', color: 'var(--text-muted)', marginTop: '2px' }}>
              Enforced server-side by the controller from verified peer credentials
            </div>
          </div>
          <StatusIndicator tone="neutral">ENFORCED</StatusIndicator>
        </div>

        <div style={{ display: 'flex', flexWrap: 'wrap', gap: '12px 22px', alignItems: 'center' }}>
          {(controllerInfo?.authorizedScopes ?? []).map((scope) => (
            <StatusIndicator key={scope} tone="primary">
              {scope}
            </StatusIndicator>
          ))}
        </div>
      </section>

      {/* Editable Interface Preferences */}
      <section className="dash-section" data-route-section>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '18px' }}>
          <div>
            <h2 className="dash-section-title">Interface Preferences</h2>
            <div style={{ fontSize: '12px', color: 'var(--text-muted)', marginTop: '2px' }}>
              Stored locally in your browser session
            </div>
          </div>
          <StatusIndicator tone="secondary">EDITABLE</StatusIndicator>
        </div>

        <div style={{ display: 'flex', flexDirection: 'column' }}>
          <div style={{ display: 'flex', flexWrap: 'wrap', justifyContent: 'space-between', alignItems: 'center', gap: '12px', padding: '16px 0', borderBottom: '1px solid var(--border-subtle)' }}>
            <div>
              <div style={{ fontSize: '14px', fontWeight: 500 }}>Theme Mode</div>
              <div style={{ fontSize: '12.5px', color: 'var(--text-muted)', marginTop: '2px' }}>
                Switch between deep midnight charcoal dark mode and cool porcelain light mode.
              </div>
            </div>
            <SegmentedCapsule
              id="settings-theme"
              ariaLabel="Theme Mode"
              value={theme}
              onChange={(next) => {
                if (next !== theme) toggleTheme();
              }}
              options={[
                { key: 'dark', label: 'Dark', icon: <Moon size={12} /> },
                { key: 'light', label: 'Light', icon: <Sun size={12} /> },
              ]}
            />
          </div>

          <div style={{ display: 'flex', flexWrap: 'wrap', justifyContent: 'space-between', alignItems: 'center', gap: '12px', padding: '16px 0', borderBottom: '1px solid var(--border-subtle)' }}>
            <div>
              <div style={{ fontSize: '14px', fontWeight: 500 }}>Reduced Motion</div>
              <div style={{ fontSize: '12.5px', color: 'var(--text-muted)', marginTop: '2px' }}>
                Disable animated 3D/canvas backgrounds, ink-wipe transitions, text decode, and rolling odometers.
              </div>
            </div>
            <div style={{ display: 'inline-flex', alignItems: 'center', gap: '10px', fontSize: '13px' }}>
              <ElasticToggle
                checked={reducedMotion}
                onChange={setReducedMotion}
                ariaLabel="Enable Reduced Motion"
              />
              <span style={{ color: 'var(--text-muted)' }}>
                {reducedMotion ? 'Enabled' : 'Disabled'}
              </span>
            </div>
          </div>

          <div style={{ display: 'flex', flexWrap: 'wrap', justifyContent: 'space-between', alignItems: 'center', gap: '14px', padding: '16px 0', borderBottom: '1px solid var(--border-subtle)' }}>
            <div style={{ flex: '1 1 280px' }}>
              <div style={{ fontSize: '14px', fontWeight: 500 }}>Motion Intensity</div>
              <div style={{ fontSize: '12.5px', color: 'var(--text-muted)', marginTop: '2px' }}>
                Adjust background density, parallax amplitude, and decorative transition richness.
                {reducedMotion && ' Overridden by Reduced Motion.'}
              </div>
            </div>
            <div style={{ display: 'flex', alignItems: 'center', gap: '14px', flexWrap: 'wrap' }}>
              <div
                aria-hidden="true"
                data-testid="motion-intensity-preview"
                style={{
                  width: '48px',
                  height: '28px',
                  borderRadius: 'var(--radius-full)',
                  border: '1px solid var(--border-primary)',
                  backgroundColor: 'var(--bg-sunken)',
                  display: 'flex',
                  alignItems: 'center',
                  padding: '0 4px',
                  overflow: 'hidden',
                }}
              >
                <motion.span
                  key={effectiveMotionIntensity}
                  animate={
                    effectiveMotionIntensity === 'reduced'
                      ? { x: 14 }
                      : {
                          x: [0, 26, 0],
                        }
                  }
                  transition={
                    effectiveMotionIntensity === 'reduced'
                      ? { duration: 0 }
                      : {
                          duration:
                            effectiveMotionIntensity === 'subtle'
                              ? 2.8
                              : effectiveMotionIntensity === 'expressive'
                                ? 1.15
                                : 1.8,
                          repeat: Infinity,
                          ease: 'easeInOut',
                        }
                  }
                  style={{
                    width: '12px',
                    height: '12px',
                    borderRadius: '9999px',
                    backgroundColor: 'var(--accent-primary)',
                  }}
                />
              </div>
              <SegmentedCapsule
                id="settings-motion-intensity"
                ariaLabel="Motion Intensity"
                value={motionIntensity}
                onChange={(next) => setMotionIntensity(next as MotionIntensity)}
                options={[
                  { key: 'reduced', label: 'Reduced' },
                  { key: 'subtle', label: 'Subtle' },
                  { key: 'standard', label: 'Standard' },
                  { key: 'expressive', label: 'Expressive' },
                ]}
              />
            </div>
          </div>

          <div style={{ display: 'flex', flexWrap: 'wrap', justifyContent: 'space-between', alignItems: 'center', gap: '12px', padding: '16px 0', borderBottom: '1px solid var(--border-subtle)' }}>
            <div>
              <div style={{ fontSize: '14px', fontWeight: 500, display: 'inline-flex', alignItems: 'center', gap: '6px' }}>
                {soundEnabled ? <Volume2 size={15} color="var(--accent-primary)" /> : <VolumeX size={15} color="var(--text-muted)" />}
                Interaction Sounds
              </div>
              <div style={{ fontSize: '12.5px', color: 'var(--text-muted)', marginTop: '2px' }}>
                Optional non-musical audio cues for route completion, job submission, and notifications. Disabled by default.
              </div>
            </div>
            <div style={{ display: 'inline-flex', alignItems: 'center', gap: '10px', fontSize: '13px' }}>
              <ActionControl
                variant="underline-action"
                size="sm"
                icon={<Play size={12} />}
                onClick={() => playUiSound('preview', true, true)}
                aria-label="Preview interaction sound"
              >
                Preview
              </ActionControl>
              <ElasticToggle
                checked={soundEnabled}
                onChange={setSoundEnabled}
                ariaLabel="Enable Interaction Sounds"
              />
              <span style={{ color: 'var(--text-muted)' }}>
                {soundEnabled ? 'Enabled' : 'Disabled'}
              </span>
            </div>
          </div>

          <div style={{ display: 'flex', flexWrap: 'wrap', justifyContent: 'space-between', alignItems: 'center', gap: '12px', padding: '16px 0' }}>
            <div>
              <div style={{ fontSize: '14px', fontWeight: 500 }}>Data Refresh Interval</div>
              <div style={{ fontSize: '12.5px', color: 'var(--text-muted)', marginTop: '2px' }}>
                Visibility-aware polling cadence for job and worker session updates.
              </div>
            </div>
            <div style={{ width: '170px' }}>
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
      </section>
    </div>
  );
};
