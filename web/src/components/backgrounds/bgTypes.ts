export type BackgroundSceneId =
  | 'particle-sphere'
  | 'pixel-streams'
  | 'orbital-motion'
  | 'compute-cubes'
  | 'technical-canvas'
  | 'chronological-signals'
  | 'translucent-silk'
  | 'particle-tunnel'
  | 'fragmented-particles';

export interface BackgroundSceneProps {
  theme: 'dark' | 'light';
  quality: 'high' | 'low';
}

export function resolveSceneForPath(pathname: string): BackgroundSceneId {
  if (pathname === '/app' || pathname === '/app/') return 'particle-sphere';
  const seg = pathname.replace(/^\/app\/?/, '').split('/');
  if (seg[0] === 'jobs' && seg[1]) return 'orbital-motion';
  switch (seg[0]) {
    case 'jobs':
      return 'pixel-streams';
    case 'workers':
      return 'compute-cubes';
    case 'cluster':
      return 'technical-canvas';
    case 'events':
      return 'chronological-signals';
    case 'settings':
      return 'translucent-silk';
    default:
      return 'particle-sphere';
  }
}

export function hasWebGLSupport(): boolean {
  if (typeof window === 'undefined') return false;
  try {
    const canvas = document.createElement('canvas');
    return Boolean(canvas.getContext('webgl2') || canvas.getContext('webgl'));
  } catch {
    return false;
  }
}
