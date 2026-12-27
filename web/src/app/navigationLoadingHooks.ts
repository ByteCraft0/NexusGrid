import { createContext, useContext, useEffect } from 'react';

export interface NavigationLoadingContextValue {
  /** True only when a route lazy-load or initial route data load exceeds the silent threshold. */
  isPending: boolean;
  /** Contextual label for the currently pending operation, if any. */
  pendingLabel: string | null;
  /** Register a pending operation; returns a disposer function. */
  startPending: (token: string, label?: string) => () => void;
}

export const NavigationLoadingContext = createContext<NavigationLoadingContextValue>({
  isPending: false,
  pendingLabel: null,
  startPending: () => () => {},
});

export function getRouteLoadingLabel(pathname: string): string {
  if (pathname === '/app' || pathname === '/app/') return 'Opening Overview';
  const seg = pathname.replace(/^\/app\/?/, '').split('/');
  if (seg[0] === 'jobs' && seg[1]) return 'Retrieving execution details';
  switch (seg[0]) {
    case 'jobs':
      return 'Opening Jobs';
    case 'workers':
      return 'Loading workers';
    case 'cluster':
      return 'Loading cluster topology';
    case 'events':
      return 'Loading event stream';
    case 'settings':
      return 'Loading settings';
    default:
      return 'Connecting to controller';
  }
}

export function useNavigationLoading(): NavigationLoadingContextValue {
  return useContext(NavigationLoadingContext);
}

/**
 * Hook that reports an initial loading state (e.g. `query.isLoading`) to the
 * topbar scanning indicator, without ever triggering during background polling.
 */
export function useReportRouteLoading(active: boolean, token: string, label: string): void {
  const { startPending } = useNavigationLoading();
  useEffect(() => {
    if (!active) return;
    return startPending(token, label);
  }, [active, token, label, startPending]);
}
