import React, { useEffect, useMemo, useRef, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { AnimatePresence, motion } from 'motion/react';
import { useQuery } from '@tanstack/react-query';
import {
  Search,
  Home,
  LayoutDashboard,
  Layers,
  Cpu,
  Network,
  Activity,
  Settings,
  Plus,
  Sun,
  Moon,
  Maximize2,
  Minimize2,
  X,
  Loader2,
  ArrowRight,
} from 'lucide-react';
import { api } from '../api/client';
import type { ControllerInfo } from '../types/api';
import { useTheme } from '../app/themeHooks';
import { Badge } from './UI';
import { stateToTone, type BadgeTone } from './uiTone';

export interface CommandPaletteProps {
  open: boolean;
  onClose: () => void;
  controllerInfo?: ControllerInfo;
  focusMode: boolean;
  onToggleFocusMode: () => void;
}

interface PaletteAction {
  id: string;
  category: 'Navigation' | 'Jobs' | 'Workers' | 'Preferences';
  label: string;
  subtitle?: string;
  badge?: string;
  badgeTone?: BadgeTone;
  icon: React.ReactNode;
  run: () => void;
}

export const CommandPalette: React.FC<CommandPaletteProps> = ({
  open,
  onClose,
  controllerInfo,
  focusMode,
  onToggleFocusMode,
}) => {
  const navigate = useNavigate();
  const { theme, toggleTheme, reducedMotion } = useTheme();
  const [query, setQuery] = useState('');
  const [debouncedQuery, setDebouncedQuery] = useState('');
  const [activeIndex, setActiveIndex] = useState(0);
  const inputRef = useRef<HTMLInputElement | null>(null);

  const hasObserver = Boolean(controllerInfo?.hasObserverIdentity);

  useEffect(() => {
    const id = window.setTimeout(() => setDebouncedQuery(query.trim().toLowerCase()), 180);
    return () => window.clearTimeout(id);
  }, [query]);

  useEffect(() => {
    if (open) {
      setQuery('');
      setDebouncedQuery('');
      setActiveIndex(0);
      const id = window.setTimeout(() => inputRef.current?.focus(), 20);
      return () => window.clearTimeout(id);
    }
  }, [open]);

  const jobsQuery = useQuery({
    queryKey: ['jobs', 'palette'],
    queryFn: ({ signal }) => api.listJobs({ pageSize: 20, offset: 0 }, signal),
    enabled: open,
    staleTime: 10_000,
  });

  const workersQuery = useQuery({
    queryKey: ['workers', 'palette'],
    queryFn: ({ signal }) => api.listWorkers({}, signal),
    enabled: open && hasObserver,
    staleTime: 10_000,
  });

  const actions = useMemo<PaletteAction[]>(() => {
    const navActions: PaletteAction[] = [
      {
        id: 'nav-home',
        category: 'Navigation',
        label: 'Open Home',
        subtitle: 'Public landing page (preserves active session)',
        icon: <Home size={15} />,
        run: () => navigate('/'),
      },
      {
        id: 'nav-overview',
        category: 'Navigation',
        label: 'Open Overview',
        subtitle: 'Cluster summary and active workload posture',
        icon: <LayoutDashboard size={15} />,
        run: () => navigate('/app'),
      },
      {
        id: 'nav-jobs',
        category: 'Navigation',
        label: 'Open Jobs',
        subtitle: 'Workload submission and job ledger',
        icon: <Layers size={15} />,
        run: () => navigate('/app/jobs'),
      },
      {
        id: 'nav-submit',
        category: 'Navigation',
        label: 'Submit Workload',
        subtitle: 'Open count_primes_v1 submission form',
        icon: <Plus size={15} />,
        run: () => navigate('/app/jobs'),
      },
    ];

    if (hasObserver) {
      navActions.push(
        {
          id: 'nav-workers',
          category: 'Navigation',
          label: 'Open Workers',
          subtitle: 'Observer view of connected worker sessions',
          badge: 'OP',
          badgeTone: 'secondary',
          icon: <Cpu size={15} />,
          run: () => navigate('/app/workers'),
        },
        {
          id: 'nav-cluster',
          category: 'Navigation',
          label: 'Open Cluster Topology',
          subtitle: 'Controller, worker slots, and PostgreSQL graph',
          badge: 'OP',
          badgeTone: 'secondary',
          icon: <Network size={15} />,
          run: () => navigate('/app/cluster'),
        },
      );
    }

    navActions.push(
      {
        id: 'nav-events',
        category: 'Navigation',
        label: 'Open Events',
        subtitle: hasObserver ? 'Cluster-wide activity stream' : 'Client job activity stream',
        icon: <Activity size={15} />,
        run: () => navigate('/app/events'),
      },
      {
        id: 'nav-settings',
        category: 'Navigation',
        label: 'Open Settings',
        subtitle: 'Identity boundary, motion intensity, and sound preferences',
        icon: <Settings size={15} />,
        run: () => navigate('/app/settings'),
      },
    );

    const prefActions: PaletteAction[] = [
      {
        id: 'pref-theme',
        category: 'Preferences',
        label: theme === 'dark' ? 'Switch to Light Theme' : 'Switch to Dark Theme',
        subtitle: theme === 'dark' ? 'Cool porcelain surface' : 'Deep midnight charcoal surface',
        icon: theme === 'dark' ? <Sun size={15} /> : <Moon size={15} />,
        run: () => toggleTheme(),
      },
      {
        id: 'pref-focus',
        category: 'Preferences',
        label: focusMode ? 'Exit Focus Mode' : 'Enter Focus Mode',
        subtitle: focusMode ? 'Restore floating sidebar and full chrome' : 'Expand workspace canvas',
        icon: focusMode ? <Minimize2 size={15} /> : <Maximize2 size={15} />,
        run: () => onToggleFocusMode(),
      },
    ];

    const jobActions: PaletteAction[] = (jobsQuery.data?.jobs ?? []).map((job) => ({
      id: `job-${job.jobId}`,
      category: 'Jobs',
      label: job.jobId,
      subtitle: `${job.workload} · ${job.progress.completedTasks}/${job.progress.totalTasks} tasks`,
      badge: job.state,
      badgeTone: stateToTone(job.state),
      icon: <Layers size={15} />,
      run: () => navigate(`/app/jobs/${job.jobId}`),
    }));

    const workerActions: PaletteAction[] = hasObserver
      ? (workersQuery.data?.workers ?? []).map((w) => ({
          id: `worker-${w.workerId}`,
          category: 'Workers',
          label: w.workerId,
          subtitle: `${w.occupiedSlots}/${w.totalSlots} slots · ${w.activityState}`,
          badge: w.activityState,
          badgeTone: w.activityState === 'busy' || w.activityState === 'idle' ? 'success' : 'warning',
          icon: <Cpu size={15} />,
          run: () => navigate('/app/workers'),
        }))
      : [];

    const all = [...navActions, ...jobActions, ...workerActions, ...prefActions];
    if (!debouncedQuery) return all;

    return all.filter(
      (item) =>
        item.label.toLowerCase().includes(debouncedQuery) ||
        (item.subtitle?.toLowerCase().includes(debouncedQuery) ?? false) ||
        item.category.toLowerCase().includes(debouncedQuery),
    );
  }, [
    navigate,
    hasObserver,
    theme,
    toggleTheme,
    focusMode,
    onToggleFocusMode,
    jobsQuery.data,
    workersQuery.data,
    debouncedQuery,
  ]);

  useEffect(() => {
    setActiveIndex(0);
  }, [debouncedQuery, open]);

  const executeItem = (item: PaletteAction | undefined) => {
    if (!item) return;
    item.run();
    onClose();
  };

  const handleKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === 'Escape') {
      e.preventDefault();
      onClose();
    } else if (e.key === 'ArrowDown') {
      e.preventDefault();
      setActiveIndex((idx) => (actions.length === 0 ? 0 : (idx + 1) % actions.length));
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      setActiveIndex((idx) =>
        actions.length === 0 ? 0 : (idx - 1 + actions.length) % actions.length,
      );
    } else if (e.key === 'Enter') {
      e.preventDefault();
      executeItem(actions[activeIndex]);
    }
  };

  const grouped = useMemo(() => {
    const map = new Map<PaletteAction['category'], Array<{ item: PaletteAction; flatIndex: number }>>();
    actions.forEach((item, flatIndex) => {
      const list = map.get(item.category) ?? [];
      list.push({ item, flatIndex });
      map.set(item.category, list);
    });
    return Array.from(map.entries());
  }, [actions]);

  const isLoadingData = jobsQuery.isFetching || (hasObserver && workersQuery.isFetching);

  return (
    <AnimatePresence>
      {open && (
        <motion.div
          role="dialog"
          aria-modal="true"
          aria-label="NexusGrid Command Palette"
          data-testid="command-palette-dialog"
          initial={reducedMotion ? false : { opacity: 0 }}
          animate={{ opacity: 1 }}
          exit={reducedMotion ? undefined : { opacity: 0 }}
          transition={{ duration: reducedMotion ? 0 : 0.16 }}
          onClick={onClose}
          onKeyDown={handleKeyDown}
          style={{
            position: 'fixed',
            inset: 0,
            zIndex: 1300,
            backgroundColor: 'var(--backdrop-scrim)',
            backdropFilter: 'blur(4px)',
            display: 'flex',
            alignItems: 'flex-start',
            justifyContent: 'center',
            padding: 'min(12vh, 96px) 16px 24px',
          }}
        >
          <motion.div
            onClick={(e) => e.stopPropagation()}
            initial={reducedMotion ? false : { opacity: 0, y: -12, scale: 0.98 }}
            animate={{ opacity: 1, y: 0, scale: 1 }}
            exit={reducedMotion ? undefined : { opacity: 0, y: -8, scale: 0.98 }}
            transition={{ duration: reducedMotion ? 0 : 0.2, ease: [0.22, 1, 0.36, 1] }}
            style={{
              width: 'min(580px, 100%)',
              borderRadius: '20px',
              border: '1px solid var(--border-primary)',
              backgroundColor: 'var(--bg-surface)',
              boxShadow: 'var(--shadow-lg)',
              overflow: 'hidden',
              display: 'flex',
              flexDirection: 'column',
              maxHeight: 'min(520px, 76vh)',
            }}
          >
            {/* Search Input */}
            <div
              style={{
                display: 'flex',
                alignItems: 'center',
                gap: '10px',
                padding: '14px 16px',
                borderBottom: '1px solid var(--border-subtle)',
              }}
            >
              <Search size={16} color="var(--accent-primary)" aria-hidden="true" />
              <input
                ref={inputRef}
                type="search"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder="Search routes, accessible jobs, workers, or preferences…"
                aria-label="Search commands, jobs, and workers"
                style={{
                  flex: 1,
                  background: 'transparent',
                  border: 'none',
                  outline: 'none',
                  color: 'var(--text-primary)',
                  fontSize: '14px',
                }}
              />
              {isLoadingData && (
                <Loader2 size={14} className="nx-spin-loop" color="var(--text-muted)" aria-label="Loading results" />
              )}
              <button
                type="button"
                onClick={onClose}
                aria-label="Close command palette"
                style={{
                  background: 'none',
                  border: 'none',
                  color: 'var(--text-muted)',
                  cursor: 'pointer',
                  padding: '4px',
                  borderRadius: '9999px',
                  display: 'inline-flex',
                }}
              >
                <X size={15} />
              </button>
            </div>

            {/* Results */}
            <div
              role="listbox"
              aria-label="Command results"
              style={{ overflowY: 'auto', padding: '10px', display: 'flex', flexDirection: 'column', gap: '12px' }}
            >
              {actions.length === 0 ? (
                <div style={{ padding: '28px 16px', textAlign: 'center', color: 'var(--text-muted)', fontSize: '13px' }}>
                  No matching routes, jobs, or controls found for “{query}”.
                </div>
              ) : (
                grouped.map(([category, entries]) => (
                  <div key={category}>
                    <div
                      className="font-mono"
                      style={{
                        fontSize: '10px',
                        letterSpacing: '0.08em',
                        textTransform: 'uppercase',
                        color: 'var(--text-subtle)',
                        padding: '0 10px 6px',
                      }}
                    >
                      {category}
                    </div>
                    <div style={{ display: 'flex', flexDirection: 'column', gap: '2px' }}>
                      {entries.map(({ item, flatIndex }) => {
                        const selected = flatIndex === activeIndex;
                        return (
                          <button
                            key={item.id}
                            type="button"
                            role="option"
                            aria-selected={selected}
                            onMouseEnter={() => setActiveIndex(flatIndex)}
                            onClick={() => executeItem(item)}
                            style={{
                              width: '100%',
                              textAlign: 'left',
                              padding: '9px 12px',
                              borderRadius: '12px',
                              border: 'none',
                              backgroundColor: selected
                                ? 'color-mix(in srgb, var(--accent-primary) 14%, transparent)'
                                : 'transparent',
                              color: 'var(--text-primary)',
                              cursor: 'pointer',
                              display: 'flex',
                              alignItems: 'center',
                              justifyContent: 'space-between',
                              gap: '10px',
                              transition: 'background-color 120ms ease',
                            }}
                          >
                            <span style={{ display: 'flex', alignItems: 'center', gap: '10px', minWidth: 0 }}>
                              <span style={{ color: selected ? 'var(--accent-primary)' : 'var(--text-muted)', flexShrink: 0 }}>
                                {item.icon}
                              </span>
                              <span style={{ minWidth: 0 }}>
                                <span
                                  className={item.category === 'Jobs' || item.category === 'Workers' ? 'font-mono' : undefined}
                                  style={{
                                    display: 'block',
                                    fontSize: '13px',
                                    fontWeight: 500,
                                    overflow: 'hidden',
                                    textOverflow: 'ellipsis',
                                    whiteSpace: 'nowrap',
                                  }}
                                >
                                  {item.label}
                                </span>
                                {item.subtitle && (
                                  <span
                                    style={{
                                      display: 'block',
                                      fontSize: '11.5px',
                                      color: 'var(--text-muted)',
                                      overflow: 'hidden',
                                      textOverflow: 'ellipsis',
                                      whiteSpace: 'nowrap',
                                    }}
                                  >
                                    {item.subtitle}
                                  </span>
                                )}
                              </span>
                            </span>

                            <span style={{ display: 'inline-flex', alignItems: 'center', gap: '8px', flexShrink: 0 }}>
                              {item.badge && (
                                <Badge tone={item.badgeTone ?? 'neutral'}>{item.badge}</Badge>
                              )}
                              <ArrowRight
                                size={13}
                                style={{
                                  opacity: selected ? 1 : 0,
                                  color: 'var(--accent-primary)',
                                  transition: 'opacity 120ms ease',
                                }}
                              />
                            </span>
                          </button>
                        );
                      })}
                    </div>
                  </div>
                ))
              )}
            </div>
          </motion.div>
        </motion.div>
      )}
    </AnimatePresence>
  );
};
