import React, { Suspense, useEffect, useMemo, useState } from 'react';
import { AnimatePresence, motion } from 'motion/react';
import { useTheme } from '../../app/themeHooks';
import { hasWebGLSupport, type BackgroundSceneId, type BackgroundSceneProps } from './bgTypes';

const ParticleSphereScene = React.lazy(() => import('./scenes/ParticleSphereScene'));
const PixelStreamsScene = React.lazy(() => import('./scenes/PixelStreamsScene'));
const OrbitalMotionScene = React.lazy(() => import('./scenes/OrbitalMotionScene'));
const ComputeCubesScene = React.lazy(() => import('./scenes/ComputeCubesScene'));
const TechnicalCanvasScene = React.lazy(() => import('./scenes/TechnicalCanvasScene'));
const ChronologicalSignalsScene = React.lazy(() => import('./scenes/ChronologicalSignalsScene'));
const TranslucentSilkScene = React.lazy(() => import('./scenes/TranslucentSilkScene'));
const ParticleTunnelScene = React.lazy(() => import('./scenes/ParticleTunnelScene'));
const FragmentedParticlesScene = React.lazy(() => import('./scenes/FragmentedParticlesScene'));

const WEBGL_SCENES = new Set<BackgroundSceneId>([
  'particle-sphere',
  'orbital-motion',
  'compute-cubes',
  'translucent-silk',
  'particle-tunnel',
]);

const SCENE_MAP: Record<
  BackgroundSceneId,
  React.LazyExoticComponent<React.ComponentType<BackgroundSceneProps>>
> = {
  'particle-sphere': ParticleSphereScene,
  'pixel-streams': PixelStreamsScene,
  'orbital-motion': OrbitalMotionScene,
  'compute-cubes': ComputeCubesScene,
  'technical-canvas': TechnicalCanvasScene,
  'chronological-signals': ChronologicalSignalsScene,
  'translucent-silk': TranslucentSilkScene,
  'particle-tunnel': ParticleTunnelScene,
  'fragmented-particles': FragmentedParticlesScene,
};

interface SceneComposition {
  zoneStyle: React.CSSProperties;
}

function getSceneComposition(sceneId: BackgroundSceneId, isMobile: boolean): SceneComposition {
  if (isMobile) {
    return {
      zoneStyle: {
        position: 'absolute',
        top: 0,
        right: 0,
        width: '100%',
        height: '260px',
        maskImage:
          'radial-gradient(ellipse 85% 75% at 75% 20%, rgba(0,0,0,0.72) 0%, rgba(0,0,0,0.2) 55%, transparent 85%)',
        WebkitMaskImage:
          'radial-gradient(ellipse 85% 75% at 75% 20%, rgba(0,0,0,0.72) 0%, rgba(0,0,0,0.2) 55%, transparent 85%)',
      },
    };
  }

  switch (sceneId) {
    case 'particle-sphere':
      // Overview: localized to top-right editorial header & hero region; fades cleanly before metrics
      return {
        zoneStyle: {
          position: 'absolute',
          top: '48px',
          right: '0',
          width: 'min(640px, 52vw)',
          height: '360px',
          maskImage:
            'radial-gradient(ellipse 68% 66% at 64% 40%, rgba(0,0,0,0.95) 0%, rgba(0,0,0,0.45) 48%, transparent 78%)',
          WebkitMaskImage:
            'radial-gradient(ellipse 68% 66% at 64% 40%, rgba(0,0,0,0.95) 0%, rgba(0,0,0,0.45) 48%, transparent 78%)',
        },
      };
    case 'pixel-streams':
      // Jobs: localized upper-right header & composer edge, never crossing table rows or inputs
      return {
        zoneStyle: {
          position: 'absolute',
          top: '52px',
          right: '0',
          width: 'min(700px, 58vw)',
          height: '290px',
          maskImage:
            'radial-gradient(ellipse 74% 72% at 76% 32%, rgba(0,0,0,0.92) 0%, rgba(0,0,0,0.35) 52%, transparent 80%)',
          WebkitMaskImage:
            'radial-gradient(ellipse 74% 72% at 76% 32%, rgba(0,0,0,0.92) 0%, rgba(0,0,0,0.35) 52%, transparent 80%)',
        },
      };
    case 'orbital-motion':
      // Job Details: integrated into the summary header right side, never behind task table
      return {
        zoneStyle: {
          position: 'absolute',
          top: '52px',
          right: '0',
          width: 'min(540px, 46vw)',
          height: '320px',
          maskImage:
            'radial-gradient(ellipse 68% 68% at 68% 42%, rgba(0,0,0,0.9) 0%, rgba(0,0,0,0.38) 50%, transparent 78%)',
          WebkitMaskImage:
            'radial-gradient(ellipse 68% 68% at 68% 42%, rgba(0,0,0,0.9) 0%, rgba(0,0,0,0.38) 50%, transparent 78%)',
        },
      };
    case 'compute-cubes':
      // Workers: dedicated top-right negative-space sculpture zone, never behind worker rows
      return {
        zoneStyle: {
          position: 'absolute',
          top: '48px',
          right: '0',
          width: 'min(520px, 44vw)',
          height: '310px',
          maskImage:
            'radial-gradient(ellipse 66% 66% at 66% 42%, rgba(0,0,0,0.95) 0%, rgba(0,0,0,0.4) 50%, transparent 78%)',
          WebkitMaskImage:
            'radial-gradient(ellipse 66% 66% at 66% 42%, rgba(0,0,0,0.95) 0%, rgba(0,0,0,0.4) 50%, transparent 78%)',
        },
      };
    case 'technical-canvas':
      // Cluster Topology: restrained atmospheric margin so topology SVG remains hero
      return {
        zoneStyle: {
          position: 'absolute',
          inset: 0,
          maskImage:
            'radial-gradient(ellipse 80% 70% at 85% 20%, rgba(0,0,0,0.7) 0%, rgba(0,0,0,0.18) 55%, transparent 85%)',
          WebkitMaskImage:
            'radial-gradient(ellipse 80% 70% at 85% 20%, rgba(0,0,0,0.7) 0%, rgba(0,0,0,0.18) 55%, transparent 85%)',
        },
      };
    case 'chronological-signals':
      // Events: edge-anchored along the right margin & header boundary
      return {
        zoneStyle: {
          position: 'absolute',
          top: '56px',
          right: '0',
          width: 'min(480px, 42vw)',
          height: 'calc(100vh - 56px)',
          maskImage:
            'linear-gradient(270deg, rgba(0,0,0,0.85) 0%, rgba(0,0,0,0.28) 45%, transparent 82%)',
          WebkitMaskImage:
            'linear-gradient(270deg, rgba(0,0,0,0.85) 0%, rgba(0,0,0,0.28) 45%, transparent 82%)',
        },
      };
    case 'translucent-silk':
      // Settings: soft silk waves localized to outer right & lower-right edge, keeping security text clear
      return {
        zoneStyle: {
          position: 'absolute',
          top: '56px',
          right: '0',
          width: 'min(680px, 56vw)',
          height: 'calc(100vh - 56px)',
          maskImage:
            'radial-gradient(ellipse 76% 74% at 84% 38%, rgba(0,0,0,0.88) 0%, rgba(0,0,0,0.32) 52%, transparent 82%)',
          WebkitMaskImage:
            'radial-gradient(ellipse 76% 74% at 84% 38%, rgba(0,0,0,0.88) 0%, rgba(0,0,0,0.32) 52%, transparent 82%)',
        },
      };
    case 'particle-tunnel':
    case 'fragmented-particles':
    default:
      return {
        zoneStyle: {
          position: 'absolute',
          inset: 0,
          maskImage:
            'radial-gradient(ellipse 78% 72% at 50% 48%, rgba(0,0,0,0.85) 0%, rgba(0,0,0,0.45) 60%, transparent 92%)',
          WebkitMaskImage:
            'radial-gradient(ellipse 78% 72% at 50% 48%, rgba(0,0,0,0.85) 0%, rgba(0,0,0,0.45) 60%, transparent 92%)',
        },
      };
  }
}

export const DashboardBackground: React.FC<{ sceneId: BackgroundSceneId }> = ({ sceneId }) => {
  const { theme, reducedMotion, effectiveMotionIntensity } = useTheme();
  const [webglAvailable] = useState(() => hasWebGLSupport());
  const [isMobile, setIsMobile] = useState(() =>
    typeof window !== 'undefined' ? window.innerWidth < 768 : false,
  );

  useEffect(() => {
    const onResize = () => setIsMobile(window.innerWidth < 768);
    window.addEventListener('resize', onResize, { passive: true });
    return () => window.removeEventListener('resize', onResize);
  }, []);

  const motionDisabled = reducedMotion || effectiveMotionIntensity === 'reduced';

  const quality: 'high' | 'low' = useMemo(() => {
    if (isMobile || effectiveMotionIntensity === 'subtle') return 'low';
    if (
      typeof navigator !== 'undefined' &&
      navigator.hardwareConcurrency &&
      navigator.hardwareConcurrency <= 4
    ) {
      return 'low';
    }
    return 'high';
  }, [isMobile, effectiveMotionIntensity]);

  const effectiveSceneId: BackgroundSceneId =
    WEBGL_SCENES.has(sceneId) && !webglAvailable ? 'technical-canvas' : sceneId;

  const SceneComponent = SCENE_MAP[effectiveSceneId];
  const composition = useMemo(
    () => getSceneComposition(effectiveSceneId, isMobile),
    [effectiveSceneId, isMobile],
  );

  const ambientGradient =
    theme === 'dark'
      ? 'radial-gradient(ellipse 52% 42% at 84% 14%, rgba(45, 212, 191, 0.065), transparent 72%), radial-gradient(ellipse 46% 38% at 14% 88%, rgba(75, 145, 226, 0.045), transparent 72%)'
      : 'radial-gradient(ellipse 52% 42% at 84% 14%, rgba(7, 110, 102, 0.055), transparent 72%), radial-gradient(ellipse 46% 38% at 14% 88%, rgba(29, 90, 166, 0.04), transparent 72%)';

  const intensityOpacity =
    effectiveMotionIntensity === 'subtle'
      ? 0.58
      : effectiveMotionIntensity === 'expressive'
        ? 1
        : 0.88;

  return (
    <div
      data-testid="dashboard-background"
      data-scene={effectiveSceneId}
      data-reduced-motion={motionDisabled ? 'true' : 'false'}
      data-motion-intensity={effectiveMotionIntensity}
      aria-hidden="true"
      style={{
        position: 'fixed',
        inset: 0,
        zIndex: 0,
        pointerEvents: 'none',
        overflow: 'hidden',
        backgroundImage: ambientGradient,
      }}
    >
      {!motionDisabled && (
        <AnimatePresence mode="wait">
          <motion.div
            key={effectiveSceneId}
            style={composition.zoneStyle}
            initial={{ opacity: 0 }}
            animate={{
              opacity: intensityOpacity,
              transition: { duration: 0.28, ease: [0.22, 1, 0.36, 1] },
            }}
            exit={{ opacity: 0, transition: { duration: 0.18, ease: 'easeOut' } }}
          >
            <Suspense fallback={null}>
              <SceneComponent theme={theme} quality={quality} />
            </Suspense>
          </motion.div>
        </AnimatePresence>
      )}
    </div>
  );
};
