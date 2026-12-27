export interface Canvas2DContext {
  ctx: CanvasRenderingContext2D;
  width: number;
  height: number;
  pointer: { x: number; y: number; tx: number; ty: number };
}

/**
 * Mounts a visibility-aware, high-DPI 2D canvas animation loop with clean teardown.
 */
export function mountCanvas2D(
  container: HTMLElement,
  onFrame: (state: Canvas2DContext, elapsed: number, delta: number) => void,
): () => void {
  const canvas = document.createElement('canvas');
  canvas.style.width = '100%';
  canvas.style.height = '100%';
  canvas.style.display = 'block';
  container.appendChild(canvas);

  const ctx = canvas.getContext('2d');
  if (!ctx) {
    if (canvas.parentNode === container) container.removeChild(canvas);
    return () => {};
  }

  let width = Math.max(1, container.clientWidth || window.innerWidth);
  let height = Math.max(1, container.clientHeight || window.innerHeight);
  const pointer = { x: 0.5, y: 0.5, tx: 0.5, ty: 0.5 };

  const syncSize = () => {
    const dpr = Math.min(window.devicePixelRatio || 1, 2);
    width = Math.max(1, container.clientWidth || window.innerWidth);
    height = Math.max(1, container.clientHeight || window.innerHeight);
    canvas.width = Math.floor(width * dpr);
    canvas.height = Math.floor(height * dpr);
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  };

  syncSize();

  const onPointerMove = (e: PointerEvent) => {
    pointer.tx = e.clientX / Math.max(1, window.innerWidth);
    pointer.ty = e.clientY / Math.max(1, window.innerHeight);
  };

  window.addEventListener('pointermove', onPointerMove, { passive: true });
  window.addEventListener('resize', syncSize, { passive: true });

  let rafId = 0;
  let lastTime = performance.now();
  let elapsed = 0;
  let disposed = false;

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
    pointer.x += (pointer.tx - pointer.x) * 0.06;
    pointer.y += (pointer.ty - pointer.y) * 0.06;
    onFrame({ ctx, width, height, pointer }, elapsed, delta);
  };

  rafId = window.requestAnimationFrame(tick);

  return () => {
    disposed = true;
    window.cancelAnimationFrame(rafId);
    window.removeEventListener('pointermove', onPointerMove);
    window.removeEventListener('resize', syncSize);
    if (canvas.parentNode === container) {
      container.removeChild(canvas);
    }
  };
}
