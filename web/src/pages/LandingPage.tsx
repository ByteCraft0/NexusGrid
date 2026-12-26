import React, { useEffect, useRef, useState } from 'react';
import { Link } from 'react-router-dom';
import { AnimatePresence, motion, useScroll, useTransform } from 'motion/react';
import {
  ArrowLeft,
  ArrowRight,
  ChevronDown,
  ChevronUp,
  Copy,
  Play,
  RotateCcw,
  Sun,
  Moon,
  Terminal,
  Shield,
  Database,
  Cpu,
  GitBranch,
} from 'lucide-react';
import { useTheme } from '../app/themeHooks';
import { NexusGridLogo, NexusGridMark } from '../components/Logo';
import { AnimatedCheckmark, Badge, Button, Card, DecodeText } from '../components/UI';
import './LandingPage.css';

const LAYERS = [
  {
    id: '01',
    title: 'Client Applications',
    sub: 'Job Submission & Idempotency',
    desc: 'Clients connect via Go CLI, Python SDK, or typed gRPC using mutual TLS certificates (nexusgrid://client/<id>). Each job carries validated parameters and an optional request_id to prevent duplicate execution on retries.',
    tags: ['PARTITION: Bounded tasks', 'DISTRIBUTE: Slot leases', 'AGGREGATE: Accepted outputs'],
  },
  {
    id: '02',
    title: 'Controller Authority',
    sub: 'Partitioning & gRPC RBAC',
    desc: 'The Go controller enforces fail-closed gRPC authorization, deterministic workload partitioning, and advisory-lock authority fencing in PostgreSQL.',
    tags: ['mTLS URI SAN', 'Fail-closed RBAC', 'Advisory-lock epoch'],
  },
  {
    id: '03',
    title: 'Pull-Based Scheduler',
    sub: 'Slot-Aware Task Dispatch',
    desc: 'Workers pull compatible tasks only when they have free execution slots. Leases are bounded by hard deadlines and renewed via explicit heartbeats.',
    tags: ['No blind push', 'Slot-bounded', 'Deadline fencing'],
  },
  {
    id: '04',
    title: 'Worker Nodes',
    sub: 'Parallel Execution & Heartbeats',
    desc: 'Independently authenticated workers (nexusgrid://worker/<id>) execute typed workloads concurrently across isolated slots and report typed results.',
    tags: ['Principal isolation', 'Concurrent slots', 'Typed results'],
  },
  {
    id: '05',
    title: 'PostgreSQL Persistence',
    sub: 'ACID State & Result Aggregation',
    desc: 'Jobs, tasks, attempts, and worker sessions are persisted transactionally in PostgreSQL, surviving controller restarts and worker crashes.',
    tags: ['ACID transactions', 'Crash recovery', 'Schema migrations'],
  },
];

const DEMO_TASKS = [
  { id: 'task_01', range: '1 .. 25,000', worker: 'worker-01', primes: 2762 },
  { id: 'task_02', range: '25,001 .. 50,000', worker: 'worker-02', primes: 2371 },
  { id: 'task_03', range: '50,001 .. 75,000', worker: 'worker-03', primes: 2260 },
  { id: 'task_04', range: '75,001 .. 100,000', worker: 'worker-04', primes: 2199 },
];

const CODE_EXAMPLES: Record<'cli' | 'python' | 'proto', { label: string; code: string }> = {
  cli: {
    label: 'terminal · nexus submit',
    code: `$ nexus submit --controller 127.0.0.1:9090 \\
  --workload count_primes_v1 \\
  --start 1 --end 100000 --chunk-size 25000 \\
  --request-id req_demo_primes_01 --wait

job_id:     job_000001
state:      completed
tasks:      4 / 4
prime_count: 9592`,
  },
  python: {
    label: 'python · nexusgrid-sdk',
    code: `from nexusgrid import NexusGridClient, TLSConfig

with NexusGridClient("127.0.0.1:9090", tls=TLSConfig(...)) as client:
    job = client.submit_count_primes(1, 100_000, chunk_size=25_000)
    done = client.wait_for_job(job.job_id, timeout=30.0)
    print("Primes:", done.prime_count)  # 9592`,
  },
  proto: {
    label: 'api/nexus/v1/job_service.proto',
    code: `service JobService {
  rpc SubmitJob(SubmitJobRequest) returns (SubmitJobResponse);
  rpc GetJob(GetJobRequest) returns (GetJobResponse);
  rpc CancelJob(CancelJobRequest) returns (CancelJobResponse);
  rpc ListJobs(ListJobsRequest) returns (ListJobsResponse);
}`,
  },
};

const CAPABILITIES = [
  {
    id: 'parallel',
    title: 'Parallel workload execution',
    desc: 'Deterministic partitioning splits numerical ranges into bounded tasks executed concurrently across worker slots.',
    meta: 'PARTITION · SLOT-BOUNDED',
    icon: Cpu,
    color: 'var(--accent-primary)',
  },
  {
    id: 'durable',
    title: 'Durable PostgreSQL state',
    desc: 'Jobs, tasks, attempts, and aggregated results survive controller crashes inside transactional PostgreSQL tables.',
    meta: 'ACID · CRASH RECOVERY',
    icon: Database,
    color: 'var(--accent-secondary)',
  },
  {
    id: 'mtls',
    title: 'Mutual TLS & principal isolation',
    desc: 'Clients, workers, and read-only observers authenticate with X.509 mTLS certificates and URI SAN RBAC.',
    meta: 'X.509 · URI SAN RBAC',
    icon: Shield,
    color: 'var(--accent-primary)',
  },
];

const SectionBoundary: React.FC<{ label: string }> = ({ label }) => {
  const { reducedMotion } = useTheme();
  return (
    <div className="section-boundary" aria-hidden="true">
      <svg
        width="100%"
        height="36"
        viewBox="0 0 1280 36"
        preserveAspectRatio="none"
        style={{ position: 'absolute', inset: 0 }}
      >
        <line x1="0" y1="18" x2="1280" y2="18" stroke="var(--border-primary)" strokeWidth="1" strokeDasharray="6 6" />
        {/* Grid pixel markers */}
        {[160, 420, 640, 860, 1120].map((x) => (
          <rect key={x} x={x - 2} y="16" width="4" height="4" fill="var(--border-primary)" />
        ))}
        {/* Animated routing packet */}
        {!reducedMotion && (
          <motion.rect
            y="15"
            width="28"
            height="6"
            rx="1"
            fill="var(--accent-primary)"
            initial={{ x: -40, opacity: 0.2 }}
            whileInView={{ x: 1300, opacity: [0.2, 0.9, 0.2] }}
            viewport={{ once: false, amount: 0.2 }}
            transition={{ duration: 2.2, ease: 'easeInOut' }}
          />
        )}
      </svg>
      <span
        className="font-mono"
        style={{
          position: 'relative',
          zIndex: 1,
          padding: '2px 10px',
          fontSize: '10px',
          letterSpacing: '0.1em',
          color: 'var(--text-muted)',
          backgroundColor: 'var(--bg-canvas)',
          border: '1px solid var(--border-subtle)',
          borderRadius: '2px',
        }}
      >
        {label}
      </span>
    </div>
  );
};

export const LandingPage: React.FC = () => {
  const { theme, toggleTheme, reducedMotion } = useTheme();
  const [scrolled, setScrolled] = useState(false);
  const [activeLayer, setActiveLayer] = useState(0);
  const [layerExpanded, setLayerExpanded] = useState(false);
  const [activeCap, setActiveCap] = useState(1);
  const [demoStep, setDemoStep] = useState<number>(4); // 0..4 (4 = all done)
  const [codeTab, setCodeTab] = useState<'cli' | 'python' | 'proto'>('cli');
  const [copied, setCopied] = useState(false);
  const capSwipeRef = useRef<number | null>(null);

  // Scroll-linked transitions (normal document scroll, non-blocking)
  // 1. Fullscreen takeover: expands from inset framed stage to full-bleed 100vw
  const takeoverRef = useRef<HTMLDivElement | null>(null);
  const { scrollYProgress: takeoverProgress } = useScroll({
    target: takeoverRef,
    offset: ['start 92%', 'start 25%'],
  });
  const takeoverClip = useTransform(
    takeoverProgress,
    [0, 1],
    ['inset(0px 36px round 10px)', 'inset(0px 0px round 0px)'],
  );
  const takeoverScale = useTransform(takeoverProgress, [0, 1], [0.95, 1]);

  // 2. Typography zoom: focal display headline scales cleanly on scroll
  const typoRef = useRef<HTMLElement | null>(null);
  const { scrollYProgress: typoProgress } = useScroll({
    target: typoRef,
    offset: ['start 90%', 'center 40%'],
  });
  const typoScale = useTransform(typoProgress, [0, 0.7, 1], [0.84, 1.04, 1]);
  const typoOpacity = useTransform(typoProgress, [0, 0.5, 1], [0.4, 1, 1]);

  // 3. Push-back effect: outgoing demo section recedes as Fault Tolerance rises over it
  const pushBackRef = useRef<HTMLElement | null>(null);
  const { scrollYProgress: pushBackProgress } = useScroll({
    target: pushBackRef,
    offset: ['start start', 'end start'],
  });
  const pushBackScale = useTransform(pushBackProgress, [0, 1], [1, 0.93]);
  const pushBackOpacity = useTransform(pushBackProgress, [0, 1], [1, 0.45]);
  const pushBackY = useTransform(pushBackProgress, [0, 1], [0, 28]);

  useEffect(() => {
    const onScroll = () => setScrolled(window.scrollY > 40);
    window.addEventListener('scroll', onScroll, { passive: true });
    return () => window.removeEventListener('scroll', onScroll);
  }, []);

  const runDemo = () => {
    if (reducedMotion) {
      setDemoStep(4);
      return;
    }
    setDemoStep(0);
    [1, 2, 3, 4].forEach((step, idx) => {
      window.setTimeout(() => setDemoStep(step), (idx + 1) * 320);
    });
  };

  const handleCopy = async () => {
    try {
      await navigator.clipboard.writeText(CODE_EXAMPLES[codeTab].code);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1800);
    } catch {
      // clipboard unavailable
    }
  };

  const aggregated = DEMO_TASKS.slice(0, demoStep).reduce((acc, t) => acc + t.primes, 0);

  return (
    <div className="landing-root">
      {/* Top Navigation */}
      <header className={`landing-nav ${scrolled ? 'scrolled' : ''}`}>
        <div style={{ display: 'flex', alignItems: 'center', gap: '12px' }}>
          <NexusGridLogo />
          <span className="landing-nav-hide-mobile">
            <Badge tone="neutral">ILLUSTRATIVE OVERVIEW</Badge>
          </span>
        </div>

        <nav aria-label="Primary navigation" style={{ display: 'flex', alignItems: 'center', gap: '10px' }}>
          <a href="#architecture" className="landing-nav-link landing-nav-hide-mobile">
            Architecture
          </a>
          <a
            href="https://github.com/ByteCraft0/NexusGrid"
            target="_blank"
            rel="noreferrer"
            className="landing-nav-link landing-nav-hide-mobile"
          >
            GitHub
          </a>
          <Button
            size="sm"
            variant="secondary"
            onClick={(e) => toggleTheme({ x: e.clientX, y: e.clientY })}
            aria-label={`Switch to ${theme === 'dark' ? 'light' : 'dark'} theme`}
          >
            {theme === 'dark' ? <Sun size={14} /> : <Moon size={14} />}
          </Button>
          <Link to="/app">
            <Button size="sm" variant="primary">
              Launch Dashboard
            </Button>
          </Link>
        </nav>
      </header>

      {/* Hero Section with 5-step non-blocking choreography */}
      <main>
      <section className="tech-grid-bg">
        <div className="landing-container">
          <div className="landing-hero">
            <div style={{ display: 'flex', flexDirection: 'column', gap: '20px' }}>
              {/* Step 1: Brand symbol reveal */}
              <motion.div
                initial={reducedMotion ? false : { opacity: 0, scale: 0.92 }}
                animate={{ opacity: 1, scale: 1 }}
                transition={{ duration: 0.22 }}
                style={{ display: 'inline-flex', alignItems: 'center', gap: '10px' }}
              >
                <NexusGridMark size={20} />
                <span
                  className="font-mono"
                  style={{ fontSize: '11px', letterSpacing: '0.08em', color: 'var(--text-muted)' }}
                >
                  NEXUSGRID · DISTRIBUTED EXECUTION ENGINE
                </span>
              </motion.div>

              {/* Step 2: Headline reveal + brief text decode */}
              <h1
                className="font-display"
                style={{
                  fontSize: 'clamp(34px, 4.6vw, 56px)',
                  lineHeight: 1.06,
                  letterSpacing: '-0.03em',
                  fontWeight: 700,
                }}
              >
                <DecodeText text="Compute beyond a single machine." />
              </h1>

              <p style={{ fontSize: '16px', lineHeight: '24px', color: 'var(--text-muted)', maxWidth: '520px', margin: 0 }}>
                Distribute workloads, coordinate authenticated workers, and recover from failures with a
                fault-tolerant execution engine.
              </p>

              {/* Step 5: Primary CTAs */}
              <motion.div
                initial={reducedMotion ? false : { opacity: 0, y: 6 }}
                animate={{ opacity: 1, y: 0 }}
                transition={{ duration: 0.18, delay: reducedMotion ? 0 : 0.45 }}
                style={{ display: 'flex', flexWrap: 'wrap', gap: '12px' }}
              >
                <Link to="/app">
                  <Button size="lg" variant="primary">
                    Launch Dashboard <ArrowRight size={16} />
                  </Button>
                </Link>
                <a href="#quickstart">
                  <Button size="lg" variant="secondary">
                    Explore Quick-Start
                  </Button>
                </a>
              </motion.div>

              <div
                style={{
                  display: 'grid',
                  gridTemplateColumns: 'repeat(3, minmax(0, 1fr))',
                  gap: '12px',
                  paddingTop: '14px',
                  borderTop: '1px solid var(--border-primary)',
                }}
              >
                <div>
                  <div className="font-mono" style={{ fontSize: '10px', color: 'var(--text-muted)' }}>
                    STATE STORE
                  </div>
                  <div style={{ fontSize: '13px', fontWeight: 500 }}>PostgreSQL / Memory</div>
                </div>
                <div>
                  <div className="font-mono" style={{ fontSize: '10px', color: 'var(--text-muted)' }}>
                    TRANSPORT
                  </div>
                  <div style={{ fontSize: '13px', fontWeight: 500 }}>gRPC + mTLS (TLS 1.2+)</div>
                </div>
                <div>
                  <div className="font-mono" style={{ fontSize: '10px', color: 'var(--text-muted)' }}>
                    FAILOVER
                  </div>
                  <div style={{ fontSize: '13px', fontWeight: 500 }}>Lease Recovery</div>
                </div>
              </div>
            </div>

            {/* Steps 3 & 4: Conceptual Topology Illustration */}
            <div>
            <Card brackets style={{ padding: '20px' }}>
              <div
                style={{
                  display: 'flex',
                  justifyContent: 'space-between',
                  marginBottom: '12px',
                }}
              >
                <span className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)' }}>
                  CONCEPTUAL TOPOLOGY · ILLUSTRATIVE
                </span>
                <span className="font-mono" style={{ fontSize: '11px', color: 'var(--accent-primary)' }}>
                  nexusgrid:// URI SAN
                </span>
              </div>
              <svg viewBox="0 0 460 270" width="100%" role="img" aria-label="Illustrative controller and worker topology">
                {/* Animated edges */}
                <motion.line
                  x1="100"
                  y1="125"
                  x2="195"
                  y2="125"
                  stroke="var(--accent-primary)"
                  strokeWidth="1.5"
                  strokeDasharray="4 4"
                  initial={reducedMotion ? false : { pathLength: 0 }}
                  animate={{ pathLength: 1 }}
                  transition={{ duration: 0.35, delay: 0.35 }}
                />
                {[42, 98, 154, 210].map((wy, idx) => (
                  <motion.line
                    key={wy}
                    x1="285"
                    y1="125"
                    x2="335"
                    y2={wy + 16}
                    stroke={idx === 3 ? 'var(--border-primary)' : 'var(--accent-secondary)'}
                    strokeWidth="1.5"
                    strokeDasharray="4 4"
                    initial={reducedMotion ? false : { pathLength: 0 }}
                    animate={{ pathLength: 1 }}
                    transition={{ duration: 0.25, delay: 0.4 + idx * 0.05 }}
                  />
                ))}
                <line x1="240" y1="158" x2="240" y2="205" stroke="var(--border-primary)" strokeWidth="1.5" strokeDasharray="3 3" />

                {/* Client node */}
                <rect x="16" y="96" width="84" height="58" rx="4" fill="var(--bg-elevated)" stroke="var(--border-primary)" />
                <text x="58" y="121" textAnchor="middle" fill="var(--text-primary)" fontSize="11" fontFamily="Geist Mono, monospace">
                  CLIENT
                </text>
                <text x="58" y="138" textAnchor="middle" fill="var(--text-muted)" fontSize="9" fontFamily="Geist Mono, monospace">
                  SDK / CLI
                </text>

                {/* Controller node */}
                <rect x="195" y="92" width="90" height="66" rx="4" fill="var(--accent-primary-container)" stroke="var(--accent-primary)" />
                <text x="240" y="118" textAnchor="middle" fill="var(--accent-primary)" fontSize="11" fontWeight="600" fontFamily="Geist Mono, monospace">
                  CONTROLLER
                </text>
                <text x="240" y="135" textAnchor="middle" fill="var(--text-primary)" fontSize="9" fontFamily="Geist Mono, monospace">
                  Scheduler
                </text>

                {/* Postgres node */}
                <rect x="188" y="205" width="104" height="46" rx="4" fill="var(--bg-elevated)" stroke="var(--border-primary)" />
                <text x="240" y="226" textAnchor="middle" fill="var(--accent-secondary)" fontSize="10" fontFamily="Geist Mono, monospace">
                  POSTGRESQL
                </text>
                <text x="240" y="241" textAnchor="middle" fill="var(--text-muted)" fontSize="9" fontFamily="Geist Mono, monospace">
                  Durable State
                </text>

                {/* Worker nodes */}
                {[
                  { y: 26, id: 'worker-01', sub: 'task_01 · BUSY', active: true },
                  { y: 82, id: 'worker-02', sub: 'task_02 · BUSY', active: true },
                  { y: 138, id: 'worker-03', sub: 'task_03 · BUSY', active: true },
                  { y: 194, id: 'worker-04', sub: 'IDLE · 4 slots', active: false },
                ].map((w, idx) => (
                  <motion.g
                    key={w.id}
                    initial={reducedMotion ? false : { opacity: 0, x: 8 }}
                    animate={{ opacity: 1, x: 0 }}
                    transition={{ duration: 0.2, delay: 0.25 + idx * 0.04 }}
                  >
                    <rect
                      x="335"
                      y={w.y}
                      width="112"
                      height="38"
                      rx="4"
                      fill="var(--bg-elevated)"
                      stroke={w.active ? 'var(--accent-primary)' : 'var(--border-primary)'}
                    />
                    <text x="345" y={w.y + 16} fill="var(--text-primary)" fontSize="10" fontFamily="Geist Mono, monospace">
                      {w.id}
                    </text>
                    <text x="345" y={w.y + 30} fill={w.active ? 'var(--accent-primary)' : 'var(--text-muted)'} fontSize="9" fontFamily="Geist Mono, monospace">
                      {w.sub}
                    </text>
                  </motion.g>
                ))}
              </svg>
            </Card>
            </div>
          </div>
        </div>
        <div className="section-seamless-blend" aria-hidden="true" />
      </section>

      <SectionBoundary label="01 -> 02 · CONTROL PLANE BUS" />

      {/* 02 · System Architecture (Fullscreen Takeover + Typography Zoom + Expanding Panel + Shared Elements) */}
      <div ref={takeoverRef} style={{ backgroundColor: 'var(--bg-canvas)' }}>
        <motion.section
          id="architecture"
          ref={typoRef}
          className="landing-section landing-section-tinted takeover-stage"
          style={
            reducedMotion
              ? { position: 'relative', overflow: 'hidden' }
              : {
                  position: 'relative',
                  overflow: 'hidden',
                  clipPath: takeoverClip,
                  scale: takeoverScale,
                  transformOrigin: 'center top',
                }
          }
        >
        <div className="landing-container" style={{ position: 'relative', zIndex: 1 }}>
          <div className="font-mono" style={{ fontSize: '11px', color: 'var(--accent-primary)', marginBottom: '8px' }}>
            02 · SYSTEM ARCHITECTURE
          </div>
          <motion.h2
            className="font-display"
            style={{
              fontSize: 'clamp(24px, 3vw, 34px)',
              fontWeight: 600,
              marginBottom: '24px',
              transformOrigin: 'left center',
              scale: reducedMotion ? 1 : typoScale,
              opacity: reducedMotion ? 1 : typoOpacity,
            }}
          >
            Five coordinated layers from submission to durable aggregation.
          </motion.h2>

          <div className="arch-grid">
            <div style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
              {LAYERS.map((layer, idx) => {
                const selected = idx === activeLayer;
                return (
                  <button
                    key={layer.id}
                    onClick={() => setActiveLayer(idx)}
                    style={{
                      position: 'relative',
                      textAlign: 'left',
                      padding: '14px 16px',
                      borderRadius: '4px',
                      border: `1px solid ${selected ? 'var(--accent-primary)' : 'var(--border-primary)'}`,
                      backgroundColor: selected ? 'var(--bg-elevated)' : 'var(--bg-canvas)',
                      cursor: 'pointer',
                      display: 'flex',
                      alignItems: 'center',
                      justifyContent: 'space-between',
                    }}
                  >
                    {selected && !reducedMotion && (
                      <motion.span
                        layoutId="arch-layer-indicator"
                        transition={{ duration: 0.2, ease: [0.22, 1, 0.36, 1] }}
                        style={{
                          position: 'absolute',
                          left: 0,
                          top: '6px',
                          bottom: '6px',
                          width: '3px',
                          borderRadius: '2px',
                          backgroundColor: 'var(--accent-primary)',
                        }}
                      />
                    )}
                    <div>
                      <div className="font-mono" style={{ fontSize: '11px', color: selected ? 'var(--accent-primary)' : 'var(--text-muted)' }}>
                        {layer.id} · {layer.title.toUpperCase()}
                      </div>
                      <div style={{ fontSize: '14px', fontWeight: 600, color: 'var(--text-primary)', marginTop: '2px' }}>
                        {layer.sub}
                      </div>
                    </div>
                    <ArrowRight size={15} color={selected ? 'var(--accent-primary)' : 'var(--text-muted)'} />
                  </button>
                );
              })}
            </div>

            <Card brackets style={{ display: 'flex', flexDirection: 'column', justifyContent: 'space-between', padding: '24px' }}>
              <motion.div
                key={LAYERS[activeLayer]!.id}
                initial={reducedMotion ? false : { opacity: 0, y: 6 }}
                animate={{ opacity: 1, y: 0 }}
                transition={{ duration: 0.16 }}
              >
                <div>
                  <div className="font-mono" style={{ fontSize: '11px', color: 'var(--accent-primary)', marginBottom: '10px' }}>
                    LAYER {LAYERS[activeLayer]!.id} · {LAYERS[activeLayer]!.title.toUpperCase()}
                  </div>
                  <h3 className="font-display" style={{ fontSize: '22px', fontWeight: 600, marginBottom: '12px' }}>
                    {LAYERS[activeLayer]!.sub}
                  </h3>
                  <p style={{ fontSize: '14px', lineHeight: '22px', color: 'var(--text-muted)', margin: 0 }}>
                    {LAYERS[activeLayer]!.desc}
                  </p>
                </div>

                <div style={{ display: 'flex', flexWrap: 'wrap', gap: '8px', marginTop: '20px' }}>
                  {LAYERS[activeLayer]!.tags.map((tag) => (
                    <Badge key={tag} tone="neutral">
                      {tag}
                    </Badge>
                  ))}
                </div>

                <div style={{ marginTop: '20px', borderTop: '1px solid var(--border-subtle)', paddingTop: '14px' }}>
                  <Button
                    size="sm"
                    variant="secondary"
                    aria-expanded={layerExpanded}
                    onClick={() => setLayerExpanded((v) => !v)}
                  >
                    {layerExpanded ? <ChevronUp size={14} /> : <ChevronDown size={14} />}
                    {layerExpanded ? 'Collapse Layer Internals' : 'Expand Layer Internals'}
                  </Button>

                  <AnimatePresence initial={false}>
                    {layerExpanded && (
                      <motion.div
                        initial={reducedMotion ? false : { opacity: 0, height: 0 }}
                        animate={{ opacity: 1, height: 'auto' }}
                        exit={reducedMotion ? undefined : { opacity: 0, height: 0 }}
                        transition={{ duration: reducedMotion ? 0 : 0.22, ease: [0.22, 1, 0.36, 1] }}
                        style={{ overflow: 'hidden' }}
                      >
                        <div
                          className="font-mono"
                          style={{
                            marginTop: '12px',
                            padding: '12px',
                            borderRadius: '4px',
                            border: '1px solid var(--border-subtle)',
                            backgroundColor: 'var(--bg-canvas)',
                            fontSize: '12px',
                            lineHeight: '20px',
                            color: 'var(--text-muted)',
                          }}
                        >
                          <div style={{ color: 'var(--accent-primary)', marginBottom: '4px' }}>
                            BOUNDARY CONTRACT · LAYER {LAYERS[activeLayer]!.id}
                          </div>
                          <div>• AuthN/AuthZ: X.509 mTLS (TLS 1.2+) with URI SAN enforcement</div>
                          <div>• Persistence: PostgreSQL transactional state + advisory-lock epoch</div>
                          <div>• Recovery: Deterministic lease deadline fencing on controller restart</div>
                        </div>
                      </motion.div>
                    )}
                  </AnimatePresence>
                </div>
              </motion.div>
            </Card>
          </div>
        </div>
        </motion.section>
      </div>
      <div className="section-seamless-blend-reverse" aria-hidden="true" />

      {/* 03 · Core Capabilities (Depth-aware Carousel) */}
      <section className="landing-section">
        <div className="landing-container">
          <div style={{ display: 'flex', flexWrap: 'wrap', justifyContent: 'space-between', alignItems: 'flex-end', gap: '20px', marginBottom: '28px' }}>
            <div>
              <div className="font-mono" style={{ fontSize: '11px', color: 'var(--accent-primary)', marginBottom: '8px' }}>
                03 · CORE CAPABILITIES
              </div>
              <h2 className="font-display" style={{ fontSize: 'clamp(24px, 3vw, 32px)', fontWeight: 600 }}>
                Built for predictable distributed compute.
              </h2>
            </div>
            <div style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
              <Button
                size="sm"
                variant="secondary"
                aria-label="Previous capability"
                onClick={() => setActiveCap((c) => (c - 1 + CAPABILITIES.length) % CAPABILITIES.length)}
              >
                <ArrowLeft size={14} />
              </Button>
              <div style={{ display: 'flex', gap: '6px' }} role="tablist" aria-label="Capabilities">
                {CAPABILITIES.map((cap, idx) => (
                  <button
                    key={cap.id}
                    type="button"
                    role="tab"
                    aria-selected={activeCap === idx}
                    aria-label={cap.title}
                    onClick={() => setActiveCap(idx)}
                    style={{
                      width: activeCap === idx ? '20px' : '8px',
                      height: '8px',
                      borderRadius: '9999px',
                      border: 'none',
                      padding: 0,
                      cursor: 'pointer',
                      backgroundColor: activeCap === idx ? 'var(--accent-primary)' : 'var(--border-primary)',
                      transition: reducedMotion ? 'none' : 'width 180ms var(--ease-out), background-color 180ms var(--ease-out)',
                    }}
                  />
                ))}
              </div>
              <Button
                size="sm"
                variant="secondary"
                aria-label="Next capability"
                onClick={() => setActiveCap((c) => (c + 1) % CAPABILITIES.length)}
              >
                <ArrowRight size={14} />
              </Button>
            </div>
          </div>

          <div
            className="carousel-depth-stage"
            tabIndex={0}
            aria-label="Core capabilities carousel"
            onKeyDown={(e) => {
              if (e.key === 'ArrowLeft') {
                e.preventDefault();
                setActiveCap((c) => (c - 1 + CAPABILITIES.length) % CAPABILITIES.length);
              } else if (e.key === 'ArrowRight') {
                e.preventDefault();
                setActiveCap((c) => (c + 1) % CAPABILITIES.length);
              }
            }}
            onPointerDown={(e) => {
              capSwipeRef.current = e.clientX;
            }}
            onPointerUp={(e) => {
              if (capSwipeRef.current === null) return;
              const dx = e.clientX - capSwipeRef.current;
              capSwipeRef.current = null;
              if (Math.abs(dx) > 40) {
                setActiveCap((c) =>
                  dx < 0 ? (c + 1) % CAPABILITIES.length : (c - 1 + CAPABILITIES.length) % CAPABILITIES.length,
                );
              }
            }}
          >
            {CAPABILITIES.map((cap, idx) => {
              const isCenter = idx === activeCap;
              const Icon = cap.icon;
              return (
                <div
                  key={cap.id}
                  onClick={() => setActiveCap(idx)}
                  className="carousel-depth-card"
                  data-carousel-active={isCenter ? 'true' : 'false'}
                  style={{
                    transform: reducedMotion
                      ? 'none'
                      : isCenter
                        ? 'scale(1) translateY(0)'
                        : 'scale(0.93) translateY(6px)',
                    opacity: 1,
                    filter: reducedMotion || isCenter ? 'none' : 'blur(0.6px)',
                    zIndex: isCenter ? 2 : 1,
                  }}
                >
                  <Card
                    brackets={isCenter}
                    style={{
                      height: '100%',
                      borderColor: isCenter ? 'var(--accent-primary)' : 'var(--border-subtle)',
                      backgroundColor: isCenter ? 'var(--bg-surface)' : 'var(--bg-canvas)',
                      boxShadow: isCenter ? '0 10px 28px rgba(0, 0, 0, 0.24)' : 'none',
                    }}
                  >
                    <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                      <Icon size={18} color={cap.color} />
                      <span className="font-mono" style={{ fontSize: '10px', color: isCenter ? 'var(--accent-primary)' : 'var(--text-muted)' }}>
                        {cap.meta}
                      </span>
                    </div>
                    <h3 className="font-display" style={{ fontSize: '16px', fontWeight: 600, margin: '10px 0 6px' }}>
                      {cap.title}
                    </h3>
                    <p style={{ fontSize: '13px', color: 'var(--text-muted)', margin: 0 }}>
                      {cap.desc}
                    </p>
                  </Card>
                </div>
              );
            })}
          </div>
        </div>
      </section>

      <SectionBoundary label="03 -> 04 · DETERMINISTIC PARTITIONING" />

      {/* Interactive count_primes_v1 Demonstration (Push-back outgoing section) */}
      <motion.section
        ref={pushBackRef}
        className="landing-section landing-section-tinted"
        style={
          reducedMotion
            ? undefined
            : {
                scale: pushBackScale,
                opacity: pushBackOpacity,
                y: pushBackY,
                transformOrigin: 'center top',
              }
        }
      >
        <div className="landing-container">
          <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: '12px', marginBottom: '20px' }}>
            <div>
              <Badge tone="warning">DEMONSTRATION DATA · NOT LIVE TELEMETRY</Badge>
              <h2 className="font-display" style={{ fontSize: 'clamp(22px, 3vw, 30px)', fontWeight: 600, marginTop: '10px' }}>
                Watch count_primes_v1 partition & aggregate.
              </h2>
            </div>
            <Button variant="primary" size="sm" onClick={runDemo}>
              {demoStep < 4 ? <RotateCcw size={14} /> : <Play size={14} />}
              Replay Simulation
            </Button>
          </div>

          <Card>
            <div className="demo-grid">
              <div style={{ display: 'flex', flexDirection: 'column', justifyContent: 'space-between', gap: '16px', borderRight: '1px solid var(--border-subtle)', paddingRight: '16px' }}>
                <div className="font-mono" style={{ fontSize: '12px', lineHeight: '22px' }}>
                  <div style={{ color: 'var(--text-muted)', fontSize: '11px', marginBottom: '6px' }}>
                    1. JOB PARAMETERS (DEMO)
                  </div>
                  <div>workload: <span style={{ color: 'var(--accent-primary)' }}>count_primes_v1</span></div>
                  <div>range: 1 .. 100,000</div>
                  <div>chunk_size: 25,000</div>
                  <div>tasks: 4 partitions</div>
                </div>
                <div style={{ borderTop: '1px solid var(--border-subtle)', paddingTop: '12px' }}>
                  <div className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)' }}>
                    AGGREGATED RESULT
                  </div>
                  <div className="font-display tabular-nums" style={{ fontSize: '26px', fontWeight: 700, color: 'var(--accent-primary)' }}>
                    {aggregated.toLocaleString()} primes
                  </div>
                </div>
              </div>

              <div>
                <div className="font-mono" style={{ fontSize: '11px', color: 'var(--text-muted)', marginBottom: '10px' }}>
                  2. PARTITIONED TASK EXECUTION (DEMO)
                </div>
                <div className="demo-tasks-grid">
                  {DEMO_TASKS.map((task, idx) => {
                    const done = idx < demoStep;
                    return (
                      <div
                        key={task.id}
                        style={{
                          padding: '12px',
                          borderRadius: '4px',
                          border: `1px solid ${done ? 'var(--accent-primary)' : 'var(--border-primary)'}`,
                          backgroundColor: 'var(--bg-canvas)',
                          transition: 'border-color 180ms ease-out',
                        }}
                      >
                        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                          <span className="font-mono" style={{ fontSize: '12px', fontWeight: 600 }}>
                            {task.id} · [{task.range}]
                          </span>
                          <Badge tone={done ? 'success' : 'neutral'}>{done ? 'DONE' : 'QUEUED'}</Badge>
                        </div>
                        <div className="font-mono" style={{ fontSize: '12px', color: 'var(--text-muted)', marginTop: '6px' }}>
                          {task.worker} → {done ? `${task.primes.toLocaleString()} primes` : 'pending'}
                        </div>
                      </div>
                    );
                  })}
                </div>
              </div>
            </div>
          </Card>
        </div>
      </motion.section>

      {/* 04 · Fault Tolerance & Lease Recovery */}
      <section className="landing-section" style={{ position: 'relative', zIndex: 2, backgroundColor: 'var(--bg-canvas)', boxShadow: '0 -18px 42px rgba(0, 0, 0, 0.28)' }}>
        <div className="landing-container">
          <div className="font-mono" style={{ fontSize: '11px', color: 'var(--accent-primary)', marginBottom: '8px' }}>
            04 · FAULT TOLERANCE & LEASE RECOVERY
          </div>
          <h2 className="font-display" style={{ fontSize: 'clamp(22px, 3vw, 28px)', fontWeight: 600, marginBottom: '18px' }}>
            When a worker drops, tasks re-lease cleanly.
          </h2>
          <div className="recovery-strip">
            <Card style={{ borderColor: 'rgba(239, 68, 68, 0.45)' }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', marginBottom: '6px' }}>
                <span className="font-mono" style={{ fontSize: '12px' }}>worker-02</span>
                <Badge tone="error">EXPIRED</Badge>
              </div>
              <div style={{ fontSize: '13px', color: 'var(--text-muted)' }}>
                Heartbeat missed after 15s lease timeout on Attempt #1.
              </div>
            </Card>
            <Card style={{ borderColor: 'rgba(245, 158, 11, 0.45)' }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', marginBottom: '6px' }}>
                <span className="font-mono" style={{ fontSize: '12px' }}>controller</span>
                <Badge tone="warning">RECOVERING</Badge>
              </div>
              <div style={{ fontSize: '13px', color: 'var(--text-muted)' }}>
                Fences stale attempt and schedules Attempt #2 in PostgreSQL.
              </div>
            </Card>
            <Card style={{ borderColor: 'rgba(16, 185, 129, 0.45)' }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', marginBottom: '6px' }}>
                <span className="font-mono" style={{ fontSize: '12px' }}>worker-04</span>
                <Badge tone="success">RECOVERED</Badge>
              </div>
              <div style={{ fontSize: '13px', color: 'var(--text-muted)' }}>
                Acquires Attempt #2, completes partition, and commits result.
              </div>
            </Card>
          </div>
        </div>
      </section>

      {/* 05 · Developer Experience */}
      <section id="quickstart" className="landing-section landing-section-tinted">
        <div className="landing-container">
          <div style={{ display: 'flex', flexWrap: 'wrap', justifyContent: 'space-between', alignItems: 'center', gap: '12px', marginBottom: '18px' }}>
            <div>
              <div className="font-mono" style={{ fontSize: '11px', color: 'var(--accent-primary)', marginBottom: '6px' }}>
                05 · DEVELOPER EXPERIENCE
              </div>
              <h2 className="font-display" style={{ fontSize: 'clamp(22px, 3vw, 28px)', fontWeight: 600 }}>
                Native CLI, Python SDK, and typed gRPC.
              </h2>
            </div>

            <div style={{ display: 'flex', gap: '6px' }}>
              {(['cli', 'python', 'proto'] as const).map((tab) => (
                <div key={tab} style={{ position: 'relative' }}>
                  <Button
                    size="sm"
                    variant={codeTab === tab ? 'primary' : 'secondary'}
                    onClick={() => setCodeTab(tab)}
                  >
                    {tab === 'cli' ? 'Go CLI' : tab === 'python' ? 'Python SDK' : 'gRPC Proto'}
                  </Button>
                  {codeTab === tab && !reducedMotion && (
                    <motion.div
                      layoutId="landing-code-tab"
                      style={{
                        position: 'absolute',
                        left: 0,
                        right: 0,
                        bottom: '-4px',
                        height: '2px',
                        backgroundColor: 'var(--accent-primary)',
                        borderRadius: '2px',
                      }}
                    />
                  )}
                </div>
              ))}
            </div>
          </div>

          <Card style={{ padding: 0, overflow: 'hidden' }}>
            <div
              style={{
                padding: '10px 14px',
                borderBottom: '1px solid var(--border-primary)',
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
                backgroundColor: 'var(--bg-elevated)',
              }}
            >
              <span className="font-mono" style={{ fontSize: '12px', color: 'var(--text-muted)', display: 'inline-flex', alignItems: 'center', gap: '6px' }}>
                <Terminal size={13} /> {CODE_EXAMPLES[codeTab].label}
              </span>
              <Button size="sm" variant="ghost" onClick={() => void handleCopy()}>
                {copied ? <AnimatedCheckmark size={14} /> : <Copy size={14} />}
                {copied ? 'Copied' : 'Copy'}
              </Button>
            </div>
            <pre
              className="font-mono"
              tabIndex={0}
              aria-label="Quick-start code example"
              style={{
                margin: 0,
                padding: '16px',
                fontSize: '12.5px',
                lineHeight: '20px',
                overflowX: 'auto',
                color: 'var(--text-primary)',
              }}
            >
              {CODE_EXAMPLES[codeTab].code}
            </pre>
          </Card>

          <Card style={{ marginTop: '24px', display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: '16px' }}>
            <div>
              <h3 className="font-display" style={{ fontSize: '18px', fontWeight: 600 }}>
                Ready to operate your local cluster?
              </h3>
              <p style={{ fontSize: '13px', color: 'var(--text-muted)', margin: '4px 0 0' }}>
                Start PostgreSQL, the mTLS controller, worker nodes, and the loopback gateway.
              </p>
            </div>
            <div style={{ display: 'flex', gap: '10px', alignItems: 'center' }}>
              <a href="https://github.com/ByteCraft0/NexusGrid" target="_blank" rel="noreferrer">
                <Button variant="secondary">
                  <GitBranch size={14} /> Repository
                </Button>
              </a>
              <Link to="/app">
                <Button variant="primary">
                  Launch Dashboard <ArrowRight size={15} />
                </Button>
              </Link>
            </div>
          </Card>
        </div>
      </section>
      </main>

      <footer
        style={{
          borderTop: '1px solid var(--border-primary)',
          padding: '20px 24px',
          display: 'flex',
          flexWrap: 'wrap',
          justifyContent: 'space-between',
          gap: '12px',
          fontSize: '12px',
          color: 'var(--text-muted)',
        }}
      >
        <span className="font-mono">NexusGrid · Open-Source Distributed Execution Engine</span>
        <span className="font-mono">Reduced Motion: {reducedMotion ? 'On' : 'Off'}</span>
      </footer>
    </div>
  );
};
