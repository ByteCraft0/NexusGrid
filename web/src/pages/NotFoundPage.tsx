import React from 'react';
import { Link } from 'react-router-dom';
import { Button, Card } from '../components/UI';

export const NotFoundPage: React.FC = () => (
  <div style={{ minHeight: '70vh', display: 'grid', placeItems: 'center', padding: '24px' }}>
    <Card brackets style={{ maxWidth: '480px', width: '100%' }}>
      <div className="font-mono" style={{ fontSize: '11px', color: 'var(--status-error)', marginBottom: '6px' }}>
        404 · ROUTE NOT FOUND
      </div>
      <h1 className="font-display" style={{ fontSize: '20px', fontWeight: 600, marginBottom: '8px' }}>
        Resource or route not found
      </h1>
      <p style={{ fontSize: '13px', color: 'var(--text-muted)', margin: '0 0 16px' }}>
        The requested route does not exist. Your session and navigation context remain intact.
      </p>
      <div style={{ display: 'flex', gap: '10px' }}>
        <Link to="/app">
          <Button variant="primary">Return to Overview</Button>
        </Link>
        <Link to="/">
          <Button variant="secondary">Landing Page</Button>
        </Link>
      </div>
    </Card>
  </div>
);
