import React, { useCallback, useEffect, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { api, clearCsrfToken, onUnauthorized, setCsrfToken } from '../api/client';
import { AuthContext } from './authHooks';

export function AuthProvider({ children }: { children: React.ReactNode }) {
  const queryClient = useQueryClient();
  const [loading, setLoading] = useState(true);
  const [authenticated, setAuthenticated] = useState(false);
  const [expiresAt, setExpiresAt] = useState<string | null>(null);

  const invalidateLocalAuth = useCallback(() => {
    clearCsrfToken();
    setAuthenticated(false);
    setExpiresAt(null);
    queryClient.clear();
  }, [queryClient]);

  const refreshSession = useCallback(async () => {
    try {
      const status = await api.getSessionStatus();
      if (status.authenticated && status.csrfToken) {
        setCsrfToken(status.csrfToken);
        setAuthenticated(true);
        setExpiresAt(status.expiresAt ?? null);
      } else {
        invalidateLocalAuth();
      }
    } catch {
      clearCsrfToken();
      setAuthenticated(false);
      setExpiresAt(null);
    } finally {
      setLoading(false);
    }
  }, [invalidateLocalAuth]);

  useEffect(() => {
    onUnauthorized(invalidateLocalAuth);
    return () => onUnauthorized(null);
  }, [invalidateLocalAuth]);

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
