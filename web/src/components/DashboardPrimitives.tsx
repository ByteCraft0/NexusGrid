import React from 'react';
import { motion } from 'motion/react';
import { useTheme } from '../app/themeHooks';
import { Badge, DecodeText, Odometer } from './UI';
import type { BadgeTone } from './uiTone';

/**
 * Editorial page header for dashboard routes: Space Grotesk display title,
 * Instrument Serif italic accent subtitle, and optional right-hand action slot.
 */
export const PageHeader: React.FC<{
  eyebrow?: string;
  title: string;
  accent?: string;
  subtitle?: string;
  actions?: React.ReactNode;
  decode?: boolean;
}> = ({ eyebrow, title, accent, subtitle, actions, decode = false }) => (
  <header className="dash-page-header" data-route-section>
    <div style={{ minWidth: 0 }}>
      {eyebrow && (
        <div
          className="font-mono"
          style={{
            fontSize: '11px',
            letterSpacing: '0.08em',
            textTransform: 'uppercase',
            color: 'var(--accent-primary)',
            marginBottom: '6px',
          }}
        >
          {eyebrow}
        </div>
      )}
      <h1 className="dash-hero-title">
        {decode ? <DecodeText text={title} /> : title}
        {accent && (
          <>
            {' '}
            <span className="font-serif dash-hero-accent">{accent}</span>
          </>
        )}
      </h1>
      {subtitle && <p className="dash-hero-subtitle">{subtitle}</p>}
    </div>
    {actions && <div className="dash-header-actions">{actions}</div>}
  </header>
);

/**
 * Borderless metric cell separated by vertical hairline dividers in .dash-metric-strip.
 */
export const BorderlessMetric: React.FC<{
  label: string;
  value: number | string;
  sublabel?: string;
  scope?: string;
  tone?: BadgeTone;
}> = ({ label, value, sublabel, scope, tone = 'neutral' }) => (
  <div className="dash-metric-cell">
    <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: '8px' }}>
      <span className="dash-metric-label">{label}</span>
      {scope && (
        <Badge tone={tone} style={{ fontSize: '10px', padding: '1px 6px' }}>
          {scope}
        </Badge>
      )}
    </div>
    <div className="font-display tabular-nums dash-metric-value">
      {typeof value === 'number' ? <Odometer value={value} /> : value}
    </div>
    {sublabel && <div className="dash-metric-sub">{sublabel}</div>}
  </div>
);

/**
 * Underline-based filter tabs with a traveling Framer Motion indicator.
 */
export const UnderlineTabs: React.FC<{
  id: string;
  items: readonly { key: string; label: string; count?: number }[];
  activeKey: string;
  onChange: (key: string) => void;
}> = ({ id, items, activeKey, onChange }) => {
  const { reducedMotion } = useTheme();
  return (
    <div className="dash-underline-tabs" role="tablist">
      {items.map((item) => {
        const active = item.key === activeKey;
        return (
          <button
            key={item.key}
            type="button"
            role="tab"
            aria-selected={active}
            onClick={() => onChange(item.key)}
            className={`dash-underline-tab ${active ? 'active' : ''}`}
          >
            <span>{item.label}</span>
            {item.count !== undefined && (
              <span className="font-mono dash-underline-tab-count">{item.count}</span>
            )}
            {active && (
              <motion.span
                layoutId={`underline-tab-${id}`}
                className="dash-underline-indicator"
                transition={
                  reducedMotion
                    ? { duration: 0 }
                    : { type: 'spring', stiffness: 480, damping: 36 }
                }
                aria-hidden="true"
              />
            )}
          </button>
        );
      })}
    </div>
  );
};
