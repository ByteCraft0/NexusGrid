import React, { Suspense, useEffect, useRef, useState } from 'react';
import { Link } from 'react-router-dom';
import { AnimatePresence, motion } from 'motion/react';
import Lenis from 'lenis';
import 'lenis/dist/lenis.css';
import gsap from 'gsap';
import { ScrollTrigger } from 'gsap/ScrollTrigger';
import { useGSAP } from '@gsap/react';
import {
  ArrowLeft,
  ArrowRight,
  ArrowUpRight,
  ChevronDown,
  ChevronUp,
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
import { Badge, Button, Card } from '../components/UI';
import { ActionControl } from '../components/controls/ControlSystem';
import { CopyButton } from '../components/CopyButton';
import { TechnicalTooltip } from '../components/TechnicalTooltip';
import { DecryptedText } from '../components/reactbits/DecryptedText';
import { SpotlightCard } from '../components/reactbits/SpotlightCard';
import { MagneticWrapper } from '../components/reactbits/MagneticWrapper';
import { applyFaviconState } from '../utils/faviconController';
import './LandingPage.css';

if (typeof window !== 'undefined' && typeof window.matchMedia === 'function') {
  gsap.registerPlugin(ScrollTrigger, useGSAP);
} else {
  gsap.registerPlugin(useGSAP);
}

const VantaHeroBackground = React.lazy(() => import('../components/VantaHeroBackground'));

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
        {[160, 420, 640, 860, 1120].map((x) => (
          <rect key={x} x={x - 2} y="16" width="4" height="4" fill="var(--border-primary)" />
        ))}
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
  const [demoStep, setDemoStep] = useState<number>(4);
  const [codeTab, setCodeTab] = useState<'cli' | 'python' | 'proto'>('cli');
  const capSwipeRef = useRef<number | null>(null);

  const rootRef = useRef<HTMLDivElement | null>(null);
  const takeoverTriggerRef = useRef<HTMLDivElement | null>(null);
  const takeoverStageRef = useRef<HTMLElement | null>(null);
  const typoZoomRef = useRef<HTMLHeadingElement | null>(null);
  const expandingPanelRef = useRef<HTMLDivElement | null>(null);
  const pushBackRef = useRef<HTMLElement | null>(null);
  const lenisRef = useRef<Lenis | null>(null);

  // Coordinated Lenis + GSAP ScrollTrigger loop (public landing page only)
  useEffect(() => {
    const onScroll = () => setScrolled(window.scrollY > 40);
    window.addEventListener('scroll', onScroll, { passive: true });

    if (reducedMotion || typeof ResizeObserver === 'undefined') {
      return () => window.removeEventListener('scroll', onScroll);
    }

    const lenis = new Lenis({
      lerp: 0.1,
      duration: 1.1,
      smoothWheel: true,
    });
    lenisRef.current = lenis;

    lenis.on('scroll', () => {
      ScrollTrigger.update();
      setScrolled(window.scrollY > 40);
    });

    const rafTick = (time: number) => {
      lenis.raf(time * 1000);
    };
    gsap.ticker.add(rafTick);
    gsap.ticker.lagSmoothing(0);

    return () => {
      window.removeEventListener('scroll', onScroll);
      gsap.ticker.remove(rafTick);
      lenis.destroy();
      lenisRef.current = null;
    };
  }, [reducedMotion]);

  // GSAP ScrollTrigger animations for the seven section transition concepts
  useGSAP(
    () => {
      if (reducedMotion) return;

      // Concept 2: Genuine fullscreen visual takeover on Architecture section
      if (takeoverTriggerRef.current && takeoverStageRef.current) {
        gsap.fromTo(
          takeoverStageRef.current,
          { clipPath: 'inset(0px 44px round 14px)', scale: 0.96 },
          {
            clipPath: 'inset(0px 0px round 0px)',
            scale: 1,
            ease: 'none',
            scrollTrigger: {
              trigger: takeoverTriggerRef.current,
              start: 'top 90%',
              end: 'top 22%',
              scrub: true,
            },
          },
        );
      }

      // Concept 4: Typography zoom into the Capabilities section
      if (typoZoomRef.current) {
        gsap.fromTo(
          typoZoomRef.current,
          { scale: 0.88, letterSpacing: '-0.035em' },
          {
            scale: 1,
            letterSpacing: '-0.02em',
            ease: 'none',
            scrollTrigger: {
              trigger: typoZoomRef.current,
              start: 'top 92%',
              end: 'center 42%',
              scrub: true,
            },
          },
        );
      }

      // Concept 5: Scroll-linked expanding panel on interactive simulation
      if (expandingPanelRef.current) {
        gsap.fromTo(
          expandingPanelRef.current,
          { scaleX: 0.94, borderRadius: '14px' },
          {
            scaleX: 1,
            borderRadius: '6px',
            ease: 'none',
            scrollTrigger: {
              trigger: expandingPanelRef.current,
              start: 'top 88%',
              end: 'top 35%',
              scrub: true,
            },
          },
        );
      }

      // Concept 6: Push-back effect on outgoing simulation section
      if (pushBackRef.current) {
        gsap.fromTo(
          pushBackRef.current,
          { scale: 1, opacity: 1, y: 0 },
          {
            scale: 0.95,
            opacity: 0.55,
            y: 22,
            ease: 'none',
            scrollTrigger: {
              trigger: pushBackRef.current,
              start: 'bottom 85%',
              end: 'bottom 15%',
              scrub: true,
            },
          },
        );
      }
    },
    { scope: rootRef, dependencies: [reducedMotion] },
  );

  const handleAnchorClick = (e: React.MouseEvent<HTMLAnchorElement>, id: string) => {
    const el = document.querySelector(id);
    if (!el) return;
    if (lenisRef.current && !reducedMotion) {
      e.preventDefault();
      lenisRef.current.scrollTo(el as HTMLElement, { offset: -64 });
    }
  };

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

  const [scrollProgress, setScrollProgress] = useState(0);

  useEffect(() => {
    document.title = 'NexusGrid — Distributed Execution Engine';
    applyFaviconState('idle', 0);
  }, []);

  useEffect(() => {
    const updateProgress = () => {
      const doc = document.documentElement;
      const maxScroll = Math.max(1, doc.scrollHeight - window.innerHeight);
      setScrollProgress(Math.min(1, Math.max(0, window.scrollY / maxScroll)));
    };
    updateProgress();
    window.addEventListener('scroll', updateProgress, { passive: true });
    window.addEventListener('resize', updateProgress, { passive: true });
    return () => {
      window.removeEventListener('scroll', updateProgress);
      window.removeEventListener('resize', updateProgress);
    };
  }, []);

  const aggregated = DEMO_TASKS.slice(0, demoStep).reduce((acc, t) => acc + t.primes, 0);

  return (
    <div ref={rootRef} className="landing-root">
      {/* Top Navigation */}
      <header className={`landing-nav ${scrolled ? 'scrolled' : ''}`}>
        <div style={{ display: 'flex', alignItems: 'center', gap: '12px' }}>
          <NexusGridLogo />
          <span className="landing-nav-hide-mobile">
            <Badge tone="neutral">DISTRIBUTED ENGINE</Badge>
          </span>
        </div>

        <nav aria-label="Primary navigation" style={{ display: 'flex', alignItems: 'center', gap: '10px' }}>
          <a
            href="#architecture"
            onClick={(e) => handleAnchorClick(e, '#architecture')}
            className="landing-nav-link landing-nav-hide-mobile"
          >
            Architecture
          </a>
          <a
            href="#quickstart"
            onClick={(e) => handleAnchorClick(e, '#quickstart')}
            className="landing-nav-link landing-nav-hide-mobile"
          >
            Quick-Start
          </a>
          <a
            href="https://github.com/ByteCraft0/NexusGrid"
            target="_blank"
            rel="noreferrer"
            className="landing-nav-link landing-nav-ext landing-nav-hide-mobile"
          >
            GitHub <ArrowUpRight size={13} className="landing-nav-ext-icon" aria-hidden="true" />
          </a>
          <ActionControl
            variant="circle-icon"
            size="sm"
            spinOnClick
            onClick={(e) => toggleTheme({ x: e.clientX, y: e.clientY })}
            aria-label={`Switch to ${theme === 'dark' ? 'light' : 'dark'} theme`}
            icon={theme === 'dark' ? <Sun size={14} /> : <Moon size={14} />}
          />
          <Link to="/app">
            <ActionControl variant="capsule-primary" size="sm">
              Launch Dashboard
            </ActionControl>
          </Link>
        </nav>
        <div
          className="landing-scroll-progress"
          role="progressbar"
          aria-label="Page scroll progress"
          aria-valuemin={0}
          aria-valuemax={100}
          aria-valuenow={Math.round(scrollProgress * 100)}
        >
          <div
            className="landing-scroll-progress-bar"
            style={{ transform: `scaleX(${scrollProgress})` }}
          />
        </div>
      </header>

      <main>
        {/* Hero Section with lazy-loaded Vanta network background */}
        <section className="landing-hero-wrap">
          <Suspense fallback={null}>
            <VantaHeroBackground />
          </Suspense>

          <div className="landing-container">
            <div className="landing-hero">
              <div style={{ display: 'flex', flexDirection: 'column', gap: '20px' }}>
                <div style={{ display: 'inline-flex', alignItems: 'center', gap: '10px' }}>
                  <NexusGridMark size={20} />
                  <span
                    className="font-mono"
                    style={{ fontSize: '11px', letterSpacing: '0.08em', color: 'var(--text-muted)' }}
                  >
                    NEXUSGRID · DISTRIBUTED EXECUTION ENGINE
                  </span>
                </div>

                <h1
                  className="font-display"
                  style={{
                    fontSize: 'clamp(36px, 4.8vw, 58px)',
                    lineHeight: 1.05,
                    letterSpacing: '-0.03em',
                    fontWeight: 700,
                  }}
                >
                  <DecryptedText text="Compute " />
                  <span
                    className="font-serif"
                    style={{ fontStyle: 'italic', fontWeight: 400, color: 'var(--accent-primary)' }}
                  >
                    beyond
                  </span>{' '}
                  a single machine.
                </h1>

                <p style={{ fontSize: '16px', lineHeight: '25px', color: 'var(--text-muted)', maxWidth: '520px', margin: 0 }}>
                  Distribute workloads, coordinate authenticated workers, and recover from failures with a
                  fault-tolerant execution engine.
                </p>

                <div style={{ display: 'flex', flexWrap: 'wrap', gap: '12px', alignItems: 'center' }}>
                  <MagneticWrapper>
                    <Link to="/app">
                      <ActionControl variant="capsule-primary" size="lg" magnetic>
                        Launch Dashboard
                      </ActionControl>
                    </Link>
                  </MagneticWrapper>
                  <a href="#quickstart" onClick={(e) => handleAnchorClick(e, '#quickstart')}>
                    <ActionControl variant="corner-bracket" size="lg">
                      Explore Quick-Start
                    </ActionControl>
                  </a>
                </div>

                <div
                  style={{
                    display: 'grid',
                    gridTemplateColumns: 'repeat(3, minmax(0, 1fr))',
                    gap: '12px',
                    paddingTop: '16px',
                    borderTop: '1px solid var(--border-primary)',
                  }}
                >
                  <div>
                    <div style={{ fontSize: '11px', fontWeight: 500, color: 'var(--text-subtle)' }}>
                      State Store
                    </div>
                    <div style={{ fontSize: '13.5px', fontWeight: 600 }}>PostgreSQL / Memory</div>
                  </div>
                  <div>
                    <div style={{ fontSize: '11px', fontWeight: 500, color: 'var(--text-subtle)' }}>
                      <TechnicalTooltip term="mTLS">Transport</TechnicalTooltip>
                    </div>
                    <div style={{ fontSize: '13.5px', fontWeight: 600 }}>gRPC + mTLS (TLS 1.2+)</div>
                  </div>
                  <div>
                    <div style={{ fontSize: '11px', fontWeight: 500, color: 'var(--text-subtle)' }}>
                      <TechnicalTooltip term="Lease recovery">Failover</TechnicalTooltip>
                    </div>
                    <div style={{ fontSize: '13.5px', fontWeight: 600 }}>Lease Recovery</div>
                  </div>
                </div>
              </div>

              <div>
                <SpotlightCard brackets style={{ padding: '20px' }}>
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
                    <line
                      x1="100"
                      y1="125"
                      x2="195"
                      y2="125"
                      stroke="var(--accent-primary)"
                      strokeWidth="1.5"
                      strokeDasharray="4 4"
                    />
                    {[42, 98, 154, 210].map((wy, idx) => (
                      <line
                        key={wy}
                        x1="285"
                        y1="125"
                        x2="335"
                        y2={wy + 16}
                        stroke={idx === 3 ? 'var(--border-primary)' : 'var(--accent-secondary)'}
                        strokeWidth="1.5"
                        strokeDasharray="4 4"
                      />
                    ))}
                    <line x1="240" y1="158" x2="240" y2="205" stroke="var(--border-primary)" strokeWidth="1.5" strokeDasharray="3 3" />

                    <rect x="16" y="96" width="84" height="58" rx="4" fill="var(--bg-elevated)" stroke="var(--border-primary)" />
                    <text x="58" y="121" textAnchor="middle" fill="var(--text-primary)" fontSize="11" fontFamily="Geist Mono, monospace">
                      CLIENT
                    </text>
                    <text x="58" y="138" textAnchor="middle" fill="var(--text-muted)" fontSize="9" fontFamily="Geist Mono, monospace">
                      SDK / CLI
                    </text>

                    <rect x="195" y="92" width="90" height="66" rx="4" fill="var(--accent-primary-container)" stroke="var(--accent-primary)" />
                    <text x="240" y="118" textAnchor="middle" fill="var(--accent-on-primary-container)" fontSize="11" fontWeight="600" fontFamily="Geist Mono, monospace">
                      CONTROLLER
                    </text>
                    <text x="240" y="135" textAnchor="middle" fill="var(--text-primary)" fontSize="9" fontFamily="Geist Mono, monospace">
                      Scheduler
                    </text>

                    <rect x="188" y="205" width="104" height="46" rx="4" fill="var(--bg-elevated)" stroke="var(--border-primary)" />
                    <text x="240" y="226" textAnchor="middle" fill="var(--accent-secondary)" fontSize="10" fontFamily="Geist Mono, monospace">
                      POSTGRESQL
                    </text>
                    <text x="240" y="241" textAnchor="middle" fill="var(--text-muted)" fontSize="9" fontFamily="Geist Mono, monospace">
                      Durable State
                    </text>

                    {[
                      { y: 26, id: 'worker-01', sub: 'task_01 · BUSY', active: true },
                      { y: 82, id: 'worker-02', sub: 'task_02 · BUSY', active: true },
                      { y: 138, id: 'worker-03', sub: 'task_03 · BUSY', active: true },
                      { y: 194, id: 'worker-04', sub: 'IDLE · 4 slots', active: false },
                    ].map((w) => (
                      <g key={w.id}>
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
                      </g>
                    ))}
                  </svg>
                </SpotlightCard>
              </div>
            </div>
          </div>
          <div className="section-seamless-blend" aria-hidden="true" />
        </section>

        <SectionBoundary label="01 -> 02 · CONTROL PLANE BUS" />

        {/* 02 · System Architecture (Fullscreen Takeover) */}
        <div ref={takeoverTriggerRef} style={{ backgroundColor: 'var(--bg-canvas)' }}>
          <section
            ref={takeoverStageRef}
            id="architecture"
            className="landing-section landing-section-tinted takeover-stage"
          >
            <div className="landing-container" style={{ position: 'relative', zIndex: 1 }}>
              <div className="shared-section-kicker font-mono">
                <span className="shared-section-diamond" aria-hidden="true" />
                02 · SYSTEM ARCHITECTURE
              </div>
              <h2
                className="font-display"
                style={{ fontSize: 'clamp(24px, 3.2vw, 36px)', fontWeight: 600, marginBottom: '24px' }}
              >
                Five coordinated layers from submission to durable aggregation.
              </h2>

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
                          borderRadius: 'var(--radius-md)',
                          border: `1px solid ${selected ? 'var(--accent-primary)' : 'var(--border-primary)'}`,
                          backgroundColor: selected ? 'var(--bg-elevated)' : 'var(--bg-canvas)',
                          boxShadow: selected ? 'var(--shadow-sm)' : 'none',
                          cursor: 'pointer',
                          display: 'flex',
                          alignItems: 'center',
                          justifyContent: 'space-between',
                          transition: 'border-color 140ms var(--ease-out), background-color 140ms var(--ease-out)',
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
                                borderRadius: 'var(--radius-sm)',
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
          </section>
        </div>
        <div className="section-seamless-blend-reverse" aria-hidden="true" />

        {/* Concept 4: Typography Zoom into Capabilities */}
        <div className="typo-zoom-band">
          <div className="landing-container">
            <h2
              ref={typoZoomRef}
              className="font-display"
              style={{
                fontSize: 'clamp(28px, 4.4vw, 48px)',
                fontWeight: 700,
                lineHeight: 1.1,
              }}
            >
              Deterministic{' '}
              <span className="font-serif" style={{ fontStyle: 'italic', fontWeight: 400, color: 'var(--accent-primary)' }}>
                distributed
              </span>{' '}
              execution.
            </h2>
          </div>
        </div>

        {/* 03 · Core Capabilities (Depth-aware Carousel) */}
        <section className="landing-section">
          <div className="landing-container">
            <div style={{ display: 'flex', flexWrap: 'wrap', justifyContent: 'space-between', alignItems: 'flex-end', gap: '20px', marginBottom: '28px' }}>
              <div>
                <div className="shared-section-kicker font-mono">
                  <span className="shared-section-diamond" aria-hidden="true" />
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
                          : 'scale(0.94) translateY(6px)',
                      opacity: 1,
                      filter: reducedMotion || isCenter ? 'none' : 'blur(0.5px)',
                      zIndex: isCenter ? 2 : 1,
                    }}
                  >
                    <SpotlightCard
                      brackets={isCenter}
                      style={{
                        height: '100%',
                        borderColor: isCenter ? 'var(--accent-primary)' : 'var(--border-primary)',
                        backgroundColor: isCenter ? 'var(--bg-surface)' : 'var(--bg-elevated)',
                        boxShadow: isCenter ? 'var(--shadow-md)' : 'var(--shadow-sm)',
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
                    </SpotlightCard>
                  </div>
                );
              })}
            </div>
          </div>
        </section>

        <SectionBoundary label="03 -> 04 · DETERMINISTIC PARTITIONING" />

        {/* Interactive count_primes_v1 Demonstration (Scroll-linked expanding panel + Push-back outgoing) */}
        <section ref={pushBackRef} className="landing-section landing-section-tinted pushback-stage">
          <div className="landing-container">
            <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: '12px', marginBottom: '20px' }}>
              <div>
                <Badge tone="warning">DEMONSTRATION DATA · NOT LIVE TELEMETRY</Badge>
                <h2 className="font-display" style={{ fontSize: 'clamp(22px, 3vw, 30px)', fontWeight: 600, marginTop: '10px' }}>
                  Watch count_primes_v1 partition & aggregate.
                </h2>
              </div>
              <ActionControl
                variant="chamfered"
                size="sm"
                loading={demoStep < 4}
                icon={demoStep < 4 ? <RotateCcw size={14} /> : <Play size={14} />}
                onClick={runDemo}
              >
                {demoStep < 4 ? 'Simulating…' : 'Replay Simulation'}
              </ActionControl>
            </div>

            <div ref={expandingPanelRef} className="expanding-panel-stage">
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
                              borderRadius: 'var(--radius-sm)',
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
          </div>
        </section>

        {/* 04 · Fault Tolerance & Lease Recovery */}
        <section
          className="landing-section"
          style={{
            position: 'relative',
            zIndex: 2,
            backgroundColor: 'var(--bg-canvas)',
            boxShadow: 'var(--shadow-lg)',
          }}
        >
          <div className="landing-container">
            <div className="shared-section-kicker font-mono">
              <span className="shared-section-diamond" aria-hidden="true" />
              04 · FAULT TOLERANCE & LEASE RECOVERY
            </div>
            <h2 className="font-display" style={{ fontSize: 'clamp(22px, 3vw, 28px)', fontWeight: 600, marginBottom: '18px' }}>
              When a worker drops, tasks re-lease cleanly.
            </h2>
            <div className="recovery-strip">
              <Card style={{ borderColor: 'var(--badge-error-border)' }}>
                <div style={{ display: 'flex', justifyContent: 'space-between', marginBottom: '6px' }}>
                  <span className="font-mono" style={{ fontSize: '12px' }}>worker-02</span>
                  <Badge tone="error">EXPIRED</Badge>
                </div>
                <div style={{ fontSize: '13px', color: 'var(--text-muted)' }}>
                  Heartbeat missed after 15s lease timeout on Attempt #1.
                </div>
              </Card>
              <Card style={{ borderColor: 'var(--badge-warning-border)' }}>
                <div style={{ display: 'flex', justifyContent: 'space-between', marginBottom: '6px' }}>
                  <span className="font-mono" style={{ fontSize: '12px' }}>controller</span>
                  <Badge tone="warning">RECOVERING</Badge>
                </div>
                <div style={{ fontSize: '13px', color: 'var(--text-muted)' }}>
                  Fences stale attempt and schedules Attempt #2 in PostgreSQL.
                </div>
              </Card>
              <Card style={{ borderColor: 'var(--badge-success-border)' }}>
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
                <div className="shared-section-kicker font-mono">
                  <span className="shared-section-diamond" aria-hidden="true" />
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
                <CopyButton value={CODE_EXAMPLES[codeTab].code} label="Copy" />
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
              <div style={{ display: 'flex', gap: '12px', alignItems: 'center' }}>
                <a href="https://github.com/ByteCraft0/NexusGrid" target="_blank" rel="noreferrer">
                  <ActionControl variant="underline-action" size="md" icon={<GitBranch size={14} />}>
                    Repository
                  </ActionControl>
                </a>
                <Link to="/app">
                  <ActionControl variant="capsule-primary" size="md">
                    Launch Dashboard
                  </ActionControl>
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
