/**
 * Optional, non-musical Web Audio UI micro-sounds.
 * Disabled by default; only plays when explicitly enabled by the user
 * and after user interaction has unlocked the browser's AudioContext.
 */

export type UiSoundEvent = 'route' | 'submit' | 'complete' | 'error' | 'notify' | 'preview';

let sharedAudioCtx: AudioContext | null = null;
let userInteracted = false;

if (typeof window !== 'undefined') {
  const markInteracted = () => {
    userInteracted = true;
  };
  window.addEventListener('pointerdown', markInteracted, { once: true, passive: true });
  window.addEventListener('keydown', markInteracted, { once: true, passive: true });
}

function getAudioContext(): AudioContext | null {
  if (typeof window === 'undefined') return null;
  const Ctx =
    window.AudioContext ||
    (window as unknown as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext;
  if (!Ctx) return null;
  if (!sharedAudioCtx) {
    try {
      sharedAudioCtx = new Ctx();
    } catch {
      return null;
    }
  }
  return sharedAudioCtx;
}

function playTone(
  ctx: AudioContext,
  freq: number,
  durationSec: number,
  gainPeak: number,
  delaySec = 0,
  type: OscillatorType = 'sine',
) {
  const start = ctx.currentTime + delaySec;
  const osc = ctx.createOscillator();
  const gain = ctx.createGain();
  osc.type = type;
  osc.frequency.setValueAtTime(freq, start);

  gain.gain.setValueAtTime(0.0001, start);
  gain.gain.exponentialRampToValueAtTime(gainPeak, start + 0.008);
  gain.gain.exponentialRampToValueAtTime(0.0001, start + durationSec);

  osc.connect(gain);
  gain.connect(ctx.destination);
  osc.start(start);
  osc.stop(start + durationSec + 0.01);
}

export function playUiSound(event: UiSoundEvent, enabled: boolean, forcePreview = false): void {
  if (!enabled && !forcePreview) return;
  if (!userInteracted && !forcePreview) return;

  const ctx = getAudioContext();
  if (!ctx) return;

  if (ctx.state === 'suspended') {
    void ctx.resume().catch(() => {
      // Browser autoplay policy blocked; silently ignore.
    });
  }

  try {
    switch (event) {
      case 'route':
        playTone(ctx, 520, 0.045, 0.025, 0, 'triangle');
        break;
      case 'submit':
        playTone(ctx, 440, 0.06, 0.035, 0, 'sine');
        playTone(ctx, 620, 0.075, 0.035, 0.055, 'sine');
        break;
      case 'complete':
        playTone(ctx, 540, 0.07, 0.035, 0, 'sine');
        playTone(ctx, 760, 0.11, 0.04, 0.065, 'sine');
        break;
      case 'error':
        playTone(ctx, 210, 0.09, 0.045, 0, 'triangle');
        playTone(ctx, 175, 0.11, 0.04, 0.095, 'triangle');
        break;
      case 'notify':
        playTone(ctx, 660, 0.065, 0.03, 0, 'sine');
        break;
      case 'preview':
        playTone(ctx, 480, 0.065, 0.035, 0, 'sine');
        playTone(ctx, 720, 0.095, 0.04, 0.06, 'sine');
        break;
    }
  } catch {
    // Never fail UI operations due to audio errors.
  }
}

export function disposeUiAudio(): void {
  if (sharedAudioCtx && sharedAudioCtx.state !== 'closed') {
    void sharedAudioCtx.close().catch(() => {});
  }
  sharedAudioCtx = null;
}
