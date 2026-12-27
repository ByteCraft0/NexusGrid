import React from 'react';
import { Link } from 'react-router-dom';
import { ArrowLeft } from 'lucide-react';
import { Button } from '../components/UI';
import { DashboardBackground } from '../components/backgrounds/DashboardBackground';

export const NotFoundPage: React.FC = () => (
  <div
    style={{
      position: 'relative',
      minHeight: '100vh',
      display: 'grid',
      placeItems: 'center',
      padding: '32px 24px',
      backgroundColor: 'var(--bg-canvas)',
      overflow: 'hidden',
    }}
  >
    <DashboardBackground sceneId="fragmented-particles" />
    <div style={{ position: 'relative', zIndex: 1, maxWidth: '540px', width: '100%' }}>
      <div
        className="font-mono"
        style={{
          fontSize: '11px',
          letterSpacing: '0.08em',
          color: 'var(--badge-error-fg)',
          marginBottom: '10px',
        }}
      >
        404 · ROUTE NOT FOUND
      </div>
      <h1
        className="font-display"
        style={{
          fontSize: 'clamp(28px, 3vw, 38px)',
          fontWeight: 600,
          lineHeight: 1.15,
          letterSpacing: '-0.025em',
          marginBottom: '12px',
        }}
      >
        Resource or route{' '}
        <span className="font-serif" style={{ fontStyle: 'italic', fontWeight: 400, color: 'var(--accent-primary)' }}>
          not found.
        </span>
      </h1>
      <p style={{ fontSize: '14px', lineHeight: '22px', color: 'var(--text-muted)', margin: '0 0 24px' }}>
        The requested route does not exist. Your session and navigation context remain intact.
      </p>
      <div style={{ display: 'flex', gap: '12px', flexWrap: 'wrap', paddingTop: '16px', borderTop: '1px solid var(--border-subtle)' }}>
        <Link to="/app">
          <Button variant="primary">
            <ArrowLeft size={14} /> Return to Overview
          </Button>
        </Link>
        <Link to="/">
          <Button variant="secondary">Landing Page</Button>
        </Link>
      </div>
    </div>
  </div>
);
