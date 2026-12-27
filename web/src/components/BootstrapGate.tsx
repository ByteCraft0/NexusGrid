import React, { useState } from 'react';
import { Link } from 'react-router-dom';
import { motion } from 'motion/react';
import { ShieldCheck, Sun, Moon, Lock, ArrowLeft } from 'lucide-react';
import { useAuth } from '../app/authHooks';
import { useTheme } from '../app/themeHooks';
import { GatewayError } from '../api/client';
import { NexusGridLogo } from './Logo';
import { Card, Input } from './UI';
import { ActionControl } from './controls/ControlSystem';
import { DashboardBackground } from './backgrounds/DashboardBackground';
import '../layouts/DashboardLayout.css';

export const BootstrapGate: React.FC = () => {
  const { bootstrap } = useAuth();
  const { theme, toggleTheme, reducedMotion } = useTheme();
  const [token, setToken] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [succeeded, setSucceeded] = useState(false);
  const [error, setError] = useState('');

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!token.trim()) {
      setError('Enter the one-time bootstrap token printed by the gateway.');
      return;
    }
    setSubmitting(true);
    setError('');
    try {
      await bootstrap(token);
      setSucceeded(true);
      setToken('');
    } catch (err) {
      if (err instanceof GatewayError) {
        setError(err.message);
      } else {
        setError('Unable to reach the local NexusGrid gateway.');
      }
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="auth-shell">
      <DashboardBackground sceneId="particle-tunnel" />

      <header
        style={{
          position: 'relative',
          zIndex: 2,
          height: '64px',
          padding: '0 28px',
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          borderBottom: '1px solid var(--border-subtle)',
          backgroundColor: 'color-mix(in srgb, var(--bg-canvas) 72%, transparent)',
          backdropFilter: 'blur(10px)',
        }}
      >
        <Link to="/" aria-label="NexusGrid Landing Page" style={{ display: 'inline-flex', alignItems: 'center', gap: '10px' }}>
          <NexusGridLogo />
        </Link>

        <div style={{ display: 'flex', alignItems: 'center', gap: '12px' }}>
          <Link to="/">
            <ActionControl size="sm" variant="underline-action" icon={<ArrowLeft size={14} />}>
              Public Overview
            </ActionControl>
          </Link>
          <ActionControl
            size="sm"
            variant="circle-icon"
            spinOnClick
            onClick={(e) => toggleTheme({ x: e.clientX, y: e.clientY })}
            aria-label={`Switch to ${theme === 'dark' ? 'light' : 'dark'} theme`}
            icon={theme === 'dark' ? <Sun size={14} /> : <Moon size={14} />}
          />
        </div>
      </header>

      <main className="auth-grid">
        <motion.div
          initial={reducedMotion ? false : { opacity: 0, y: 12 }}
          animate={{ opacity: 1, y: 0 }}
          transition={{ duration: 0.32, ease: [0.22, 1, 0.36, 1] }}
        >
          <div
            className="font-mono"
            style={{
              fontSize: '11px',
              letterSpacing: '0.08em',
              color: 'var(--accent-primary)',
              display: 'inline-flex',
              alignItems: 'center',
              gap: '6px',
              marginBottom: '14px',
            }}
          >
            <ShieldCheck size={14} /> LOOPBACK GATEWAY · mTLS BOUNDARY
          </div>

          <h1
            className="font-display"
            style={{
              fontSize: 'clamp(30px, 3.6vw, 44px)',
              fontWeight: 600,
              lineHeight: 1.08,
              letterSpacing: '-0.03em',
              marginBottom: '14px',
            }}
          >
            Control plane{' '}
            <span className="font-serif" style={{ fontStyle: 'italic', fontWeight: 400, color: 'var(--accent-primary)' }}>
              session gate.
            </span>
          </h1>

          <p style={{ fontSize: '14.5px', lineHeight: '22px', color: 'var(--text-muted)', maxWidth: '48ch', margin: '0 0 24px' }}>
            Exchange the single-use bootstrap token emitted by <code className="font-mono">cmd/gateway</code> for an{' '}
            <code className="font-mono">HttpOnly</code> session cookie. Private mTLS keys remain strictly server-side.
          </p>

          <div
            style={{
              display: 'grid',
              gridTemplateColumns: 'repeat(auto-fit, minmax(170px, 1fr))',
              gap: '16px',
              paddingTop: '18px',
              borderTop: '1px solid var(--border-subtle)',
            }}
          >
            <div>
              <div className="font-mono" style={{ fontSize: '11px', color: 'var(--accent-primary)' }}>01 · ONE-TIME</div>
              <div style={{ fontSize: '12.5px', color: 'var(--text-muted)', marginTop: '4px' }}>
                Tokens expire automatically and replay attempts are rejected.
              </div>
            </div>
            <div>
              <div className="font-mono" style={{ fontSize: '11px', color: 'var(--accent-primary)' }}>02 · SERVER-SIDE</div>
              <div style={{ fontSize: '12.5px', color: 'var(--text-muted)', marginTop: '4px' }}>
                Client &amp; observer certificates never leave the gateway process.
              </div>
            </div>
          </div>
        </motion.div>

        <motion.div
          initial={reducedMotion ? false : { opacity: 0, y: 16 }}
          animate={{ opacity: 1, y: 0 }}
          transition={{ duration: 0.36, delay: 0.06, ease: [0.22, 1, 0.36, 1] }}
        >
          <Card
            brackets
            style={{
              width: '100%',
              padding: '26px',
              backgroundColor: 'color-mix(in srgb, var(--bg-surface) 88%, transparent)',
              backdropFilter: 'blur(14px)',
              boxShadow: 'var(--shadow-lg)',
            }}
          >
            <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: '18px' }}>
              <span className="font-display" style={{ fontSize: '17px', fontWeight: 600 }}>
                Authenticate Browser Session
              </span>
              <Lock size={15} style={{ color: 'var(--accent-primary)' }} />
            </div>

            <form onSubmit={handleSubmit} style={{ display: 'flex', flexDirection: 'column', gap: '16px' }}>
              <Input
                label="One-Time Bootstrap Token"
                type="password"
                autoComplete="off"
                placeholder="Paste 64-character hex bootstrap token"
                value={token}
                onChange={(e) => setToken(e.target.value)}
                error={error}
              />
              <ActionControl
                type="submit"
                variant="capsule-primary"
                size="lg"
                loading={submitting}
                success={succeeded}
                style={{ width: '100%', justifyContent: 'space-between' }}
              >
                {succeeded
                  ? 'Session Established'
                  : submitting
                    ? 'Establishing Session...'
                    : 'Establish Session'}
              </ActionControl>
            </form>
          </Card>
        </motion.div>
      </main>
    </div>
  );
};
