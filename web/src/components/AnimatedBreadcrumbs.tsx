import React from 'react';
import { Link } from 'react-router-dom';
import { AnimatePresence, motion } from 'motion/react';
import { ChevronRight } from 'lucide-react';
import { useTheme } from '../app/themeHooks';

function formatBreadcrumb(pathname: string): {
  section: string;
  sectionTo?: string;
  detail?: string;
} {
  if (pathname === '/app' || pathname === '/app/') return { section: 'Overview' };
  const seg = pathname.replace(/^\/app\/?/, '').split('/');
  if (seg[0] === 'jobs' && seg[1]) {
    return { section: 'Jobs', sectionTo: '/app/jobs', detail: seg[1] };
  }
  const map: Record<string, string> = {
    jobs: 'Jobs & Workload Submission',
    workers: 'Workers (Observer View)',
    cluster: 'Cluster Topology',
    events: 'Events & Activity',
    settings: 'Settings',
  };
  return { section: map[seg[0] ?? ''] ?? 'Overview' };
}

export const AnimatedBreadcrumbs: React.FC<{ pathname: string }> = ({ pathname }) => {
  const { reducedMotion } = useTheme();
  const { section, sectionTo, detail } = formatBreadcrumb(pathname);

  return (
    <nav
      aria-label="Breadcrumb"
      style={{
        display: 'flex',
        alignItems: 'center',
        gap: '6px',
        fontSize: '13px',
        color: 'var(--text-muted)',
        overflow: 'hidden',
        whiteSpace: 'nowrap',
        minWidth: 0,
      }}
    >
      <Link to="/app" style={{ color: 'var(--text-muted)', flexShrink: 0 }}>
        NexusGrid
      </Link>
      <ChevronRight size={13} style={{ color: 'var(--text-subtle)', flexShrink: 0 }} aria-hidden="true" />
      <AnimatePresence mode="wait" initial={false}>
        <motion.span
          key={section}
          initial={reducedMotion ? false : { opacity: 0, y: 4 }}
          animate={{ opacity: 1, y: 0 }}
          exit={reducedMotion ? undefined : { opacity: 0, y: -4 }}
          transition={{ duration: reducedMotion ? 0 : 0.16, ease: [0.22, 1, 0.36, 1] }}
          style={{
            color: detail ? 'var(--text-muted)' : 'var(--text-primary)',
            fontWeight: detail ? 500 : 600,
            overflow: 'hidden',
            textOverflow: 'ellipsis',
            flexShrink: detail ? 0 : 1,
          }}
        >
          {sectionTo ? (
            <Link to={sectionTo} style={{ color: 'inherit' }}>
              {section}
            </Link>
          ) : (
            section
          )}
        </motion.span>
      </AnimatePresence>

      {detail && (
        <>
          <ChevronRight size={13} style={{ color: 'var(--text-subtle)', flexShrink: 0 }} aria-hidden="true" />
          <AnimatePresence mode="wait" initial={false}>
            <motion.span
              key={detail}
              initial={reducedMotion ? false : { opacity: 0, x: 6 }}
              animate={{ opacity: 1, x: 0 }}
              exit={reducedMotion ? undefined : { opacity: 0, x: -6 }}
              transition={{ duration: reducedMotion ? 0 : 0.16, ease: [0.22, 1, 0.36, 1] }}
              className="font-mono"
              title={detail}
              style={{
                fontSize: '12px',
                color: 'var(--accent-primary)',
                overflow: 'hidden',
                textOverflow: 'ellipsis',
                maxWidth: '220px',
              }}
            >
              {detail}
            </motion.span>
          </AnimatePresence>
        </>
      )}
    </nav>
  );
};
