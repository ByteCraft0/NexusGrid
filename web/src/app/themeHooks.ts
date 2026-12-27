import { createContext, useContext } from 'react';

export type ThemeMode = 'dark' | 'light';
export type MotionIntensity = 'reduced' | 'subtle' | 'standard' | 'expressive';

export interface ThemeContextValue {
  theme: ThemeMode;
  toggleTheme: (origin?: { x: number; y: number }) => void;
  setTheme: (mode: ThemeMode) => void;
  reducedMotion: boolean;
  setReducedMotion: (val: boolean) => void;
  motionIntensity: MotionIntensity;
  effectiveMotionIntensity: MotionIntensity;
  setMotionIntensity: (intensity: MotionIntensity) => void;
  soundEnabled: boolean;
  setSoundEnabled: (val: boolean) => void;
  refreshIntervalMs: number;
  setRefreshIntervalMs: (ms: number) => void;
}

export const ThemeContext = createContext<ThemeContextValue | null>(null);

export function useTheme(): ThemeContextValue {
  const ctx = useContext(ThemeContext);
  if (!ctx) throw new Error('useTheme must be used within ThemeProvider');
  return ctx;
}
