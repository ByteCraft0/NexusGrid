import React, { useEffect, useRef, useState } from 'react';
import { useTheme } from '../app/themeHooks';

interface VantaEffectInstance {
  destroy: () => void;
}

function canRunWebGL(): boolean {
  if (typeof window === 'undefined') return false;
  try {
    const canvas = document.createElement('canvas');
    return Boolean(
      window.WebGLRenderingContext &&
        (canvas.getContext('webgl') || canvas.getContext('experimental-webgl')),
    );
  } catch {
    return false;
  }
}

function isLowPowerOrMobile(): boolean {
  if (typeof window === 'undefined') return true;
  const narrow = window.matchMedia?.('(max-width: 767px)').matches ?? false;
  const cores = typeof navigator !== 'undefined' ? navigator.hardwareConcurrency ?? 4 : 4;
  return narrow || cores <= 2;
}

export const VantaHeroBackground: React.FC = () => {
  const { theme, reducedMotion } = useTheme();
  const hostRef = useRef<HTMLDivElement | null>(null);
  const effectRef = useRef<VantaEffectInstance | null>(null);
  const [fallback, setFallback] = useState(false);

  useEffect(() => {
    if (reducedMotion || isLowPowerOrMobile() || !canRunWebGL()) {
      setFallback(true);
      if (effectRef.current) {
        effectRef.current.destroy();
        effectRef.current = null;
      }
      return;
    }

    let cancelled = false;
    setFallback(false);

    (async () => {
      try {
        const THREE = await import('three');
        const vantaMod = await import('vanta/dist/vanta.net.min');
        const NET = vantaMod.default ?? (vantaMod as unknown as (opts: Record<string, unknown>) => VantaEffectInstance);
        if (cancelled || !hostRef.current) return;

        if (effectRef.current) {
          effectRef.current.destroy();
          effectRef.current = null;
        }

        const isDark = theme === 'dark';
        effectRef.current = NET({
          el: hostRef.current,
          THREE,
          mouseControls: true,
          touchControls: false,
          gyroControls: false,
          minHeight: 200.0,
          minWidth: 200.0,
          scale: 1.0,
          scaleMobile: 1.0,
          color: isDark ? 0x2dd4bf : 0x087f76,
          backgroundColor: isDark ? 0x080d14 : 0xf5f7fa,
          points: 9.0,
          maxDistance: 21.0,
          spacing: 18.0,
          showDots: true,
        });
      } catch {
        if (!cancelled) setFallback(true);
      }
    })();

    return () => {
      cancelled = true;
      if (effectRef.current) {
        effectRef.current.destroy();
        effectRef.current = null;
      }
    };
  }, [theme, reducedMotion]);

  return (
    <div
      aria-hidden="true"
      className={fallback ? 'tech-grid-bg' : undefined}
      style={{
        position: 'absolute',
        inset: 0,
        zIndex: 0,
        overflow: 'hidden',
        pointerEvents: 'none',
      }}
    >
      <div
        ref={hostRef}
        style={{
          position: 'absolute',
          inset: 0,
          opacity: fallback ? 0 : theme === 'dark' ? 0.42 : 0.28,
        }}
      />
      {/* Contrast-preserving radial vignette so hero copy stays crisp */}
      <div
        style={{
          position: 'absolute',
          inset: 0,
          background:
            theme === 'dark'
              ? 'radial-gradient(ellipse 85% 75% at 30% 45%, rgba(8, 13, 20, 0.78) 0%, rgba(8, 13, 20, 0.35) 65%, rgba(8, 13, 20, 0.88) 100%)'
              : 'radial-gradient(ellipse 85% 75% at 30% 45%, rgba(245, 247, 250, 0.86) 0%, rgba(245, 247, 250, 0.42) 65%, rgba(245, 247, 250, 0.92) 100%)',
        }}
      />
    </div>
  );
};

export default VantaHeroBackground;
