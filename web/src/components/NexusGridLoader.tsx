import React from 'react';
import { useTheme } from '../app/themeHooks';

export interface NexusGridLoaderProps {
  /** Contextual label describing the actual operation (no fabricated percentages). */
  label?: string;
  /** Optional concise secondary hint, e.g. route or endpoint context. */
  detail?: string;
  /** Compact inline variant vs centered stage variant. */
  compact?: boolean;
  className?: string;
  style?: React.CSSProperties;
}

/**
 * NexusGrid-branded geometric convergence loader:
 * - Four corner nodes converging around the central NexusGrid diamond
 * - Subtle rotation/morphing and teal scanning indicator
 * - Theme-aware (dark & light) and reduced-motion compliant
 */
export const NexusGridLoader: React.FC<NexusGridLoaderProps> = ({
  label = 'Loading',
  detail,
  compact = false,
  className = '',
  style,
}) => {
  const { reducedMotion } = useTheme();
  const markSize = compact ? 28 : 44;

  return (
    <div
      role="status"
      aria-live="polite"
      aria-busy="true"
      data-testid="nexusgrid-loader"
      data-reduced-motion={reducedMotion ? 'true' : 'false'}
      className={`nx-loader ${compact ? 'nx-loader-compact' : ''} ${className}`}
      style={style}
    >
      <div className="nx-loader-mark-wrap" style={{ width: markSize, height: markSize }}>
        <svg
          width={markSize}
          height={markSize}
          viewBox="0 0 44 44"
          fill="none"
          xmlns="http://www.w3.org/2000/svg"
          aria-hidden="true"
          className="nx-loader-svg"
        >
          {/* Architectural frame */}
          <path
            d="M10 10L34 34M34 10L10 34M10 10H34V34H10V10Z"
            stroke="var(--border-primary)"
            strokeWidth="1.25"
            className="nx-loader-lattice"
          />

          {/* Four converging corner nodes */}
          <rect x="7" y="7" width="6" height="6" rx="1.2" fill="var(--text-primary)" className="nx-loader-node nx-loader-node-tl" />
          <rect x="31" y="7" width="6" height="6" rx="1.2" fill="var(--text-primary)" className="nx-loader-node nx-loader-node-tr" />
          <rect x="7" y="31" width="6" height="6" rx="1.2" fill="var(--text-primary)" className="nx-loader-node nx-loader-node-bl" />
          <rect x="31" y="31" width="6" height="6" rx="1.2" fill="var(--text-primary)" className="nx-loader-node nx-loader-node-br" />

          {/* Central NexusGrid diamond */}
          <polygon
            points="22,14 30,22 22,30 14,22"
            fill="var(--accent-primary)"
            className="nx-loader-diamond"
          />
          <polygon
            points="22,17.5 26.5,22 22,26.5 17.5,22"
            fill="var(--bg-canvas)"
            opacity="0.32"
          />
        </svg>

        {/* Teal scanning sweep */}
        {!reducedMotion && <span className="nx-loader-scan" aria-hidden="true" />}
      </div>

      <div className="nx-loader-text">
        <span className="font-mono nx-loader-label">{label}</span>
        {detail && <span className="font-mono nx-loader-detail">{detail}</span>}
      </div>
    </div>
  );
};
