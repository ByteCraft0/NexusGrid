import React, { useEffect, useRef } from 'react';
import type { BackgroundSceneProps } from '../bgTypes';
import { mountCanvas2D } from '../canvas2dHelpers';

interface DataPulse {
  x: number;
  y: number;
  size: number;
  speed: number;
  phase: number;
  accent: boolean;
}

const PixelStreamsScene: React.FC<BackgroundSceneProps> = ({ theme, quality }) => {
  const hostRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    const el = hostRef.current;
    if (!el) return;

    const count = quality === 'low' ? 24 : 42;
    const pulses: DataPulse[] = Array.from({ length: count }, (_, i) => ({
      x: 0.25 + Math.random() * 0.75,
      y: 0.12 + Math.random() * 0.72,
      size: 2 + (i % 3),
      speed: 0.04 + Math.random() * 0.08,
      phase: Math.random() * Math.PI * 2,
      accent: i % 2 === 0,
    }));

    return mountCanvas2D(el, ({ ctx, width, height, pointer }, elapsed, delta) => {
      ctx.clearRect(0, 0, width, height);

      const primary = theme === 'dark' ? '45, 212, 191' : '7, 110, 102';
      const secondary = theme === 'dark' ? '75, 145, 226' : '29, 90, 166';

      // Soft localized computational data-flow wave in the upper-right header/composer zone
      for (let w = 0; w < 3; w++) {
        ctx.beginPath();
        const baseY = height * (0.28 + w * 0.16);
        const amp = 12 + w * 4;
        for (let x = width * 0.15; x <= width; x += 14) {
          const normX = x / width;
          const y =
            baseY +
            Math.sin(normX * 6 + elapsed * (0.8 + w * 0.15) + w) * amp +
            (pointer.y - 0.5) * 10;
          if (x === width * 0.15) ctx.moveTo(x, y);
          else ctx.lineTo(x, y);
        }
        ctx.strokeStyle = `rgba(${w % 2 === 0 ? primary : secondary}, ${theme === 'dark' ? 0.12 : 0.11})`;
        ctx.lineWidth = 1.25;
        ctx.stroke();
      }

      // Localized pixel packets concentrating around the header/composer right edge
      for (const p of pulses) {
        p.x += p.speed * delta;
        if (p.x > 1.04) p.x = 0.22 + Math.random() * 0.15;
        const px = p.x * width;
        const py = p.y * height + Math.sin(elapsed * 1.4 + p.phase) * 6;
        const fade = Math.max(0, Math.min(1, (p.x - 0.2) * 1.5));
        const rgb = p.accent ? primary : secondary;
        const alpha = (theme === 'dark' ? 0.42 : 0.34) * fade;

        ctx.fillStyle = `rgba(${rgb}, ${alpha})`;
        ctx.fillRect(px, py, p.size, p.size);
      }
    });
  }, [theme, quality]);

  return <div ref={hostRef} style={{ width: '100%', height: '100%' }} />;
};

export default PixelStreamsScene;
