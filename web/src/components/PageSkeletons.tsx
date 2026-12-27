import React from 'react';
import { NexusGridLoader } from './NexusGridLoader';

const SkeletonBlock: React.FC<{
  width?: string;
  height?: string;
  radius?: string;
  style?: React.CSSProperties;
}> = ({ width = '100%', height = '14px', radius = 'var(--radius-sm)', style }) => (
  <div
    className="nx-skeleton-shimmer"
    aria-hidden="true"
    style={{
      width,
      height,
      borderRadius: radius,
      ...style,
    }}
  />
);

/** Overview metrics + activity & cluster split + recent jobs ledger skeleton. */
export const OverviewSkeleton: React.FC<{ showMetrics?: boolean }> = ({ showMetrics = true }) => (
  <div
    role="status"
    aria-busy="true"
    aria-live="polite"
    data-testid="skeleton-overview"
    style={{ display: 'flex', flexDirection: 'column', gap: '24px' }}
  >
    <span className="sr-only">Opening Overview</span>
    {showMetrics && (
      <div className="dash-metric-strip">
        {[0, 1, 2, 3].map((i) => (
          <div key={i} className="dash-metric-cell">
            <SkeletonBlock width="62%" height="12px" />
            <SkeletonBlock width="48%" height="34px" />
            <SkeletonBlock width="78%" height="11px" />
          </div>
        ))}
      </div>
    )}
    <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(300px, 1fr))', gap: '24px' }}>
      <div style={{ display: 'flex', flexDirection: 'column', gap: '12px' }}>
        <SkeletonBlock width="44%" height="18px" />
        {[0, 1, 2].map((i) => (
          <div key={i} style={{ display: 'flex', justifyContent: 'space-between', gap: '12px', padding: '10px 0', borderBottom: '1px solid var(--border-subtle)' }}>
            <SkeletonBlock width="58%" height="13px" />
            <SkeletonBlock width="20%" height="13px" />
          </div>
        ))}
      </div>
      <div style={{ display: 'flex', flexDirection: 'column', gap: '12px' }}>
        <SkeletonBlock width="40%" height="18px" />
        {[0, 1, 2].map((i) => (
          <div key={i} style={{ display: 'flex', justifyContent: 'space-between', gap: '12px', padding: '10px 0', borderBottom: '1px solid var(--border-subtle)' }}>
            <SkeletonBlock width="48%" height="13px" />
            <SkeletonBlock width="28%" height="13px" />
          </div>
        ))}
      </div>
    </div>
  </div>
);

/** Job ledger table skeleton matching JobsPage columns. */
export const JobsTableSkeleton: React.FC<{ rows?: number }> = ({ rows = 5 }) => (
  <div
    role="status"
    aria-busy="true"
    aria-live="polite"
    data-testid="skeleton-jobs"
    style={{ display: 'flex', flexDirection: 'column', gap: '4px' }}
  >
    <span className="sr-only">Opening Jobs</span>
    <div
      style={{
        display: 'grid',
        gridTemplateColumns: '1.3fr 1fr 1.2fr 1fr 0.9fr 0.7fr',
        gap: '12px',
        padding: '10px',
        borderBottom: '1px solid var(--border-primary)',
      }}
    >
      <SkeletonBlock width="60%" height="11px" />
      <SkeletonBlock width="55%" height="11px" />
      <SkeletonBlock width="65%" height="11px" />
      <SkeletonBlock width="55%" height="11px" />
      <SkeletonBlock width="50%" height="11px" />
      <SkeletonBlock width="45%" height="11px" />
    </div>
    {Array.from({ length: rows }).map((_, i) => (
      <div
        key={i}
        style={{
          display: 'grid',
          gridTemplateColumns: '1.3fr 1fr 1.2fr 1fr 0.9fr 0.7fr',
          gap: '12px',
          alignItems: 'center',
          padding: '14px 10px',
          borderBottom: '1px solid var(--border-subtle)',
        }}
      >
        <SkeletonBlock width="84%" height="14px" />
        <SkeletonBlock width="70%" height="12px" />
        <SkeletonBlock width="78%" height="12px" />
        <SkeletonBlock width="90%" height="8px" />
        <SkeletonBlock width="72%" height="12px" />
        <SkeletonBlock width="56px" height="24px" radius="999px" />
      </div>
    ))}
  </div>
);

/** Job Details skeleton: header, 4-metric strip, and task breakdown rows. */
export const JobDetailsSkeleton: React.FC = () => (
  <div
    role="status"
    aria-busy="true"
    aria-live="polite"
    data-testid="skeleton-job-details"
    style={{ display: 'flex', flexDirection: 'column', gap: '24px' }}
  >
    <span className="sr-only">Retrieving execution details</span>
    <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-end', gap: '16px', paddingBottom: '18px', borderBottom: '1px solid var(--border-subtle)' }}>
      <div style={{ display: 'flex', flexDirection: 'column', gap: '8px', flex: 1 }}>
        <SkeletonBlock width="140px" height="11px" />
        <SkeletonBlock width="280px" height="30px" />
        <SkeletonBlock width="220px" height="13px" />
      </div>
      <SkeletonBlock width="110px" height="34px" radius="999px" />
    </div>
    <div className="dash-metric-strip">
      {[0, 1, 2, 3].map((i) => (
        <div key={i} className="dash-metric-cell">
          <SkeletonBlock width="55%" height="11px" />
          <SkeletonBlock width="45%" height="28px" />
        </div>
      ))}
    </div>
    <div style={{ display: 'flex', flexDirection: 'column', gap: '10px' }}>
      {[0, 1, 2, 3].map((i) => (
        <div key={i} style={{ display: 'grid', gridTemplateColumns: '1fr 0.8fr 1fr 0.8fr', gap: '12px', padding: '12px 8px', borderBottom: '1px solid var(--border-subtle)' }}>
          <SkeletonBlock width="80%" height="13px" />
          <SkeletonBlock width="65%" height="13px" />
          <SkeletonBlock width="75%" height="13px" />
          <SkeletonBlock width="50%" height="13px" />
        </div>
      ))}
    </div>
  </div>
);

/** Worker directory skeleton matching WorkersPage table/card rows. */
export const WorkersSkeleton: React.FC<{ rows?: number }> = ({ rows = 5 }) => (
  <div
    role="status"
    aria-busy="true"
    aria-live="polite"
    data-testid="skeleton-workers"
    style={{ display: 'flex', flexDirection: 'column', gap: '6px' }}
  >
    <span className="sr-only">Loading workers</span>
    <div
      style={{
        display: 'grid',
        gridTemplateColumns: '1.3fr 0.8fr 1fr 1fr 0.8fr',
        gap: '12px',
        padding: '10px',
        borderBottom: '1px solid var(--border-primary)',
      }}
    >
      <SkeletonBlock width="55%" height="11px" />
      <SkeletonBlock width="50%" height="11px" />
      <SkeletonBlock width="65%" height="11px" />
      <SkeletonBlock width="60%" height="11px" />
      <SkeletonBlock width="55%" height="11px" />
    </div>
    {Array.from({ length: rows }).map((_, i) => (
      <div
        key={i}
        style={{
          display: 'grid',
          gridTemplateColumns: '1.3fr 0.8fr 1fr 1fr 0.8fr',
          gap: '12px',
          alignItems: 'center',
          padding: '14px 10px',
          borderBottom: '1px solid var(--border-subtle)',
        }}
      >
        <SkeletonBlock width="82%" height="14px" />
        <SkeletonBlock width="64%" height="12px" />
        <SkeletonBlock width="88%" height="8px" />
        <SkeletonBlock width="70%" height="12px" />
        <SkeletonBlock width="60%" height="12px" />
      </div>
    ))}
  </div>
);

/** Cluster topology skeleton: summary strip + topology canvas placeholder. */
export const ClusterTopologySkeleton: React.FC = () => (
  <div
    role="status"
    aria-busy="true"
    aria-live="polite"
    data-testid="skeleton-cluster"
    style={{ display: 'flex', flexDirection: 'column', gap: '24px' }}
  >
    <span className="sr-only">Loading cluster topology</span>
    <div className="dash-metric-strip">
      {[0, 1, 2, 3].map((i) => (
        <div key={i} className="dash-metric-cell">
          <SkeletonBlock width="55%" height="11px" />
          <SkeletonBlock width="40%" height="30px" />
        </div>
      ))}
    </div>
    <div
      style={{
        height: '280px',
        border: '1px solid var(--border-subtle)',
        borderRadius: 'var(--radius-md)',
        display: 'grid',
        placeItems: 'center',
        backgroundColor: 'color-mix(in srgb, var(--bg-surface) 55%, transparent)',
      }}
    >
      <NexusGridLoader compact label="Loading cluster topology" />
    </div>
  </div>
);

/** Event timeline skeleton matching EventsPage chronological rows. */
export const EventsSkeleton: React.FC<{ rows?: number }> = ({ rows = 5 }) => (
  <div
    role="status"
    aria-busy="true"
    aria-live="polite"
    data-testid="skeleton-events"
    style={{ display: 'flex', flexDirection: 'column', gap: '2px' }}
  >
    <span className="sr-only">Loading event stream</span>
    {Array.from({ length: rows }).map((_, i) => (
      <div
        key={i}
        style={{
          display: 'grid',
          gridTemplateColumns: '120px 90px 150px 1fr',
          gap: '14px',
          alignItems: 'center',
          padding: '13px 6px',
          borderBottom: '1px solid var(--border-subtle)',
        }}
      >
        <SkeletonBlock width="90%" height="12px" />
        <SkeletonBlock width="72%" height="18px" radius="999px" />
        <SkeletonBlock width="84%" height="12px" />
        <SkeletonBlock width="76%" height="13px" />
      </div>
    ))}
  </div>
);

/** Settings metadata skeleton matching SettingsPage grid. */
export const SettingsSkeleton: React.FC = () => (
  <div
    role="status"
    aria-busy="true"
    aria-live="polite"
    data-testid="skeleton-settings"
    style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(260px, 1fr))', gap: '20px 32px' }}
  >
    <span className="sr-only">Loading settings</span>
    {[0, 1, 2, 3, 4, 5].map((i) => (
      <div key={i} style={{ paddingBottom: '12px', borderBottom: '1px solid var(--border-subtle)', display: 'flex', flexDirection: 'column', gap: '8px' }}>
        <SkeletonBlock width="45%" height="10px" />
        <SkeletonBlock width="78%" height="14px" />
      </div>
    ))}
  </div>
);
