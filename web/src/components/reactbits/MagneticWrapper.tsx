/**
 * Adapted from React Bits Magnet (https://github.com/DavidHDev/react-bits)
 * Copyright (c) David Haz — MIT License.
 * Controlled subtle magnetic pull for primary interactive actions.
 */
import React, { useCallback, useRef, useState } from 'react';
import { useTheme } from '../../app/themeHooks';

interface MagneticWrapperProps {
  children: React.ReactNode;
  strength?: number;
  style?: React.CSSProperties;
}

export const MagneticWrapper: React.FC<MagneticWrapperProps> = ({
  children,
  strength = 0.16,
  style,
}) => {
  const { reducedMotion } = useTheme();
  const ref = useRef<HTMLDivElement>(null);
  const [offset, setOffset] = useState({ x: 0, y: 0 });
  const [hovering, setHovering] = useState(false);

  const onMouseMove = useCallback(
    (e: React.MouseEvent<HTMLDivElement>) => {
      if (reducedMotion || !ref.current) return;
      if (typeof window !== 'undefined' && window.matchMedia('(pointer: coarse)').matches) return;
      const rect = ref.current.getBoundingClientRect();
      const dx = (e.clientX - (rect.left + rect.width / 2)) * strength;
      const dy = (e.clientY - (rect.top + rect.height / 2)) * strength;
      const clamp = (v: number) => Math.max(-5, Math.min(5, v));
      setOffset({ x: clamp(dx), y: clamp(dy) });
    },
    [reducedMotion, strength],
  );

  return (
    <div
      ref={ref}
      onMouseMove={onMouseMove}
      onMouseEnter={() => setHovering(true)}
      onMouseLeave={() => {
        setHovering(false);
        setOffset({ x: 0, y: 0 });
      }}
      style={{
        display: 'inline-block',
        transform: reducedMotion ? undefined : `translate3d(${offset.x}px, ${offset.y}px, 0)`,
        transition: hovering ? 'transform 90ms ease-out' : 'transform 260ms var(--ease-out)',
        ...style,
      }}
    >
      {children}
    </div>
  );
};
