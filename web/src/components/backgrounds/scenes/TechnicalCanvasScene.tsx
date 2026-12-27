import React, { useEffect, useRef } from 'react';
import type { BackgroundSceneProps } from '../bgTypes';
import { mountCanvas2D } from '../canvas2dHelpers';

const TechnicalCanvasScene: React.FC<BackgroundSceneProps> = ({ theme, quality }) => {
  const hostRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    const el = hostRef.current;
    if (!el) return;

    const count = quality === 'low' ? 28 : 56;
    const motes = Array.from({ length: count }, () => ({
      x: Math.random(),
      y: Math.random(),
      vx: (Math.random() - 0.5) * 0.012,
      vy: (Math.random() - 0.5) * 0.012,
      r: 1 + Math.random() * 1.4,
      phase: Math.random() * Math.PI * 2,
    }));

    return mountCanvas2D(el, ({ ctx, width, height, pointer }, elapsed, delta) => {
      ctx.clearRect(0, 0, width, height);

      const gridRgb = theme === 'dark' ? '75, 145, 226' : '30, 92, 168';
      const accentRgb = theme === 'dark' ? '45, 212, 191' : '6, 110, 102';

      // Subtle architectural crosshairs (restrained so topology SVG stays focal)
      const step = 64;
      const offX = (pointer.x - 0.5) * 10;
      const offY = (pointer.y - 0.5) * 10;
      ctx.strokeStyle = `rgba(${gridRgb}, ${theme === 'dark' ? 0.08 : 0.1})`;
      ctx.lineWidth = 1;
      for (let x = step; x < width; x += step) {
        for (let y = step; y < height; y += step) {
          const px = x + offX;
          const py = y + offY;
          ctx.beginPath();
          ctx.moveTo(px - 3, py);
          ctx.lineTo(px + 3, py);
          ctx.moveTo(px, py - 3);
          ctx.lineTo(px, py + 3);
          ctx.stroke();
        }
      }

      // Soft suspended ambient dust (clearly non-node micro-motes)
      for (const m of motes) {
        m.x = (m.x + m.vx * delta + 1) % 1;
        m.y = (m.y + m.vy * delta + 1) % 1;
        const alpha = (theme === 'dark' ? 0.28 : 0.3) * (0.6 + 0.4 * Math.sin(elapsed * 1.6 + m.phase));
        ctx.fillStyle = `rgba(${accentRgb}, ${alpha})`;
        ctx.fillRect(m.x * width, m.y * height, m.r, m.r);
      }
    });
  }, [theme, quality]);

  return <div ref={hostRef} style={{ width: '100%', height: '100%' }} />;
};

export default TechnicalCanvasScene;
