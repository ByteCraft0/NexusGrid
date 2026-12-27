import React from 'react';
import { BrowserRouter, Navigate, Route, Routes } from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { LayoutGroup } from 'motion/react';
import { ThemeProvider } from './ThemeContext';
import { AuthProvider } from './AuthContext';
import { NavigationLoadingProvider } from './NavigationLoadingContext';
import { ToastProvider } from '../components/Overlay';
import { DashboardLayout } from '../layouts/DashboardLayout';
import { LandingPage } from '../pages/LandingPage';
import { NotFoundPage } from '../pages/NotFoundPage';

const OverviewPage = React.lazy(() =>
  import('../pages/OverviewPage').then((m) => ({ default: m.OverviewPage })),
);
const JobsPage = React.lazy(() =>
  import('../pages/JobsPage').then((m) => ({ default: m.JobsPage })),
);
const JobDetailsPage = React.lazy(() =>
  import('../pages/JobDetailsPage').then((m) => ({ default: m.JobDetailsPage })),
);
const WorkersPage = React.lazy(() =>
  import('../pages/WorkersPage').then((m) => ({ default: m.WorkersPage })),
);
const TopologyPage = React.lazy(() =>
  import('../pages/TopologyPage').then((m) => ({ default: m.TopologyPage })),
);
const EventsPage = React.lazy(() =>
  import('../pages/EventsPage').then((m) => ({ default: m.EventsPage })),
);
const SettingsPage = React.lazy(() =>
  import('../pages/SettingsPage').then((m) => ({ default: m.SettingsPage })),
);

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      retry: 2,
      retryDelay: (attempt) => Math.min(1000 * 2 ** attempt, 8000),
      staleTime: 1500,
      refetchOnWindowFocus: false,
    },
  },
});

class AppErrorBoundary extends React.Component<
  { children: React.ReactNode },
  { hasError: boolean; message: string }
> {
  constructor(props: { children: React.ReactNode }) {
    super(props);
    this.state = { hasError: false, message: '' };
  }

  static getDerivedStateFromError(error: Error) {
    return { hasError: true, message: error.message };
  }

  render() {
    if (this.state.hasError) {
      return (
        <div style={{ padding: '40px', maxWidth: '520px', margin: '0 auto' }}>
          <h1 className="font-display">Unexpected UI Error</h1>
          <p style={{ color: 'var(--text-muted)' }}>{this.state.message}</p>
          <button onClick={() => window.location.reload()}>Reload Dashboard</button>
        </div>
      );
    }
    return this.props.children;
  }
}

export const App: React.FC = () => (
  <AppErrorBoundary>
    <QueryClientProvider client={queryClient}>
      <ThemeProvider>
        <AuthProvider>
          <NavigationLoadingProvider>
            <BrowserRouter>
              <ToastProvider>
                <LayoutGroup>
                  <Routes>
                    <Route path="/" element={<LandingPage />} />
                    <Route path="/app" element={<DashboardLayout />}>
                      <Route index element={<OverviewPage />} />
                      <Route path="jobs" element={<JobsPage />} />
                      <Route path="jobs/:jobId" element={<JobDetailsPage />} />
                      <Route path="workers" element={<WorkersPage />} />
                      <Route path="cluster" element={<TopologyPage />} />
                      <Route path="events" element={<EventsPage />} />
                      <Route path="settings" element={<SettingsPage />} />
                    </Route>
                    <Route path="/dashboard" element={<Navigate to="/app" replace />} />
                    <Route path="*" element={<NotFoundPage />} />
                  </Routes>
                </LayoutGroup>
              </ToastProvider>
            </BrowserRouter>
          </NavigationLoadingProvider>
        </AuthProvider>
      </ThemeProvider>
    </QueryClientProvider>
  </AppErrorBoundary>
);
