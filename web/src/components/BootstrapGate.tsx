import React, { useState } from 'react';
import { ShieldCheck, ArrowRight, KeyRound } from 'lucide-react';
import { useAuth } from '../app/authHooks';
import { GatewayError } from '../api/client';
import { NexusGridLogo } from './Logo';
import { Button, Card, Input } from './UI';

export const BootstrapGate: React.FC = () => {
  const { bootstrap } = useAuth();
  const [token, setToken] = useState('');
  const [submitting, setSubmitting] = useState(false);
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
    <div
      className="tech-grid-bg"
      style={{
        minHeight: '100vh',
        display: 'flex',
        alignItems: 'center',
        justifyContent: 'center',
        padding: '24px',
      }}
    >
      <Card brackets style={{ width: 'min(440px, 100%)', padding: '24px' }}>
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: '20px' }}>
          <NexusGridLogo />
          <span
            className="font-mono"
            style={{
              fontSize: '11px',
              color: 'var(--accent-primary)',
              display: 'inline-flex',
              alignItems: 'center',
              gap: '4px',
            }}
          >
            <ShieldCheck size={14} /> LOOPBACK AUTH
          </span>
        </div>

        <h1 className="font-display" style={{ fontSize: '20px', fontWeight: 600, marginBottom: '8px' }}>
          Authenticate Browser Session
        </h1>
        <p style={{ fontSize: '13px', color: 'var(--text-muted)', margin: '0 0 18px' }}>
          Enter the single-use bootstrap token emitted by <code className="font-mono">cmd/gateway</code> to
          establish an <code className="font-mono">HttpOnly</code> session cookie. Private mTLS keys remain
          server-side.
        </p>

        <form onSubmit={handleSubmit} style={{ display: 'flex', flexDirection: 'column', gap: '14px' }}>
          <Input
            label="One-Time Bootstrap Token"
            type="password"
            autoComplete="off"
            placeholder="Paste 64-character hex bootstrap token"
            value={token}
            onChange={(e) => setToken(e.target.value)}
            error={error}
          />
          <Button type="submit" variant="primary" disabled={submitting} style={{ width: '100%' }}>
            <KeyRound size={15} />
            {submitting ? 'Establishing Session...' : 'Establish Session'}
            <ArrowRight size={15} />
          </Button>
        </form>
      </Card>
    </div>
  );
};
