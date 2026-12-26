import React, { useCallback, useEffect, useState } from 'react';
import { ThemeContext, type ThemeMode } from './themeHooks';

const STORAGE_THEME = 'nexusgrid_theme';
const STORAGE_REDUCED = 'nexusgrid_reduced_motion';
const STORAGE_REFRESH = 'nexusgrid_refresh_ms';

export function ThemeProvider({ children }: { children: React.ReactNode }) {
  const [theme, setThemeState] = useState<ThemeMode>(() => {
    const saved = localStorage.getItem(STORAGE_THEME);
    return saved === 'light' ? 'light' : 'dark';
  });

  const [reducedMotion, setReducedMotionState] = useState<boolean>(() => {
    const saved = localStorage.getItem(STORAGE_REDUCED);
    if (saved === 'true') return true;
    if (saved === 'false') return false;
    return typeof window !== 'undefined' &&
      window.matchMedia?.('(prefers-reduced-motion: reduce)').matches;
  });

  const [refreshIntervalMs, setRefreshIntervalMsState] = useState<number>(() => {
    const raw = Number(localStorage.getItem(STORAGE_REFRESH));
    if (Number.isFinite(raw) && raw >= 2000 && raw <= 60000) return raw;
    return 5000;
  });

  const [wipe, setWipe] = useState<{ color: string; x: string; y: string; key: number } | null>(null);

  useEffect(() => {
    document.documentElement.setAttribute('data-theme', theme);
    localStorage.setItem(STORAGE_THEME, theme);
  }, [theme]);

  useEffect(() => {
    document.documentElement.setAttribute('data-reduced-motion', String(reducedMotion));
    localStorage.setItem(STORAGE_REDUCED, String(reducedMotion));
  }, [reducedMotion]);

  const setTheme = useCallback((mode: ThemeMode) => {
    setThemeState(mode);
  }, []);

  const toggleTheme = useCallback(
    (origin?: { x: number; y: number }) => {
      const next: ThemeMode = theme === 'dark' ? 'light' : 'dark';
      if (!reducedMotion) {
        const x = origin ? `${Math.round((origin.x / window.innerWidth) * 100)}%` : '92%';
        const y = origin ? `${Math.round((origin.y / window.innerHeight) * 100)}%` : '4%';
        setWipe({
          color: next === 'dark' ? '#090D11' : '#F6F5F1',
          x,
          y,
          key: Date.now(),
        });
        window.setTimeout(() => setWipe(null), 380);
      }
      setThemeState(next);
    },
    [theme, reducedMotion],
  );

  const setReducedMotion = useCallback((val: boolean) => {
    setReducedMotionState(val);
  }, []);

  const setRefreshIntervalMs = useCallback((ms: number) => {
    const clamped = Math.max(2000, Math.min(60000, ms));
    setRefreshIntervalMsState(clamped);
    localStorage.setItem(STORAGE_REFRESH, String(clamped));
  }, []);

  return (
    <ThemeContext.Provider
      value={{
        theme,
        toggleTheme,
        setTheme,
        reducedMotion,
        setReducedMotion,
        refreshIntervalMs,
        setRefreshIntervalMs,
      }}
    >
      {children}
      {wipe && (
        <div
          key={wipe.key}
          className="ink-wipe-layer"
          style={
            {
              '--wipe-color': wipe.color,
              '--wipe-x': wipe.x,
              '--wipe-y': wipe.y,
            } as React.CSSProperties
          }
          aria-hidden="true"
        />
      )}
    </ThemeContext.Provider>
  );
}
