/**
 * Adapted from React Bits (https://github.com/DavidHDev/react-bits)
 * Copyright (c) David Haz — MIT License.
 * Customized for NexusGrid industrial-modern design system.
 */
import React, { useCallback, useRef, useState } from 'react';
import { useTheme } from '../../app/themeHooks';

interface SpotlightCardProps {
  children: React.ReactNode;
  className?: string;
  style?: React.CSSProperties;
  brackets?: boolean;
  spotlightColor?: string;
}

export const SpotlightCard: React.FC<SpotlightCardProps> = ({
  children,
  className = '',
  style,
  brackets = false,
  spotlightColor = 'var(--spotlight-color)',
}) => {
  const cardRef = useRef<HTMLDivElement>(null);
  const { reducedMotion } = useTheme();
  const [pos, setPos] = useState({ x: 0, y: 0 });
  const [opacity, setOpacity] = useState(0);

  const handleMouseMove = useCallback(
    (e: React.MouseEvent<HTMLDivElement>) => {
      if (reducedMotion || !cardRef.current) return;
      const rect = cardRef.current.getBoundingClientRect();
      setPos({ x: e.clientX - rect.left, y: e.clientY - rect.top });
    },
    [reducedMotion],
  );

  return (
    <div
      ref={cardRef}
      onMouseMove={handleMouseMove}
      onMouseEnter={() => !reducedMotion && setOpacity(1)}
      onMouseLeave={() => setOpacity(0)}
      className={`tech-frame tech-frame-interactive ${brackets ? 'tech-brackets' : ''} ${className}`}
      style={{
        position: 'relative',
        overflow: 'hidden',
        padding: '18px',
        ...style,
      }}
    >
      {!reducedMotion && (
        <div
          aria-hidden="true"
          style={{
            pointerEvents: 'none',
            position: 'absolute',
            inset: 0,
            opacity,
            transition: 'opacity 220ms ease-out',
            background: `radial-gradient(420px circle at ${pos.x}px ${pos.y}px, ${spotlightColor}, transparent 65%)`,
          }}
        />
      )}
      <div style={{ position: 'relative', zIndex: 1 }}>{children}</div>
    </div>
  );
};
