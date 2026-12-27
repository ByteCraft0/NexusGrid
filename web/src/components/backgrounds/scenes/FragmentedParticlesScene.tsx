import React, { useEffect, useRef } from 'react';
import type { BackgroundSceneProps } from '../bgTypes';
import { mountCanvas2D } from '../canvas2dHelpers';

const FragmentedParticlesScene: React.FC<BackgroundSceneProps> = ({ theme, quality }) => {
  const hostRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    const el = hostRef.current;
    if (!el) return;

    const count = quality === 'low' ? 36 : 72;
    const shards = Array.from({ length: count }, (_, i) => {
      const angle = (i / count) * Math.PI * 2;
      const dist = 0.14 + Math.random() * 0.28;
      return {
        homeX: 0.5 + Math.cos(angle) * dist,
        homeY: 0.5 + Math.sin(angle) * dist,
        driftX: (Math.random() - 0.5) * 0.18,
        driftY: (Math.random() - 0.5) * 0.18,
        size: 2.5 + Math.random() * 3.5,
        phase: Math.random() * Math.PI * 2,
      };
    });

    return mountCanvas2D(el, ({ ctx, width, height, pointer }, elapsed) => {
      ctx.clearRect(0, 0, width, height);

      const primary = theme === 'dark' ? '45, 212, 191' : '6, 110, 102';
      const secondary = theme === 'dark' ? '245, 158, 11' : '180, 83, 9';
      // Oscillate gently between fragmented and reassembled states
      const reassemble = 0.5 + 0.5 * Math.sin(elapsed * 0.55);

      shards.forEach((s, i) => {
        const x = (s.homeX + s.driftX * (1 - reassemble) + (pointer.x - 0.5) * 0.04) * width;
        const y = (s.homeY + s.driftY * (1 - reassemble) + (pointer.y - 0.5) * 0.04) * height;
        const alpha = (theme === 'dark' ? 0.34 : 0.36) * (0.65 + 0.35 * Math.sin(elapsed * 1.4 + s.phase));

        ctx.fillStyle = `rgba(${i % 5 === 0 ? secondary : primary}, ${alpha})`;
        ctx.fillRect(x, y, s.size, s.size);
      });
    });
  }, [theme, quality]);

  return <div ref={hostRef} style={{ width: '100%', height: '100%' }} />;
};

export default FragmentedParticlesScene;
