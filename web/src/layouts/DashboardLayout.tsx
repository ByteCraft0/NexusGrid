import React, { Suspense, useCallback, useEffect, useRef, useState } from 'react';
import { NavLink, Link, useLocation, useOutlet } from 'react-router-dom';
import { AnimatePresence, LayoutGroup, motion, useIsPresent } from 'motion/react';
import { useQuery } from '@tanstack/react-query';
import gsap from 'gsap';
import { useGSAP } from '@gsap/react';
import {
  Home,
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
  Plus,
  Search,
  Maximize2,
  Minimize2,
} from 'lucide-react';
import { api } from '../api/client';
import { useAuth } from '../app/authHooks';
import { useTheme } from '../app/themeHooks';
import { getRouteLoadingLabel, useNavigationLoading } from '../app/navigationLoadingHooks';
import { NexusGridLogo } from '../components/Logo';
import { NexusGridLoader } from '../components/NexusGridLoader';
import { Button, StatusIndicator } from '../components/UI';
import { ActionControl } from '../components/controls/ControlSystem';
import { BootstrapGate } from '../components/BootstrapGate';
import { DashboardBackground } from '../components/backgrounds/DashboardBackground';
import { resolveSceneForPath } from '../components/backgrounds/bgTypes';
import { SessionIndicator } from '../components/SessionIndicator';
import { CommandPalette } from '../components/CommandPalette';
import { AnimatedBreadcrumbs } from '../components/AnimatedBreadcrumbs';
import { NotificationCenter } from '../components/NotificationCenter';
import { LiveExecutionCapsule } from '../components/LiveExecutionCapsule';
import { playUiSound } from '../utils/soundEffects';
import './DashboardLayout.css';

gsap.registerPlugin(useGSAP);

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

const STORAGE_SIDEBAR_COLLAPSED = 'nexusgrid_sidebar_collapsed';

const DelayedRouteFallback: React.FC<{ label: string }> = ({ label }) => {
  const { startPending } = useNavigationLoading();
  const [visible, setVisible] = useState(false);

  useEffect(() => {
    const stop = startPending('route-chunk', label);
    const id = window.setTimeout(() => setVisible(true), 150);
    return () => {
      window.clearTimeout(id);
      stop();
    };
  }, [label, startPending]);

  if (!visible) return null;

  return (
    <div style={{ minHeight: '320px', display: 'grid', placeItems: 'center' }}>
      <NexusGridLoader label={label} />
    </div>
  );
};

const RouteTransitionStage: React.FC<{
  routeKey: string;
  reducedMotion: boolean;
  children: React.ReactNode;
}> = ({ routeKey, reducedMotion, children }) => {
  const isPresent = useIsPresent();
  const stageRef = useRef<HTMLDivElement | null>(null);

  // Inner section stagger via GSAP ONLY on mount; Motion owns outer stage opacity/scale/y/clipPath.
  useGSAP(
    () => {
      if (reducedMotion || !stageRef.current) return;
      const heading = stageRef.current.querySelector<HTMLElement>('.dash-hero-title');
      if (heading) {
        gsap.fromTo(
          heading,
          { opacity: 0, x: -10 },
          { opacity: 1, x: 0, duration: 0.28, ease: 'power3.out', clearProps: 'transform,opacity' },
        );
      }
      const sections = stageRef.current.querySelectorAll<HTMLElement>('[data-route-section]');
      if (sections.length > 0) {
        gsap.fromTo(
          sections,
          { opacity: 0, y: 12 },
          {
            opacity: 1,
            y: 0,
            duration: 0.26,
            stagger: 0.038,
            ease: 'power2.out',
            clearProps: 'transform,opacity',
          },
        );
      }
    },
    { scope: stageRef, dependencies: [routeKey, reducedMotion] },
  );

  // Preserve working focus if focus fell to document.body during outgoing unmount.
  useEffect(() => {
    if (!isPresent || !stageRef.current) return;
    if (document.activeElement === document.body) {
      stageRef.current.focus({ preventScroll: true });
    }
  }, [isPresent, routeKey]);

  return (
    <motion.div
      ref={stageRef}
      tabIndex={-1}
      data-testid="route-transition-stage"
      data-route-key={routeKey}
      data-present={isPresent ? 'true' : 'false'}
      aria-hidden={!isPresent || undefined}
      className="dash-route-stage"
      style={{
        pointerEvents: isPresent ? 'auto' : 'none',
        outline: 'none',
      }}
      initial={
        reducedMotion
          ? false
          : { opacity: 0, y: 14, scale: 0.994, clipPath: 'inset(0 0 14px 0)' }
      }
      animate={{
        opacity: 1,
        y: 0,
        scale: 1,
        clipPath: 'inset(0 0 0px 0)',
        transition: reducedMotion
          ? { duration: 0 }
          : { duration: 0.3, ease: [0.22, 1, 0.36, 1] },
      }}
      exit={
        reducedMotion
          ? { opacity: 0, transition: { duration: 0 } }
          : {
              opacity: 0,
              y: -8,
              scale: 0.992,
              clipPath: 'inset(10px 0 0 0)',
              transition: { duration: 0.18, ease: [0.4, 0, 1, 1] },
            }
      }
    >
      {children}
    </motion.div>
  );
};

export const DashboardLayout: React.FC = () => {
  const { loading, authenticated, logout } = useAuth();
  const { theme, toggleTheme, reducedMotion, soundEnabled, refreshIntervalMs } = useTheme();
  const { isPending: navPending, pendingLabel } = useNavigationLoading();
  const location = useLocation();
  const [collapsed, setCollapsed] = useState<boolean>(() => {
    try {
      return localStorage.getItem(STORAGE_SIDEBAR_COLLAPSED) === 'true';
    } catch {
      return false;
    }
  });
  const [mobileOpen, setMobileOpen] = useState(false);
  const [paletteOpen, setPaletteOpen] = useState(false);
  const [focusMode, setFocusMode] = useState(false);
  const menuBtnRef = useRef<HTMLButtonElement | null>(null);
  const sidebarRef = useRef<HTMLElement | null>(null);
  const spotlightRafRef = useRef<number | null>(null);
  const prevPathRef = useRef<string>(location.pathname);

  useEffect(() => {
    try {
      localStorage.setItem(STORAGE_SIDEBAR_COLLAPSED, String(collapsed));
    } catch {
      // ignore storage errors
    }
  }, [collapsed]);

  useEffect(() => {
    if (prevPathRef.current !== location.pathname) {
      prevPathRef.current = location.pathname;
      if (soundEnabled) {
        playUiSound('route', true);
      }
    }
  }, [location.pathname, soundEnabled]);

  useEffect(() => {
    return () => {
      if (spotlightRafRef.current !== null) {
        window.cancelAnimationFrame(spotlightRafRef.current);
      }
    };
  }, []);

  const handleSidebarPointerMove = useCallback(
    (e: React.PointerEvent<HTMLElement>) => {
      if (reducedMotion || e.pointerType === 'touch') return;
      const el = sidebarRef.current;
      if (!el) return;
      const clientX = e.clientX;
      const clientY = e.clientY;
      if (spotlightRafRef.current !== null) return;
      spotlightRafRef.current = window.requestAnimationFrame(() => {
        spotlightRafRef.current = null;
        const rect = el.getBoundingClientRect();
        el.style.setProperty('--sb-mx', `${Math.round(clientX - rect.left)}px`);
        el.style.setProperty('--sb-my', `${Math.round(clientY - rect.top)}px`);
      });
    },
    [reducedMotion],
  );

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

  const info = infoQuery.data;
  const connected = infoQuery.isSuccess && info?.available;
  const outlet = useOutlet({ controllerInfo: info, controllerConnected: connected });

  if (loading) {
    return (
      <div style={{ minHeight: '100vh', display: 'grid', placeItems: 'center' }}>
        <NexusGridLoader label="Checking gateway session" />
      </div>
    );
  }

  if (!authenticated) {
    return <BootstrapGate />;
  }

  const activeScene = resolveSceneForPath(location.pathname);
  const sidebarOffsetPx = focusMode ? 0 : collapsed ? 86 : 258;

  return (
    <div className={`dash-shell ${focusMode ? 'focus-mode' : ''}`}>
      <DashboardBackground sceneId={activeScene} />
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
        onPointerMove={handleSidebarPointerMove}
        className={`dash-sidebar ${collapsed ? 'collapsed' : ''} ${mobileOpen ? 'mobile-open' : ''}`}
      >
        <div style={{ position: 'relative', zIndex: 1 }}>
          <div
            style={{
              height: '58px',
              padding: collapsed ? '0 10px' : '0 14px',
              borderBottom: '1px solid var(--border-subtle)',
              display: 'flex',
              alignItems: 'center',
              justifyContent: collapsed ? 'center' : 'space-between',
              gap: '6px',
            }}
          >
            <Link to="/" aria-label="NexusGrid Landing Page">
              <NexusGridLogo compact={collapsed} />
            </Link>
            {!collapsed && (
              <button
                onClick={() => setCollapsed((c) => !c)}
                aria-label="Collapse sidebar"
                style={{
                  background: 'none',
                  border: 'none',
                  color: 'var(--text-muted)',
                  cursor: 'pointer',
                  padding: '6px',
                  borderRadius: 'var(--radius-full)',
                  display: 'inline-flex',
                  alignItems: 'center',
                }}
              >
                <PanelLeftClose size={16} />
              </button>
            )}
          </div>

          {collapsed && (
            <div style={{ display: 'flex', justifyContent: 'center', paddingTop: '10px' }}>
              <button
                onClick={() => setCollapsed(false)}
                aria-label="Expand sidebar"
                style={{
                  background: 'none',
                  border: '1px solid var(--border-subtle)',
                  color: 'var(--text-muted)',
                  cursor: 'pointer',
                  padding: '6px',
                  borderRadius: 'var(--radius-full)',
                  display: 'inline-flex',
                  alignItems: 'center',
                }}
              >
                <PanelLeftOpen size={15} />
              </button>
            </div>
          )}

          {/* Spotlight Command Palette Trigger (clickable, no global keyboard shortcut) */}
          <div style={{ padding: collapsed ? '10px 10px 2px' : '12px 12px 2px' }}>
            <button
              type="button"
              onClick={() => {
                setMobileOpen(false);
                setPaletteOpen(true);
              }}
              aria-label={collapsed ? 'Search commands' : undefined}
              data-testid="command-palette-trigger"
              style={{
                width: '100%',
                display: 'flex',
                alignItems: 'center',
                justifyContent: collapsed ? 'center' : 'flex-start',
                gap: '8px',
                padding: collapsed ? '9px' : '8px 12px',
                borderRadius: '9999px',
                border: '1px solid var(--border-primary)',
                backgroundColor: 'color-mix(in srgb, var(--bg-sunken) 75%, transparent)',
                color: 'var(--text-muted)',
                fontSize: '12.5px',
                cursor: 'pointer',
                transition: 'border-color 150ms ease, color 150ms ease',
              }}
            >
              <Search size={14} color="var(--accent-primary)" />
              {!collapsed && <span>Search commands…</span>}
            </button>
          </div>

          <nav
            aria-label="Dashboard navigation"
            style={{ padding: '14px 10px', display: 'flex', flexDirection: 'column', gap: '4px' }}
          >
            <Link
              to="/"
              aria-label="Home"
              onClick={() => setMobileOpen(false)}
              className="dash-nav-item"
            >
              <span className="dash-nav-item-content">
                <span className="dash-nav-icon">
                  <Home size={16} />
                </span>
                {!collapsed && <span>Home</span>}
              </span>
              {collapsed && <span className="dash-nav-tooltip">Home</span>}
            </Link>
            <LayoutGroup id="sidebar-nav">
              {NAV_ITEMS.map((item) => (
                <NavLink
                  key={item.to}
                  to={item.to}
                  end={item.to === '/app'}
                  onClick={() => setMobileOpen(false)}
                  className={({ isActive }) => `dash-nav-item ${isActive ? 'active' : ''}`}
                >
                  {({ isActive }) => (
                    <>
                      {isActive && (
                        <>
                          <motion.span
                            layoutId="sidebar-active-bg"
                            className="dash-nav-item-bg"
                            transition={
                              reducedMotion
                                ? { duration: 0 }
                                : { type: 'spring', stiffness: 460, damping: 36 }
                            }
                            aria-hidden="true"
                          />
                          <motion.span
                            layoutId="sidebar-active-bar"
                            className="dash-nav-item-bar"
                            transition={
                              reducedMotion
                                ? { duration: 0 }
                                : { type: 'spring', stiffness: 460, damping: 36 }
                            }
                            aria-hidden="true"
                          />
                        </>
                      )}
                      <span className="dash-nav-item-content">
                        <span className="dash-nav-icon">{item.icon}</span>
                        {!collapsed && <span>{item.label}</span>}
                      </span>
                      {collapsed && <span className="dash-nav-tooltip">{item.label}</span>}
                      {!collapsed && item.observerBadge && (
                        <span
                          className="font-mono"
                          style={{
                            position: 'relative',
                            zIndex: 2,
                            fontSize: '10px',
                            color: 'var(--badge-info-fg)',
                            letterSpacing: '0.04em',
                          }}
                        >
                          OP
                        </span>
                      )}
                    </>
                  )}
                </NavLink>
              ))}
            </LayoutGroup>
          </nav>
        </div>

        <SessionIndicator
          info={info}
          connected={Boolean(connected)}
          collapsed={collapsed}
          onLogout={() => void logout()}
        />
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
            <AnimatedBreadcrumbs pathname={location.pathname} />
          </div>

          <div style={{ display: 'flex', alignItems: 'center', gap: '10px', flexShrink: 0 }}>
            {!focusMode && (
              <span className="dash-hide-mobile">
                <StatusIndicator tone={connected ? 'success' : 'error'} pulse={connected}>
                  {connected ? `CONNECTED · ${info?.controllerEndpoint ?? 'ctrl'}` : 'DISCONNECTED'}
                </StatusIndicator>
              </span>
            )}
            <button
              type="button"
              onClick={() => setFocusMode((f) => !f)}
              aria-pressed={focusMode}
              aria-label={focusMode ? 'Exit Focus Mode' : 'Enter Focus Mode'}
              data-testid="focus-mode-toggle"
              style={{
                display: 'inline-flex',
                alignItems: 'center',
                gap: '5px',
                height: '32px',
                padding: '0 10px',
                borderRadius: '9999px',
                border: `1px solid ${focusMode ? 'var(--accent-primary)' : 'var(--border-primary)'}`,
                backgroundColor: focusMode
                  ? 'color-mix(in srgb, var(--accent-primary) 14%, transparent)'
                  : 'var(--bg-surface)',
                color: focusMode ? 'var(--accent-primary)' : 'var(--text-muted)',
                fontSize: '12px',
                cursor: 'pointer',
              }}
            >
              {focusMode ? <Minimize2 size={13} /> : <Maximize2 size={13} />}
              <span className="dash-hide-mobile">{focusMode ? 'Exit Focus' : 'Focus'}</span>
            </button>
            <NotificationCenter />
            <ActionControl
              variant="circle-icon"
              size="sm"
              spinOnClick
              onClick={(e) => toggleTheme({ x: e.clientX, y: e.clientY })}
              aria-label={`Switch to ${theme === 'dark' ? 'light' : 'dark'} theme`}
              icon={theme === 'dark' ? <Sun size={14} /> : <Moon size={14} />}
            />
            {!focusMode && (
              <Link to="/app/jobs">
                <ActionControl variant="capsule-primary" size="sm" icon={<Plus size={13} />}>
                  Submit Job
                </ActionControl>
              </Link>
            )}
          </div>
          {navPending && (
            <div
              aria-hidden="true"
              data-testid="topbar-navigation-progress"
              className="nx-topbar-progress"
            >
              <div className="nx-topbar-progress-bar" />
            </div>
          )}
          <span className="sr-only" aria-live="polite">
            {navPending && pendingLabel ? pendingLabel : ''}
          </span>
        </header>

        <main className="dash-content">
          <LayoutGroup id="route-shared">
            <AnimatePresence mode="wait" initial={false}>
              <RouteTransitionStage
                key={location.pathname}
                routeKey={location.pathname}
                reducedMotion={reducedMotion}
              >
                <Suspense fallback={<DelayedRouteFallback label={getRouteLoadingLabel(location.pathname)} />}>
                  {outlet}
                </Suspense>
              </RouteTransitionStage>
            </AnimatePresence>
          </LayoutGroup>
        </main>
        <LiveExecutionCapsule
          controllerConnected={Boolean(connected)}
          pathname={location.pathname}
          sidebarOffsetPx={sidebarOffsetPx}
        />

        <CommandPalette
          open={paletteOpen}
          onClose={() => setPaletteOpen(false)}
          controllerInfo={info}
          focusMode={focusMode}
          onToggleFocusMode={() => setFocusMode((f) => !f)}
        />
      </div>
    </div>
  );
};
