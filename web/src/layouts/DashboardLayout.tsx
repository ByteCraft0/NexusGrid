import React, { useEffect, useRef, useState } from 'react';
import { NavLink, Outlet, Link, useLocation } from 'react-router-dom';
import { LayoutGroup } from 'motion/react';
import { useQuery } from '@tanstack/react-query';
import {
  LayoutDashboard,
  Layers,
  Cpu,
  Network,
  Activity,
  Settings,
  Sun,
  Moon,
  PanelLeftClose,
  PanelLeftOpen,
  Menu,
  LogOut,
  Plus,
} from 'lucide-react';
import { api } from '../api/client';
import { useAuth } from '../app/authHooks';
import { useTheme } from '../app/themeHooks';
import { NexusGridLogo } from '../components/Logo';
import { Badge, Button } from '../components/UI';
import { BootstrapGate } from '../components/BootstrapGate';
import './DashboardLayout.css';

interface NavEntry {
  to: string;
  label: string;
  icon: React.ReactNode;
  observerBadge?: boolean;
}

const NAV_ITEMS: NavEntry[] = [
  { to: '/app', label: 'Overview', icon: <LayoutDashboard size={16} /> },
  { to: '/app/jobs', label: 'Jobs', icon: <Layers size={16} /> },
  { to: '/app/workers', label: 'Workers', icon: <Cpu size={16} />, observerBadge: true },
  { to: '/app/cluster', label: 'Cluster', icon: <Network size={16} />, observerBadge: true },
  { to: '/app/events', label: 'Events', icon: <Activity size={16} /> },
  { to: '/app/settings', label: 'Settings', icon: <Settings size={16} /> },
];

function formatBreadcrumb(pathname: string): string {
  if (pathname === '/app' || pathname === '/app/') return 'Overview';
  const seg = pathname.replace(/^\/app\/?/, '').split('/');
  if (seg[0] === 'jobs' && seg[1]) return `Jobs / ${seg[1]}`;
  const map: Record<string, string> = {
    jobs: 'Jobs & Workload Submission',
    workers: 'Workers (Observer View)',
    cluster: 'Cluster Topology',
    events: 'Events & Activity',
    settings: 'Settings',
  };
  return map[seg[0] ?? ''] ?? 'Overview';
}

export const DashboardLayout: React.FC = () => {
  const { loading, authenticated, logout } = useAuth();
  const { theme, toggleTheme, refreshIntervalMs } = useTheme();
  const location = useLocation();
  const [collapsed, setCollapsed] = useState(false);
  const [mobileOpen, setMobileOpen] = useState(false);
  const menuBtnRef = useRef<HTMLButtonElement | null>(null);
  const sidebarRef = useRef<HTMLElement | null>(null);

  useEffect(() => {
    if (!mobileOpen) return;
    const firstLink = sidebarRef.current?.querySelector<HTMLElement>('a, button');
    firstLink?.focus();
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setMobileOpen(false);
        menuBtnRef.current?.focus();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [mobileOpen]);

  const infoQuery = useQuery({
    queryKey: ['controller-info'],
    queryFn: ({ signal }) => api.getControllerInfo(signal),
    enabled: authenticated,
    refetchInterval: () => (document.visibilityState === 'visible' ? refreshIntervalMs : false),
    retry: 1,
  });

  if (loading) {
    return (
      <div style={{ minHeight: '100vh', display: 'grid', placeItems: 'center', color: 'var(--text-muted)' }}>
        <span className="font-mono">Checking gateway session...</span>
      </div>
    );
  }

  if (!authenticated) {
    return <BootstrapGate />;
  }

  const info = infoQuery.data;
  const connected = infoQuery.isSuccess && info?.available;

  return (
    <div className="dash-shell">
      <div
        className={`mobile-backdrop ${mobileOpen ? 'open' : ''}`}
        aria-hidden="true"
        onClick={() => {
          setMobileOpen(false);
          menuBtnRef.current?.focus();
        }}
      />

      <aside
        ref={sidebarRef}
        aria-label="Sidebar"
        className={`dash-sidebar ${collapsed ? 'collapsed' : ''} ${mobileOpen ? 'mobile-open' : ''}`}
      >
        <div>
          <div
            style={{
              height: '56px',
              padding: '0 14px',
              borderBottom: '1px solid var(--border-primary)',
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
            }}
          >
            <Link to="/" aria-label="NexusGrid Landing Page">
              <NexusGridLogo compact={collapsed} />
            </Link>
            <button
              onClick={() => setCollapsed((c) => !c)}
              aria-label={collapsed ? 'Expand sidebar' : 'Collapse sidebar'}
              style={{
                background: 'none',
                border: 'none',
                color: 'var(--text-muted)',
                cursor: 'pointer',
                padding: '4px',
              }}
            >
              {collapsed ? <PanelLeftOpen size={16} /> : <PanelLeftClose size={16} />}
            </button>
          </div>

          <nav aria-label="Dashboard navigation" style={{ padding: '12px 10px', display: 'flex', flexDirection: 'column', gap: '4px' }}>
            {NAV_ITEMS.map((item) => (
              <NavLink
                key={item.to}
                to={item.to}
                end={item.to === '/app'}
                onClick={() => setMobileOpen(false)}
                className={({ isActive }) => `dash-nav-item ${isActive ? 'active' : ''}`}
              >
                <span style={{ display: 'inline-flex', alignItems: 'center', gap: '10px' }}>
                  {item.icon}
                  {!collapsed && <span>{item.label}</span>}
                </span>
                {!collapsed && item.observerBadge && (
                  <span
                    className="font-mono"
                    style={{
                      fontSize: '10px',
                      color: 'var(--accent-secondary)',
                      letterSpacing: '0.04em',
                    }}
                  >
                    OP
                  </span>
                )}
              </NavLink>
            ))}
          </nav>
        </div>

        <div
          style={{
            padding: '14px',
            borderTop: '1px solid var(--border-primary)',
            display: 'flex',
            flexDirection: 'column',
            gap: '6px',
          }}
        >
          {!collapsed ? (
            <>
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
                <span className="font-mono" style={{ fontSize: '10px', color: 'var(--text-muted)' }}>
                  IDENTITY
                </span>
                <span className="font-mono" style={{ fontSize: '10px', color: 'var(--accent-primary)', textTransform: 'uppercase' }}>
                  {info?.securityMode ?? '—'}
                </span>
              </div>
              <div className="font-mono" style={{ fontSize: '12px', fontWeight: 500, wordBreak: 'break-all' }}>
                {info?.callerPrincipal ?? 'unverified'}
              </div>
              {info?.hasObserverIdentity && (
                <div className="font-mono" style={{ fontSize: '11px', color: 'var(--accent-secondary)' }}>
                  + Observer Read-Only
                </div>
              )}
              <Button size="sm" variant="ghost" onClick={() => void logout()} style={{ justifyContent: 'flex-start', paddingLeft: 0 }}>
                <LogOut size={13} /> Sign out
              </Button>
            </>
          ) : (
            <Button size="sm" variant="ghost" onClick={() => void logout()} aria-label="Sign out">
              <LogOut size={15} />
            </Button>
          )}
        </div>
      </aside>

      <div className="dash-main">
        <header className="dash-topbar">
          <div style={{ display: 'flex', alignItems: 'center', gap: '10px', minWidth: 0 }}>
            <Button
              ref={menuBtnRef}
              variant="ghost"
              size="sm"
              className="mobile-menu-btn"
              onClick={() => setMobileOpen((v) => !v)}
              aria-label="Open navigation menu"
              aria-expanded={mobileOpen}
            >
              <Menu size={18} />
            </Button>
            <div className="font-mono" style={{ fontSize: '12px', color: 'var(--text-muted)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
              NexusGrid / <span style={{ color: 'var(--text-primary)' }}>{formatBreadcrumb(location.pathname)}</span>
            </div>
          </div>

          <div style={{ display: 'flex', alignItems: 'center', gap: '8px', flexShrink: 0 }}>
            <span className="dash-hide-mobile">
              <Badge tone={connected ? 'success' : 'error'} dot>
                {connected ? `CONNECTED · ${info?.controllerEndpoint ?? 'ctrl'}` : 'DISCONNECTED'}
              </Badge>
            </span>
            <Button
              size="sm"
              variant="secondary"
              onClick={(e) => toggleTheme({ x: e.clientX, y: e.clientY })}
              aria-label={`Switch to ${theme === 'dark' ? 'light' : 'dark'} theme`}
            >
              {theme === 'dark' ? <Sun size={14} /> : <Moon size={14} />}
            </Button>
            <Link to="/app/jobs">
              <Button size="sm" variant="primary">
                <Plus size={14} /> Submit Job
              </Button>
            </Link>
          </div>
        </header>

        <main className="dash-content">
          <LayoutGroup>
            <Outlet context={{ controllerInfo: info, controllerConnected: connected }} />
          </LayoutGroup>
        </main>
      </div>
    </div>
  );
};
