import React, { useState } from 'react';
import { motion } from 'motion/react';
import { Cpu, Database, Layers, Server, CheckCircle2, Clock, AlertTriangle } from 'lucide-react';
import type { JobDetailsResponse, TaskStatus } from '../types/api';
import { useTheme } from '../app/themeHooks';
import { Badge, StatusIndicator } from './UI';
import { stateToTone } from './uiTone';
import { TechnicalTooltip } from './TechnicalTooltip';

interface LiveTaskVisualizationProps {
  job: JobDetailsResponse;
  onInspectTask: (task: TaskStatus) => void;
}

export const LiveTaskVisualization: React.FC<LiveTaskVisualizationProps> = ({
  job,
  onInspectTask,
}) => {
  const { reducedMotion } = useTheme();
  const [textView, setTextView] = useState(false);

  const isTerminal = job.state === 'completed' || job.state === 'failed' || job.state === 'cancelled';

  return (
    <section
      className="dash-section"
      data-testid="live-task-visualization"
      aria-label="Derived task execution visualization"
    >
      <div
        style={{
          display: 'flex',
          flexWrap: 'wrap',
          justifyContent: 'space-between',
          alignItems: 'center',
          gap: '10px',
          marginBottom: '14px',
        }}
      >
        <div>
          <h2 className="dash-section-title" style={{ display: 'inline-flex', alignItems: 'center', gap: '8px' }}>
            Execution Flow
            <TechnicalTooltip term="Derived data">
              <Badge tone="neutral">DERIVED SNAPSHOT</Badge>
            </TechnicalTooltip>
          </h2>
          <div style={{ fontSize: '12px', color: 'var(--text-muted)', marginTop: '2px' }}>
            Reconstructed strictly from controller-persisted job, task, and attempt snapshots.
          </div>
        </div>

        <button
          type="button"
          onClick={() => setTextView((v) => !v)}
          aria-pressed={textView}
          style={{
            padding: '5px 11px',
            borderRadius: '9999px',
            border: '1px solid var(--border-primary)',
            backgroundColor: 'var(--bg-elevated)',
            color: 'var(--text-primary)',
            fontSize: '11.5px',
            cursor: 'pointer',
          }}
        >
          {textView ? 'Show Geometric Flow' : 'Show Textual Alternative'}
        </button>
      </div>

      {textView ? (
        <div
          data-testid="execution-flow-textual"
          className="font-mono"
          style={{
            padding: '14px',
            borderRadius: 'var(--radius-md)',
            border: '1px solid var(--border-subtle)',
            backgroundColor: 'var(--bg-sunken)',
            fontSize: '12px',
            lineHeight: '20px',
            display: 'flex',
            flexDirection: 'column',
            gap: '6px',
          }}
        >
          <div>1. Submission: {job.jobId} ({job.workload}) · request_id={job.requestId || 'auto'}</div>
          <div>2. Partitioning: {job.progress.totalTasks} bounded tasks (chunk_size={job.chunkSize})</div>
          <div>
            3. Task States: {job.progress.completedTasks} completed, {job.progress.leasedTasks} leased,{' '}
            {job.progress.pendingTasks} pending, {job.progress.failedTasks} failed
          </div>
          <div>
            4. Aggregation: {job.state === 'completed' && job.primeCount !== undefined
              ? `Accepted aggregate = ${job.primeCount}`
              : `Current state = ${job.state}`}
          </div>
        </div>
      ) : (
        <div
          style={{
            display: 'grid',
            gridTemplateColumns: 'repeat(auto-fit, minmax(180px, 1fr))',
            gap: '14px',
            alignItems: 'stretch',
            padding: '16px',
            borderRadius: '16px',
            border: '1px solid var(--border-subtle)',
            backgroundColor: 'color-mix(in srgb, var(--bg-surface) 70%, transparent)',
          }}
        >
          {/* Node 1: Submission */}
          <div
            style={{
              padding: '12px',
              borderRadius: '12px',
              border: '1px solid var(--border-primary)',
              backgroundColor: 'var(--bg-elevated)',
              display: 'flex',
              flexDirection: 'column',
              gap: '6px',
            }}
          >
            <div style={{ display: 'flex', alignItems: 'center', gap: '6px', fontSize: '11px', color: 'var(--accent-primary)' }} className="font-mono">
              <Layers size={13} /> 01 · SUBMISSION
            </div>
            <div className="font-mono" style={{ fontSize: '12px', fontWeight: 600 }}>
              {job.workload}
            </div>
            <div style={{ fontSize: '11.5px', color: 'var(--text-muted)' }}>
              Range {job.rangeStart?.toLocaleString() ?? '—'} .. {job.rangeEnd?.toLocaleString() ?? '—'}
            </div>
          </div>

          {/* Node 2: Controller Coordination */}
          <div
            style={{
              padding: '12px',
              borderRadius: '12px',
              border: '1px solid var(--border-primary)',
              backgroundColor: 'var(--bg-elevated)',
              display: 'flex',
              flexDirection: 'column',
              gap: '6px',
            }}
          >
            <div style={{ display: 'flex', alignItems: 'center', gap: '6px', fontSize: '11px', color: 'var(--accent-secondary)' }} className="font-mono">
              <Server size={13} /> 02 · CONTROLLER
            </div>
            <div className="font-mono" style={{ fontSize: '12px', fontWeight: 600 }}>
              {job.progress.totalTasks} Partitioned Tasks
            </div>
            <div style={{ fontSize: '11.5px', color: 'var(--text-muted)' }}>
              Attempts: {job.progress.totalAttempts} · Retries: {Math.max(0, job.progress.totalAttempts - job.progress.totalTasks)}
            </div>
          </div>

          {/* Node 3: Task & Worker Assignments (from actual snapshot) */}
          <div
            style={{
              padding: '12px',
              borderRadius: '12px',
              border: '1px solid var(--border-primary)',
              backgroundColor: 'var(--bg-elevated)',
              display: 'flex',
              flexDirection: 'column',
              gap: '8px',
            }}
          >
            <div style={{ display: 'flex', alignItems: 'center', gap: '6px', fontSize: '11px', color: 'var(--accent-primary)' }} className="font-mono">
              <Cpu size={13} /> 03 · TASKS &amp; WORKERS
            </div>
            <div style={{ display: 'flex', flexWrap: 'wrap', gap: '6px' }}>
              {job.tasks.slice(0, 12).map((t) => (
                <motion.button
                  key={t.taskId}
                  type="button"
                  whileHover={reducedMotion ? undefined : { scale: 1.05 }}
                  whileTap={reducedMotion ? undefined : { scale: 0.96 }}
                  onClick={() => onInspectTask(t)}
                  title={`${t.taskId} · ${t.state}${t.workerId ? ` · ${t.workerId}` : ''}`}
                  style={{
                    padding: '4px 8px',
                    borderRadius: '8px',
                    border: `1px solid ${
                      t.state === 'completed'
                        ? 'var(--status-success)'
                        : t.state === 'failed'
                          ? 'var(--status-error)'
                          : t.state === 'leased'
                            ? 'var(--accent-primary)'
                            : 'var(--border-primary)'
                    }`,
                    backgroundColor: 'var(--bg-sunken)',
                    color: 'var(--text-primary)',
                    fontSize: '10.5px',
                    fontFamily: 'var(--font-mono)',
                    cursor: 'pointer',
                    display: 'inline-flex',
                    alignItems: 'center',
                    gap: '4px',
                  }}
                >
                  {t.state === 'completed' ? (
                    <CheckCircle2 size={10} color="var(--status-success)" />
                  ) : t.state === 'failed' ? (
                    <AlertTriangle size={10} color="var(--status-error)" />
                  ) : (
                    <Clock size={10} color="var(--accent-primary)" />
                  )}
                  <span>{t.taskId.replace(/^.*_/, '#')}</span>
                  {t.workerId && (
                    <span style={{ color: 'var(--text-subtle)' }}>·{t.workerId}</span>
                  )}
                </motion.button>
              ))}
              {job.tasks.length > 12 && (
                <span className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)', alignSelf: 'center' }}>
                  +{job.tasks.length - 12} more
                </span>
              )}
            </div>
          </div>

          {/* Node 4: Result Aggregation */}
          <div
            style={{
              padding: '12px',
              borderRadius: '12px',
              border: `1px solid ${job.state === 'completed' ? 'var(--status-success)' : 'var(--border-primary)'}`,
              backgroundColor: 'var(--bg-elevated)',
              display: 'flex',
              flexDirection: 'column',
              gap: '6px',
            }}
          >
            <div style={{ display: 'flex', alignItems: 'center', gap: '6px', fontSize: '11px', color: 'var(--accent-primary)' }} className="font-mono">
              <Database size={13} /> 04 · AGGREGATION
            </div>
            <div className="font-mono" style={{ fontSize: '14px', fontWeight: 700 }}>
              {job.state === 'completed' && job.primeCount !== undefined
                ? `${job.primeCount.toLocaleString()} primes`
                : isTerminal
                  ? job.state.toUpperCase()
                  : `${job.progress.completedTasks}/${job.progress.totalTasks} accepted`}
            </div>
            <StatusIndicator tone={stateToTone(job.state)}>
              {job.state.toUpperCase()}
            </StatusIndicator>
          </div>
        </div>
      )}
    </section>
  );
};
