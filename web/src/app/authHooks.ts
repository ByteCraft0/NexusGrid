import { createContext, useContext } from 'react';

export interface AuthContextValue {
  loading: boolean;
  authenticated: boolean;
  expiresAt: string | null;
  bootstrap: (token: string) => Promise<void>;
  logout: () => Promise<void>;
  refreshSession: () => Promise<void>;
}

export const AuthContext = createContext<AuthContextValue | null>(null);

export function useAuth(): AuthContextValue {
  const ctx = useContext(AuthContext);
  if (!ctx) throw new Error('useAuth must be used within AuthProvider');
  return ctx;
}
