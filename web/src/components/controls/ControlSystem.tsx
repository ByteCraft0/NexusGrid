import React, { useCallback, useRef, useState } from 'react';
import { motion } from 'motion/react';
import { ArrowRight, Check, Loader2 } from 'lucide-react';
import { useTheme } from '../../app/themeHooks';
import './ControlSystem.css';

export type ControlVariant =
  | 'capsule-primary'
  | 'chamfered'
  | 'circle-icon'
  | 'corner-bracket'
  | 'underline-action'
  | 'split-capsule'
  | 'diamond-icon'
  | 'hex-tech'
  | 'destructive';

export type ControlSize = 'sm' | 'md' | 'lg';

interface RippleItem {
  id: number;
  x: number;
  y: number;
  size: number;
}

export interface ActionControlProps extends React.ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: ControlVariant;
  size?: ControlSize;
  icon?: React.ReactNode;
  loading?: boolean;
  success?: boolean;
  magnetic?: boolean;
  spinOnClick?: boolean;
}

/**
 * Typed interactive control component implementing NexusGrid's approved
 * shape and motion variants (01–07, 10, 11) with full keyboard, focus,
 * disabled, loading, and reduced-motion support.
 */
export const ActionControl = React.forwardRef<HTMLButtonElement, ActionControlProps>(
  (
    {
      variant = 'capsule-primary',
      size = 'md',
      icon,
      loading = false,
      success = false,
      magnetic = false,
      spinOnClick = false,
      children,
      className = '',
      style,
      disabled,
      onClick,
      onMouseMove,
      onMouseLeave,
      type = 'button',
      ...rest
    },
    ref,
  ) => {
    const { reducedMotion } = useTheme();
    const localRef = useRef<HTMLButtonElement | null>(null);
    const [offset, setOffset] = useState({ x: 0, y: 0 });
    const [ripples, setRipples] = useState<RippleItem[]>([]);
    const [spinning, setSpinning] = useState(false);

    const setRefs = useCallback(
      (node: HTMLButtonElement | null) => {
        localRef.current = node;
        if (typeof ref === 'function') ref(node);
        else if (ref) ref.current = node;
      },
      [ref],
    );

    const handleMouseMove = (e: React.MouseEvent<HTMLButtonElement>) => {
      onMouseMove?.(e);
      if (reducedMotion || disabled || loading) return;
      const el = localRef.current;
      if (!el) return;
      const rect = el.getBoundingClientRect();
      const relX = ((e.clientX - rect.left) / rect.width) * 100;
      const relY = ((e.clientY - rect.top) / rect.height) * 100;
      el.style.setProperty('--mx', `${relX}%`);
      el.style.setProperty('--my', `${relY}%`);

      if (magnetic || variant === 'capsule-primary') {
        const dx = (e.clientX - (rect.left + rect.width / 2)) * 0.16;
        const dy = (e.clientY - (rect.top + rect.height / 2)) * 0.2;
        setOffset({
          x: Math.max(-6, Math.min(6, dx)),
          y: Math.max(-4, Math.min(4, dy)),
        });
      }
    };

    const handleMouseLeave = (e: React.MouseEvent<HTMLButtonElement>) => {
      onMouseLeave?.(e);
      if (offset.x !== 0 || offset.y !== 0) {
        setOffset({ x: 0, y: 0 });
      }
    };

    const handleClick = (e: React.MouseEvent<HTMLButtonElement>) => {
      if (disabled || loading) return;
      if (!reducedMotion && localRef.current) {
        const rect = localRef.current.getBoundingClientRect();
        const isKeyboard = e.clientX === 0 && e.clientY === 0;
        const x = isKeyboard ? rect.width / 2 : e.clientX - rect.left;
        const y = isKeyboard ? rect.height / 2 : e.clientY - rect.top;
        const rippleSize = Math.max(rect.width, rect.height);
        const id = Date.now() + Math.random();
        setRipples((prev) => [...prev.slice(-2), { id, x, y, size: rippleSize }]);
        window.setTimeout(() => {
          setRipples((prev) => prev.filter((r) => r.id !== id));
        }, 540);
      }
      if (spinOnClick && !reducedMotion) {
        setSpinning(true);
        window.setTimeout(() => setSpinning(false), 620);
      }
      onClick?.(e);
    };

    const sizeClass = size !== 'md' ? `nx-size-${size}` : '';
    const spinClass = spinning ? 'nx-spin-active' : '';
    const transformStyle =
      !reducedMotion && (offset.x !== 0 || offset.y !== 0)
        ? { transform: `translate3d(${offset.x}px, ${offset.y}px, 0)` }
        : undefined;

    const renderIcon = () => {
      if (loading) {
        return (
          <span className="nx-ctrl-icon" aria-hidden="true">
            <Loader2 size={14} className="nx-spin-loop" />
          </span>
        );
      }
      if (success) {
        return (
          <span className="nx-ctrl-icon" aria-hidden="true">
            <Check size={14} />
          </span>
        );
      }
      if (icon) {
        return (
          <span className="nx-ctrl-icon" aria-hidden="true">
            {icon}
          </span>
        );
      }
      return null;
    };

    const rippleNodes = ripples.map((r) => (
      <span
        key={r.id}
        className="nx-ctrl-ripple"
        style={{ left: r.x, top: r.y, width: r.size, height: r.size }}
        aria-hidden="true"
      />
    ));

    if (variant === 'chamfered') {
      return (
        <button
          ref={setRefs}
          type={type}
          disabled={disabled || loading}
          aria-busy={loading || undefined}
          className={`nx-ctrl nx-v-chamfered ${sizeClass} ${className}`}
          style={{ ...transformStyle, ...style }}
          onMouseMove={handleMouseMove}
          onMouseLeave={handleMouseLeave}
          onClick={handleClick}
          {...rest}
        >
          <span className="nx-chamfered-surface">
            {rippleNodes}
            <span className="nx-ctrl-inner">
              {renderIcon()}
              {children}
            </span>
          </span>
        </button>
      );
    }

    if (variant === 'hex-tech') {
      return (
        <button
          ref={setRefs}
          type={type}
          disabled={disabled || loading}
          aria-busy={loading || undefined}
          className={`nx-ctrl nx-v-hex-tech ${sizeClass} ${className}`}
          style={{ ...transformStyle, ...style }}
          onMouseMove={handleMouseMove}
          onMouseLeave={handleMouseLeave}
          onClick={handleClick}
          {...rest}
        >
          <span className="nx-hex-surface">
            {rippleNodes}
            <span className="nx-ctrl-inner">
              {renderIcon()}
              {children}
            </span>
          </span>
        </button>
      );
    }

    if (variant === 'diamond-icon') {
      return (
        <button
          ref={setRefs}
          type={type}
          disabled={disabled || loading}
          aria-busy={loading || undefined}
          className={`nx-ctrl nx-v-diamond-icon ${sizeClass} ${className}`}
          style={{ ...transformStyle, ...style }}
          onMouseMove={handleMouseMove}
          onMouseLeave={handleMouseLeave}
          onClick={handleClick}
          {...rest}
        >
          <span className="nx-diamond-frame">
            <span className="nx-diamond-icon-inner">{renderIcon() || children}</span>
          </span>
        </button>
      );
    }

    return (
      <button
        ref={setRefs}
        type={type}
        disabled={disabled || loading}
        aria-busy={loading || undefined}
        className={`nx-ctrl nx-v-${variant} ${sizeClass} ${spinClass} ${className}`}
        style={{ ...transformStyle, ...style }}
        onMouseMove={handleMouseMove}
        onMouseLeave={handleMouseLeave}
        onClick={handleClick}
        {...rest}
      >
        {rippleNodes}
        {variant === 'corner-bracket' && (
          <>
            <span className="nx-bracket-tr" aria-hidden="true" />
            <span className="nx-bracket-bl" aria-hidden="true" />
          </>
        )}
        <span className="nx-ctrl-inner">
          {variant !== 'capsule-primary' && variant !== 'split-capsule' && renderIcon()}
          {variant === 'capsule-primary' && (
            <>
              <span>{children}</span>
              <span className="nx-capsule-arrow-badge" aria-hidden="true">
                {loading ? (
                  <Loader2 size={13} className="nx-spin-loop" />
                ) : success ? (
                  <Check size={13} />
                ) : (
                  icon || <ArrowRight size={13} />
                )}
              </span>
            </>
          )}
          {variant === 'split-capsule' && (
            <>
              <span>{children}</span>
              <span className="nx-split-orb" aria-hidden="true">
                {loading ? <Loader2 size={13} /> : icon || <ArrowRight size={13} />}
              </span>
            </>
          )}
          {variant !== 'capsule-primary' && variant !== 'split-capsule' && children}
          {variant === 'underline-action' && !icon && (
            <span className="nx-ctrl-arrow" aria-hidden="true">
              <ArrowRight size={13} />
            </span>
          )}
        </span>
      </button>
    );
  },
);
ActionControl.displayName = 'ActionControl';

/**
 * Variant 08 — Segmented Capsule
 * Unified capsule rail with a traveling shared-layout selection pill.
 */
export interface SegmentedOption<T extends string> {
  key: T;
  label: string;
  icon?: React.ReactNode;
}

export function SegmentedCapsule<T extends string>({
  id,
  options,
  value,
  onChange,
  ariaLabel,
}: {
  id: string;
  options: readonly SegmentedOption<T>[];
  value: T;
  onChange: (next: T) => void;
  ariaLabel?: string;
}) {
  const { reducedMotion } = useTheme();
  return (
    <div className="nx-segmented-rail" role="group" aria-label={ariaLabel}>
      {options.map((opt) => {
        const active = opt.key === value;
        return (
          <button
            key={opt.key}
            type="button"
            aria-pressed={active}
            onClick={() => onChange(opt.key)}
            className={`nx-segmented-item ${active ? 'active' : ''}`}
          >
            {active && (
              <motion.span
                layoutId={`nx-segmented-${id}`}
                className="nx-segmented-pill"
                transition={
                  reducedMotion ? { duration: 0 } : { type: 'spring', stiffness: 460, damping: 34 }
                }
                aria-hidden="true"
              />
            )}
            <span className="nx-segmented-label">
              {opt.icon}
              <span>{opt.label}</span>
            </span>
          </button>
        );
      })}
    </div>
  );
}

/**
 * Variant 12 — Elastic Toggle
 * Rounded track + circular thumb with elastic spring motion.
 */
export const ElasticToggle: React.FC<{
  checked: boolean;
  onChange: (next: boolean) => void;
  ariaLabel: string;
  id?: string;
}> = ({ checked, onChange, ariaLabel, id }) => {
  const { reducedMotion } = useTheme();
  return (
    <button
      id={id}
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={ariaLabel}
      className="nx-elastic-toggle"
      onClick={() => onChange(!checked)}
    >
      <motion.span
        className="nx-elastic-thumb"
        animate={{ x: checked ? 22 : 0 }}
        transition={
          reducedMotion
            ? { duration: 0 }
            : { type: 'spring', stiffness: 520, damping: 28, mass: 0.75 }
        }
        aria-hidden="true"
      />
    </button>
  );
};
