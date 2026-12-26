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
      color: 'var(--status-error)',
      border: '1px solid rgba(239, 68, 68, 0.45)',
      fontWeight: 500,
    },
  };

  return (
    <button
      ref={ref}
      disabled={disabled}
      style={{
        display: 'inline-flex',
        alignItems: 'center',
        justifyContent: 'center',
        gap: '8px',
        height: heights[size],
        padding: paddings[size],
        fontSize: size === 'sm' ? '12px' : '13px',
        borderRadius: '4px',
        cursor: disabled ? 'not-allowed' : 'pointer',
        opacity: disabled ? 0.5 : 1,
        transition: 'background-color 100ms ease-out, border-color 100ms ease-out, opacity 100ms ease-out',
        whiteSpace: 'nowrap',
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
      borderColor: 'var(--border-primary)',
      backgroundColor: 'var(--bg-elevated)',
    },
    primary: {
      color: 'var(--accent-primary)',
      borderColor: 'rgba(45, 212, 191, 0.35)',
      backgroundColor: 'var(--accent-primary-container)',
    },
    secondary: {
      color: 'var(--accent-on-secondary-container)',
      borderColor: 'rgba(75, 145, 226, 0.35)',
      backgroundColor: 'var(--accent-secondary-container)',
    },
    success: {
      color: 'var(--badge-success-fg)',
      borderColor: 'rgba(16, 185, 129, 0.35)',
      backgroundColor: 'rgba(16, 185, 129, 0.12)',
    },
    warning: {
      color: 'var(--badge-warning-fg)',
      borderColor: 'rgba(245, 158, 11, 0.35)',
      backgroundColor: 'rgba(245, 158, 11, 0.12)',
    },
    error: {
      color: 'var(--badge-error-fg)',
      borderColor: 'rgba(239, 68, 68, 0.35)',
      backgroundColor: 'rgba(239, 68, 68, 0.12)',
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
        border: '1px solid',
        borderRadius: '3px',
        whiteSpace: 'nowrap',
        ...tones[tone],
        ...style,
      }}
    >
      {dot && (
        <span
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
  <Card style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
    <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: '6px' }}>
      <span
        className="font-mono"
        style={{
          fontSize: '11px',
          letterSpacing: '0.06em',
          textTransform: 'uppercase',
          color: 'var(--text-muted)',
        }}
      >
        {label}
      </span>
      {scope && <Badge tone={tone}>{scope}</Badge>}
    </div>
    <div
      className="font-display tabular-nums"
      style={{ fontSize: '28px', fontWeight: 600, lineHeight: '32px', color: 'var(--text-primary)' }}
    >
      {typeof value === 'number' ? <Odometer value={value} /> : value}
    </div>
    {sublabel && (
      <div style={{ fontSize: '12px', color: 'var(--text-muted)' }}>{sublabel}</div>
    )}
  </Card>
);

export const Input: React.FC<
  React.InputHTMLAttributes<HTMLInputElement> & { label?: string; error?: string }
> = ({ label, error, style, id, ...rest }) => (
  <label style={{ display: 'flex', flexDirection: 'column', gap: '6px', width: '100%' }}>
    {label && (
      <span style={{ fontSize: '12px', fontWeight: 500, color: 'var(--text-muted)' }}>
        {label}
      </span>
    )}
    <input
      id={id}
      style={{
        height: '36px',
        padding: '0 10px',
        borderRadius: '4px',
        border: `1px solid ${error ? 'var(--status-error)' : 'var(--border-primary)'}`,
        backgroundColor: 'var(--bg-canvas)',
        color: 'var(--text-primary)',
        fontSize: '13px',
        width: '100%',
        ...style,
      }}
      {...rest}
    />
    {error && <span style={{ fontSize: '12px', color: 'var(--status-error)' }}>{error}</span>}
  </label>
);

export const Select: React.FC<
  React.SelectHTMLAttributes<HTMLSelectElement> & { label?: string }
> = ({ label, style, children, ...rest }) => (
  <label style={{ display: 'flex', flexDirection: 'column', gap: '6px', width: '100%' }}>
    {label && (
      <span style={{ fontSize: '12px', fontWeight: 500, color: 'var(--text-muted)' }}>
        {label}
      </span>
    )}
    <select
      style={{
        height: '36px',
        padding: '0 10px',
        borderRadius: '4px',
        border: '1px solid var(--border-primary)',
        backgroundColor: 'var(--bg-canvas)',
        color: 'var(--text-primary)',
        fontSize: '13px',
        width: '100%',
        ...style,
      }}
      {...rest}
    >
      {children}
    </select>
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
