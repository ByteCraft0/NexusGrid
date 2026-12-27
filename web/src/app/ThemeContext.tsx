import React, { useCallback, useEffect, useState } from 'react';
import { ThemeContext, type MotionIntensity, type ThemeMode } from './themeHooks';

const STORAGE_THEME = 'nexusgrid_theme';
const STORAGE_REDUCED = 'nexusgrid_reduced_motion';
const STORAGE_INTENSITY = 'nexusgrid_motion_intensity';
const STORAGE_SOUND = 'nexusgrid_sound_enabled';
const STORAGE_REFRESH = 'nexusgrid_refresh_ms';

const VALID_INTENSITIES: MotionIntensity[] = ['reduced', 'subtle', 'standard', 'expressive'];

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

  const [motionIntensity, setMotionIntensityState] = useState<MotionIntensity>(() => {
    const saved = localStorage.getItem(STORAGE_INTENSITY) as MotionIntensity | null;
    if (saved && VALID_INTENSITIES.includes(saved)) return saved;
    return 'standard';
  });

  const [soundEnabled, setSoundEnabledState] = useState<boolean>(() => {
    return localStorage.getItem(STORAGE_SOUND) === 'true';
  });

  const [refreshIntervalMs, setRefreshIntervalMsState] = useState<number>(() => {
    const raw = Number(localStorage.getItem(STORAGE_REFRESH));
    if (Number.isFinite(raw) && raw >= 2000 && raw <= 60000) return raw;
    return 5000;
  });

  const [wipe, setWipe] = useState<{ color: string; x: string; y: string; key: number } | null>(null);

  // Reduced motion always takes priority over expressive intensity settings.
  const effectiveMotionIntensity: MotionIntensity = reducedMotion ? 'reduced' : motionIntensity;

  useEffect(() => {
    document.documentElement.setAttribute('data-theme', theme);
    localStorage.setItem(STORAGE_THEME, theme);
  }, [theme]);

  useEffect(() => {
    document.documentElement.setAttribute('data-reduced-motion', String(reducedMotion));
    localStorage.setItem(STORAGE_REDUCED, String(reducedMotion));
  }, [reducedMotion]);

  useEffect(() => {
    document.documentElement.setAttribute('data-motion-intensity', effectiveMotionIntensity);
    localStorage.setItem(STORAGE_INTENSITY, motionIntensity);
  }, [effectiveMotionIntensity, motionIntensity]);

  useEffect(() => {
    localStorage.setItem(STORAGE_SOUND, String(soundEnabled));
  }, [soundEnabled]);

  const setTheme = useCallback((mode: ThemeMode) => {
    setThemeState(mode);
  }, []);

  const toggleTheme = useCallback(
    (origin?: { x: number; y: number }) => {
      const next: ThemeMode = theme === 'dark' ? 'light' : 'dark';
      if (!reducedMotion && effectiveMotionIntensity !== 'reduced') {
        const x = origin ? `${Math.round((origin.x / window.innerWidth) * 100)}%` : '92%';
        const y = origin ? `${Math.round((origin.y / window.innerHeight) * 100)}%` : '4%';
        setWipe({
          color: next === 'dark' ? '#080D14' : '#F5F7FA',
          x,
          y,
          key: Date.now(),
        });
        window.setTimeout(() => setWipe(null), 380);
      }
      setThemeState(next);
    },
    [theme, reducedMotion, effectiveMotionIntensity],
  );

  const setReducedMotion = useCallback((val: boolean) => {
    setReducedMotionState(val);
  }, []);

  const setMotionIntensity = useCallback((intensity: MotionIntensity) => {
    setMotionIntensityState(intensity);
  }, []);

  const setSoundEnabled = useCallback((val: boolean) => {
    setSoundEnabledState(val);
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
        motionIntensity,
        effectiveMotionIntensity,
        setMotionIntensity,
        soundEnabled,
        setSoundEnabled,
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
