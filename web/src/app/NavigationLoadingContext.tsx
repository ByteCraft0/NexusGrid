import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { NavigationLoadingContext } from './navigationLoadingHooks';

const SILENT_THRESHOLD_MS = 150;

/**
 * Tracks active lazy-route or initial route data pending states.
 * Never shows a progress indicator for fast (<150ms) cached routes or background polling.
 */
export const NavigationLoadingProvider: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const activeTokensRef = useRef<Map<string, string>>(new Map());
  const timerRef = useRef<number | null>(null);
  const [isPending, setIsPending] = useState(false);
  const [pendingLabel, setPendingLabel] = useState<string | null>(null);

  const clearTimer = () => {
    if (timerRef.current !== null) {
      window.clearTimeout(timerRef.current);
      timerRef.current = null;
    }
  };

  useEffect(() => () => clearTimer(), []);

  const startPending = useCallback((token: string, label?: string) => {
    activeTokensRef.current.set(token, label ?? 'Loading');
    if (timerRef.current === null) {
      timerRef.current = window.setTimeout(() => {
        timerRef.current = null;
        if (activeTokensRef.current.size > 0) {
          const latest = Array.from(activeTokensRef.current.values()).pop() ?? null;
          setPendingLabel(latest);
          setIsPending(true);
        }
      }, SILENT_THRESHOLD_MS);
    }

    return () => {
      activeTokensRef.current.delete(token);
      if (activeTokensRef.current.size === 0) {
        clearTimer();
        setIsPending(false);
        setPendingLabel(null);
      } else {
        const latest = Array.from(activeTokensRef.current.values()).pop() ?? null;
        setPendingLabel(latest);
      }
    };
  }, []);

  const value = useMemo(
    () => ({ isPending, pendingLabel, startPending }),
    [isPending, pendingLabel, startPending],
  );

  return (
    <NavigationLoadingContext.Provider value={value}>
      {children}
    </NavigationLoadingContext.Provider>
  );
};
