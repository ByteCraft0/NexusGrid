/**
 * Adapted from React Bits (https://github.com/DavidHDev/react-bits)
 * Copyright (c) David Haz — MIT License.
 * Customized for NexusGrid industrial-modern design system.
 */
import React, { useEffect, useState } from 'react';
import { useTheme } from '../../app/themeHooks';

const GLYPHS = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_./';

interface DecryptedTextProps {
  text: string;
  active?: boolean;
  speedMs?: number;
  steps?: number;
}

export const DecryptedText: React.FC<DecryptedTextProps> = ({
  text,
  active = true,
  speedMs = 32,
  steps = 10,
}) => {
  const { reducedMotion } = useTheme();
  const [out, setOut] = useState(text);

  useEffect(() => {
    if (reducedMotion || !active) {
      setOut(text);
      return;
    }
    let step = 0;
    const id = window.setInterval(() => {
      step += 1;
      const settled = Math.floor((step / steps) * text.length);
      const next = text
        .split('')
        .map((ch, i) => {
          if (ch === ' ' || i < settled) return ch;
          return GLYPHS[Math.floor(Math.random() * GLYPHS.length)] ?? ch;
        })
        .join('');
      setOut(next);
      if (step >= steps) {
        window.clearInterval(id);
        setOut(text);
      }
    }, speedMs);
    return () => window.clearInterval(id);
  }, [text, active, reducedMotion, speedMs, steps]);

  return <>{out}</>;
};
