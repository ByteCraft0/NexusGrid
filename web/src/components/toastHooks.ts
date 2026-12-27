import { createContext, useContext } from 'react';

export interface ToastItem {
  id: number;
  title: string;
  detail?: string;
  tone?: 'info' | 'success' | 'error' | 'warning';
  linkTo?: string;
  eventKey?: string;
  timestamp?: number;
}

export interface ToastContextValue {
  pushToast: (t: Omit<ToastItem, 'id' | 'timestamp'>) => void;
  history: ToastItem[];
  unreadCount: number;
  markAllRead: () => void;
  clearHistory: () => void;
}

export const ToastContext = createContext<ToastContextValue | null>(null);

export function useToast(): ToastContextValue {
  const ctx = useContext(ToastContext);
  if (!ctx) throw new Error('useToast must be used within ToastProvider');
  return ctx;
}
