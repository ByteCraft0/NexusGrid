import React from 'react';

interface LogoProps {
  compact?: boolean;
  size?: number;
  className?: string;
}

export const NexusGridMark: React.FC<{ size?: number; className?: string }> = ({
  size = 24,
  className = '',
}) => (
  <svg
    width={size}
    height={size}
    viewBox="0 0 32 32"
    fill="none"
    xmlns="http://www.w3.org/2000/svg"
    className={className}
    aria-hidden="true"
  >
    <path
      d="M8 8L24 24M24 8L8 24M8 8H24V24H8V8Z"
      stroke="var(--border-primary)"
      strokeWidth="1.5"
    />
    <rect x="5.5" y="5.5" width="5" height="5" rx="1" fill="var(--text-primary)" />
    <rect x="21.5" y="5.5" width="5" height="5" rx="1" fill="var(--text-primary)" />
    <rect x="5.5" y="21.5" width="5" height="5" rx="1" fill="var(--text-primary)" />
    <rect x="21.5" y="21.5" width="5" height="5" rx="1" fill="var(--text-primary)" />
    <polygon points="16,10.5 21.5,16 16,21.5 10.5,16" fill="var(--accent-primary)" />
  </svg>
);

export const NexusGridLogo: React.FC<LogoProps> = ({
  compact = false,
  size = 26,
  className = '',
}) => (
  <span
    className={className}
    style={{
      display: 'inline-flex',
      alignItems: 'center',
      gap: '10px',
      userSelect: 'none',
    }}
  >
    <span
      style={{
        display: 'inline-flex',
        alignItems: 'center',
        justifyContent: 'center',
        width: size + 4,
        height: size + 4,
        border: '1px solid var(--border-primary)',
        borderRadius: 'var(--radius-md)',
        backgroundColor: 'var(--bg-elevated)',
        boxShadow: 'var(--shadow-sm)',
      }}
    >
      <NexusGridMark size={size - 4} />
    </span>
    {!compact && (
      <span
        className="font-display"
        style={{
          fontSize: '17px',
          fontWeight: 600,
          letterSpacing: '-0.02em',
          color: 'var(--text-primary)',
        }}
      >
        NexusGrid
      </span>
    )}
  </span>
);
