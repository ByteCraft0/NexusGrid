import { createContext, useContext } from 'react';

export interface ToastItem {
  id: number;
  title: string;
  detail?: string;
  tone?: 'info' | 'success' | 'error' | 'warning';
}

export const ToastContext = createContext<{ pushToast: (t: Omit<ToastItem, 'id'>) => void } | null>(null);

export function useToast() {
  const ctx = useContext(ToastContext);
  if (!ctx) throw new Error('useToast must be used within ToastProvider');
  return ctx;
}
