import * as THREE from 'three';

export interface ThreeSceneContext {
  scene: THREE.Scene;
  camera: THREE.PerspectiveCamera;
  renderer: THREE.WebGLRenderer;
  pointer: { x: number; y: number; tx: number; ty: number };
  dispose: () => void;
}

/**
 * Mounts a managed Three.js WebGLRenderer into a container with resize,
 * pointer-parallax tracking, visibility-aware animation pausing, and full GPU disposal.
 */
export function mountThreeScene(
  container: HTMLElement,
  options: { fov?: number; cameraZ?: number },
  onFrame: (ctx: ThreeSceneContext, elapsed: number, delta: number) => void,
  onCleanup?: () => void,
): () => void {
  const width = Math.max(1, container.clientWidth || window.innerWidth);
  const height = Math.max(1, container.clientHeight || window.innerHeight);

  const scene = new THREE.Scene();
  const camera = new THREE.PerspectiveCamera(options.fov ?? 52, width / height, 0.1, 1000);
  camera.position.z = options.cameraZ ?? 34;

  const renderer = new THREE.WebGLRenderer({
    alpha: true,
    antialias: true,
    powerPreference: 'low-power',
  });
  renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, 2));
  renderer.setSize(width, height);
  renderer.setClearColor(0x000000, 0);
  renderer.domElement.style.width = '100%';
  renderer.domElement.style.height = '100%';
  renderer.domElement.style.display = 'block';
  container.appendChild(renderer.domElement);

  const pointer = { x: 0, y: 0, tx: 0, ty: 0 };

  const onPointerMove = (e: PointerEvent) => {
    const nx = (e.clientX / Math.max(1, window.innerWidth)) * 2 - 1;
    const ny = -((e.clientY / Math.max(1, window.innerHeight)) * 2 - 1);
    pointer.tx = nx;
    pointer.ty = ny;
  };

  const onResize = () => {
    const w = Math.max(1, container.clientWidth || window.innerWidth);
    const h = Math.max(1, container.clientHeight || window.innerHeight);
    camera.aspect = w / h;
    camera.updateProjectionMatrix();
    renderer.setSize(w, h);
  };

  window.addEventListener('pointermove', onPointerMove, { passive: true });
  window.addEventListener('resize', onResize, { passive: true });

  let rafId = 0;
  let lastTime = performance.now();
  let elapsed = 0;
  let disposed = false;

  const ctx: ThreeSceneContext = {
    scene,
    camera,
    renderer,
    pointer,
    dispose: () => {},
  };

  const tick = (now: number) => {
    if (disposed) return;
    rafId = window.requestAnimationFrame(tick);
    if (document.hidden) {
      lastTime = now;
      return;
    }
    const delta = Math.min(0.05, (now - lastTime) / 1000);
    lastTime = now;
    elapsed += delta;

    pointer.x += (pointer.tx - pointer.x) * 0.05;
    pointer.y += (pointer.ty - pointer.y) * 0.05;

    onFrame(ctx, elapsed, delta);
    renderer.render(scene, camera);
  };

  rafId = window.requestAnimationFrame(tick);

  return () => {
    disposed = true;
    window.cancelAnimationFrame(rafId);
    window.removeEventListener('pointermove', onPointerMove);
    window.removeEventListener('resize', onResize);
    onCleanup?.();
    scene.traverse((obj) => {
      if (obj instanceof THREE.Mesh || obj instanceof THREE.Points || obj instanceof THREE.LineSegments || obj instanceof THREE.Line) {
        obj.geometry?.dispose();
        const mats = Array.isArray(obj.material) ? obj.material : [obj.material];
        for (const m of mats) m?.dispose();
      }
    });
    renderer.dispose();
    if (renderer.domElement.parentNode === container) {
      container.removeChild(renderer.domElement);
    }
  };
}
