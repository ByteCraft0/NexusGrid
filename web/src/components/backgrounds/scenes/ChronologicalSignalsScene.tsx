import React, { useEffect, useRef } from 'react';
import type { BackgroundSceneProps } from '../bgTypes';
import { mountCanvas2D } from '../canvas2dHelpers';

const ChronologicalSignalsScene: React.FC<BackgroundSceneProps> = ({ theme, quality }) => {
  const hostRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    const el = hostRef.current;
    if (!el) return;

    const cols = quality === 'low' ? 18 : 34;
    const rows = quality === 'low' ? 12 : 20;
    const phases = Array.from({ length: cols * rows }, () => Math.random() * Math.PI * 2);

    return mountCanvas2D(el, ({ ctx, width, height, pointer }, elapsed) => {
      ctx.clearRect(0, 0, width, height);

      const primary = theme === 'dark' ? '45, 212, 191' : '6, 110, 102';
      const secondary = theme === 'dark' ? '75, 145, 226' : '30, 92, 168';
      const cellW = width / cols;
      const cellH = height / rows;

      for (let c = 0; c < cols; c++) {
        for (let r = 0; r < rows; r++) {
          const idx = c * rows + r;
          const phase = phases[idx] ?? 0;
          const wave = Math.sin(elapsed * 1.4 - c * 0.35 + phase);
          if (wave < 0.25) continue;

          const x = c * cellW + cellW * 0.35;
          const y = r * cellH + cellH * 0.35;
          const dist = Math.hypot(x / width - pointer.x, y / height - pointer.y);
          const boost = dist < 0.2 ? 1.5 : 1;
          const alpha = (wave - 0.25) * (theme === 'dark' ? 0.24 : 0.26) * boost;

          ctx.fillStyle = `rgba(${idx % 4 === 0 ? primary : secondary}, ${Math.min(0.45, alpha)})`;
          ctx.fillRect(x, y, 3.5, 3.5);
        }
      }
    });
  }, [theme, quality]);

  return <div ref={hostRef} style={{ width: '100%', height: '100%' }} />;
};

export default ChronologicalSignalsScene;
