import React, { useCallback, useEffect, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { api, clearCsrfToken, setCsrfToken } from '../api/client';
import { AuthContext } from './authHooks';

export function AuthProvider({ children }: { children: React.ReactNode }) {
  const queryClient = useQueryClient();
  const [loading, setLoading] = useState(true);
  const [authenticated, setAuthenticated] = useState(false);
  const [expiresAt, setExpiresAt] = useState<string | null>(null);

  const refreshSession = useCallback(async () => {
    try {
      const status = await api.getSessionStatus();
      if (status.authenticated && status.csrfToken) {
        setCsrfToken(status.csrfToken);
        setAuthenticated(true);
        setExpiresAt(status.expiresAt ?? null);
      } else {
        clearCsrfToken();
        setAuthenticated(false);
        setExpiresAt(null);
        queryClient.clear();
      }
    } catch {
      clearCsrfToken();
      setAuthenticated(false);
      setExpiresAt(null);
    } finally {
      setLoading(false);
    }
  }, [queryClient]);

  useEffect(() => {
    void refreshSession();
  }, [refreshSession]);

  const bootstrap = useCallback(
    async (token: string) => {
      const res = await api.bootstrapSession(token.trim());
      if (res.authenticated && res.csrfToken) {
        setCsrfToken(res.csrfToken);
        setAuthenticated(true);
        setExpiresAt(res.expiresAt ?? null);
        queryClient.clear();
      }
    },
    [queryClient],
  );

  const logout = useCallback(async () => {
    try {
      await api.logout();
    } finally {
      clearCsrfToken();
      setAuthenticated(false);
      setExpiresAt(null);
      queryClient.clear();
    }
  }, [queryClient]);

  return (
    <AuthContext.Provider
      value={{
        loading,
        authenticated,
        expiresAt,
        bootstrap,
        logout,
        refreshSession,
      }}
    >
      {children}
    </AuthContext.Provider>
  );
}
