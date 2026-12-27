import React, { useEffect, useState } from 'react';
import { motion } from 'motion/react';
import { useTheme } from '../app/themeHooks';
import type { BadgeTone } from './uiTone';

type ButtonVariant = 'primary' | 'secondary' | 'ghost' | 'danger';
type ButtonSize = 'sm' | 'md' | 'lg';

interface ButtonProps extends React.ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: ButtonVariant;
  size?: ButtonSize;
}

export const Button = React.forwardRef<HTMLButtonElement, ButtonProps>(({
  variant = 'secondary',
  size = 'md',
  style,
  children,
  disabled,
  ...rest
}, ref) => {
  const heights: Record<ButtonSize, string> = { sm: '30px', md: '36px', lg: '42px' };
  const paddings: Record<ButtonSize, string> = {
    sm: '0 10px',
    md: '0 14px',
    lg: '0 18px',
  };

  const variants: Record<ButtonVariant, React.CSSProperties> = {
    primary: {
      backgroundColor: 'var(--accent-primary)',
      color: 'var(--accent-on-primary)',
      border: '1px solid var(--accent-primary)',
      fontWeight: 600,
    },
    secondary: {
      backgroundColor: 'var(--bg-surface)',
      color: 'var(--text-primary)',
      border: '1px solid var(--border-primary)',
      fontWeight: 500,
    },
    ghost: {
      backgroundColor: 'transparent',
      color: 'var(--text-muted)',
      border: '1px solid transparent',
      fontWeight: 500,
    },
    danger: {
      backgroundColor: 'transparent',
      color: 'var(--badge-error-fg)',
      border: '1px solid var(--badge-error-border)',
      fontWeight: 500,
    },
  };

  return (
    <button
      ref={ref}
      disabled={disabled}
      className={`nx-btn nx-btn-${variant} ${rest.className ?? ''}`}
      style={{
        display: 'inline-flex',
        alignItems: 'center',
        justifyContent: 'center',
        gap: '8px',
        height: heights[size],
        padding: paddings[size],
        fontSize: size === 'sm' ? '12px' : '13px',
        borderRadius: 'var(--radius-md)',
        cursor: disabled ? 'not-allowed' : 'pointer',
        opacity: disabled ? 0.5 : 1,
        transition:
          'background-color 140ms var(--ease-out), border-color 140ms var(--ease-out), color 140ms var(--ease-out), box-shadow 140ms var(--ease-out), transform 120ms var(--ease-out)',
        whiteSpace: 'nowrap',
        boxShadow: variant === 'primary' ? 'var(--shadow-sm)' : undefined,
        ...variants[variant],
        ...style,
      }}
      {...rest}
    >
      {children}
    </button>
  );
});
Button.displayName = 'Button';

export const Badge: React.FC<{
  tone?: BadgeTone;
  children: React.ReactNode;
  dot?: boolean;
  style?: React.CSSProperties;
}> = ({ tone = 'neutral', children, dot = false, style }) => {
  const tones: Record<BadgeTone, React.CSSProperties> = {
    neutral: {
      color: 'var(--text-muted)',
      backgroundColor: 'color-mix(in srgb, var(--bg-elevated) 70%, transparent)',
    },
    primary: {
      color: 'var(--accent-primary)',
      backgroundColor: 'color-mix(in srgb, var(--accent-primary) 12%, transparent)',
    },
    secondary: {
      color: 'var(--accent-secondary)',
      backgroundColor: 'color-mix(in srgb, var(--accent-secondary) 12%, transparent)',
    },
    success: {
      color: 'var(--badge-success-fg)',
      backgroundColor: 'var(--badge-success-bg)',
    },
    warning: {
      color: 'var(--badge-warning-fg)',
      backgroundColor: 'var(--badge-warning-bg)',
    },
    error: {
      color: 'var(--badge-error-fg)',
      backgroundColor: 'var(--badge-error-bg)',
    },
  };

  return (
    <span
      className="font-mono"
      style={{
        display: 'inline-flex',
        alignItems: 'center',
        gap: '6px',
        padding: '2px 8px',
        fontSize: '11px',
        fontWeight: 500,
        letterSpacing: '0.04em',
        textTransform: 'uppercase',
        borderRadius: '9999px',
        whiteSpace: 'nowrap',
        ...tones[tone],
        ...style,
      }}
    >
      {dot && (
        <span
          aria-hidden="true"
          style={{
            width: '6px',
            height: '6px',
            borderRadius: '9999px',
            backgroundColor: 'currentColor',
          }}
        />
      )}
      {children}
    </span>
  );
};

/**
 * Borderless inline status indicator (dot + mono typography) to replace heavy
 * rectangular status badges in tables, headers, and telemetry strips.
 */
export const StatusIndicator: React.FC<{
  tone?: BadgeTone;
  children: React.ReactNode;
  pulse?: boolean;
  style?: React.CSSProperties;
}> = ({ tone = 'neutral', children, pulse = false, style }) => {
  const colors: Record<BadgeTone, string> = {
    neutral: 'var(--text-muted)',
    primary: 'var(--accent-primary)',
    secondary: 'var(--accent-secondary)',
    success: 'var(--badge-success-fg)',
    warning: 'var(--badge-warning-fg)',
    error: 'var(--badge-error-fg)',
  };

  return (
    <span
      className="font-mono"
      style={{
        display: 'inline-flex',
        alignItems: 'center',
        gap: '7px',
        fontSize: '11px',
        fontWeight: 600,
        letterSpacing: '0.04em',
        textTransform: 'uppercase',
        color: colors[tone],
        whiteSpace: 'nowrap',
        ...style,
      }}
    >
      <span
        aria-hidden="true"
        style={{
          width: '7px',
          height: '7px',
          borderRadius: '9999px',
          backgroundColor: 'currentColor',
          boxShadow: pulse ? '0 0 0 3px color-mix(in srgb, currentColor 22%, transparent)' : undefined,
        }}
      />
      {children}
    </span>
  );
};

export const Card: React.FC<{
  children: React.ReactNode;
  brackets?: boolean;
  style?: React.CSSProperties;
  className?: string;
}> = ({ children, brackets = false, style, className = '' }) => (
  <div
    className={`tech-frame ${brackets ? 'tech-brackets' : ''} ${className}`}
    style={{
      padding: '16px',
      ...style,
    }}
  >
    {children}
  </div>
);

export const MetricCard: React.FC<{
  label: string;
  value: number | string;
  sublabel?: string;
  scope?: string;
  tone?: BadgeTone;
}> = ({ label, value, sublabel, scope, tone = 'neutral' }) => (
  <Card
    className="tech-frame-interactive"
    style={{
      display: 'flex',
      flexDirection: 'column',
      justifyContent: 'space-between',
      gap: '10px',
      minHeight: '112px',
    }}
  >
    <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: '8px', minWidth: 0 }}>
      <span
        style={{
          fontSize: '12px',
          fontWeight: 500,
          letterSpacing: '0.01em',
          color: 'var(--text-muted)',
          whiteSpace: 'nowrap',
          overflow: 'hidden',
          textOverflow: 'ellipsis',
        }}
      >
        {label}
      </span>
      {scope && (
        <Badge tone={tone} style={{ flexShrink: 0, fontSize: '10px', padding: '1px 6px' }}>
          {scope}
        </Badge>
      )}
    </div>
    <div
      className="font-display tabular-nums"
      style={{ fontSize: '30px', fontWeight: 600, lineHeight: '34px', color: 'var(--text-primary)' }}
    >
      {typeof value === 'number' ? <Odometer value={value} /> : value}
    </div>
    {sublabel && (
      <div style={{ fontSize: '12px', color: 'var(--text-subtle)', lineHeight: '16px' }}>{sublabel}</div>
    )}
  </Card>
);

export const Input: React.FC<
  React.InputHTMLAttributes<HTMLInputElement> & { label?: string; error?: string }
> = ({ label, error, style, id, className = '', ...rest }) => (
  <label className="nx-field">
    {label && <span className="nx-field-label">{label}</span>}
    <span className="nx-field-control-wrap">
      <input
        id={id}
        className={`nx-field-input ${className}`}
        style={{
          borderBottomColor: error ? 'var(--status-error)' : undefined,
          ...style,
        }}
        {...rest}
      />
    </span>
    {error && <span style={{ fontSize: '12px', color: 'var(--status-error)' }}>{error}</span>}
  </label>
);

export const Select: React.FC<
  React.SelectHTMLAttributes<HTMLSelectElement> & { label?: string }
> = ({ label, style, className = '', children, ...rest }) => (
  <label className="nx-field">
    {label && <span className="nx-field-label">{label}</span>}
    <span className="nx-field-control-wrap">
      <select className={`nx-field-select ${className}`} style={style} {...rest}>
        {children}
      </select>
    </span>
  </label>
);

export const ProgressBar: React.FC<{
  value: number;
  max: number;
  tone?: 'primary' | 'error' | 'warning';
  label?: string;
}> = ({ value, max, tone = 'primary', label = 'Progress' }) => {
  const pct = max > 0 ? Math.min(100, Math.max(0, (value / max) * 100)) : 0;
  const fill =
    tone === 'error'
      ? 'var(--status-error)'
      : tone === 'warning'
        ? 'var(--status-warning)'
        : 'var(--accent-primary)';
  return (
    <div
      role="progressbar"
      aria-label={label}
      aria-valuenow={value}
      aria-valuemin={0}
      aria-valuemax={max}
      style={{
        width: '100%',
        height: '6px',
        backgroundColor: 'var(--bg-elevated)',
        borderRadius: '2px',
        overflow: 'hidden',
        border: '1px solid var(--border-subtle)',
      }}
    >
      <div
        style={{
          width: `${pct}%`,
          height: '100%',
          backgroundColor: fill,
          transition: 'width 220ms var(--ease-out)',
        }}
      />
    </div>
  );
};

export const Odometer: React.FC<{ value: number }> = ({ value }) => {
  const { reducedMotion } = useTheme();
  const [displayed, setDisplayed] = useState(value);

  useEffect(() => {
    if (reducedMotion || displayed === value) {
      setDisplayed(value);
      return;
    }
    const start = displayed;
    const diff = value - start;
    const startTime = performance.now();
    const duration = 300;
    let raf = 0;

    const tick = (now: number) => {
      const t = Math.min(1, (now - startTime) / duration);
      const eased = 1 - Math.pow(1 - t, 3);
      setDisplayed(Math.round(start + diff * eased));
      if (t < 1) {
        raf = requestAnimationFrame(tick);
      }
    };
    raf = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(raf);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [value, reducedMotion]);

  return <span className="tabular-nums">{displayed.toLocaleString()}</span>;
};

const GLYPHS = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_./';

export const DecodeText: React.FC<{ text: string; active?: boolean }> = ({
  text,
  active = true,
}) => {
  const { reducedMotion } = useTheme();
  const [out, setOut] = useState(text);

  useEffect(() => {
    if (reducedMotion || !active) {
      setOut(text);
      return;
    }
    let step = 0;
    const totalSteps = 10;
    const id = window.setInterval(() => {
      step++;
      const settled = Math.floor((step / totalSteps) * text.length);
      const next = text
        .split('')
        .map((ch, i) => {
          if (ch === ' ' || i < settled) return ch;
          return GLYPHS[Math.floor(Math.random() * GLYPHS.length)] ?? ch;
        })
        .join('');
      setOut(next);
      if (step >= totalSteps) {
        window.clearInterval(id);
        setOut(text);
      }
    }, 36);
    return () => window.clearInterval(id);
  }, [text, active, reducedMotion]);

  return <>{out}</>;
};

export const AnimatedCheckmark: React.FC<{ size?: number }> = ({ size = 16 }) => {
  const { reducedMotion } = useTheme();
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true">
      <circle cx="12" cy="12" r="9" stroke="var(--status-success)" strokeWidth="1.75" />
      <motion.path
        d="M8 12.5L10.8 15.2L16.2 9.5"
        stroke="var(--status-success)"
        strokeWidth="2"
        strokeLinecap="round"
        strokeLinejoin="round"
        initial={reducedMotion ? false : { pathLength: 0 }}
        animate={{ pathLength: 1 }}
        transition={{ duration: 0.25 }}
      />
    </svg>
  );
};
