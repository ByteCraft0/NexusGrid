/**
 * Restrained NexusGrid browser favicon state controller.
 * Preserves the original NexusGrid geometric mark while reflecting
 * active execution, completion, or disconnected states.
 */

export type FaviconState = 'idle' | 'running' | 'completed' | 'disconnected';

function buildFaviconSvg(state: FaviconState, pulsePhase = 0): string {
  const diamondFill =
    state === 'disconnected'
      ? '#EF4444'
      : state === 'completed'
        ? '#10B981'
        : state === 'running'
          ? pulsePhase % 2 === 0
            ? '#2DD4BF'
            : '#5EEAD4'
          : '#2DD4BF';

  const statusDot =
    state === 'running'
      ? `<circle cx="25.5" cy="6.5" r="3.5" fill="${pulsePhase % 2 === 0 ? '#2DD4BF' : '#0EA5E9'}" stroke="#080D14" stroke-width="1"/>`
      : state === 'completed'
        ? `<circle cx="25.5" cy="6.5" r="3.5" fill="#10B981" stroke="#080D14" stroke-width="1"/>`
        : state === 'disconnected'
          ? `<circle cx="25.5" cy="6.5" r="3.5" fill="#EF4444" stroke="#080D14" stroke-width="1"/>`
          : '';

  const diamondScale = state === 'running' && pulsePhase % 2 === 1 ? 'transform="translate(16 16) scale(1.14) translate(-16 -16)"' : '';

  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32" fill="none">
    <rect width="32" height="32" rx="6" fill="#080D14"/>
    <path d="M8 8L24 24M24 8L8 24M8 8H24V24H8V8Z" stroke="#253344" stroke-width="1.5"/>
    <rect x="5.5" y="5.5" width="5" height="5" rx="1" fill="#EAF0F7"/>
    <rect x="21.5" y="5.5" width="5" height="5" rx="1" fill="#EAF0F7"/>
    <rect x="5.5" y="21.5" width="5" height="5" rx="1" fill="#EAF0F7"/>
    <rect x="21.5" y="21.5" width="5" height="5" rx="1" fill="#EAF0F7"/>
    <polygon points="16,10.5 21.5,16 16,21.5 10.5,16" fill="${diamondFill}" ${diamondScale}/>
    ${statusDot}
  </svg>`;
}

export function applyFaviconState(state: FaviconState, pulsePhase = 0): void {
  if (typeof document === 'undefined') return;
  let link = document.querySelector<HTMLLinkElement>('link[rel="icon"]');
  if (!link) {
    link = document.createElement('link');
    link.rel = 'icon';
    document.head.appendChild(link);
  }
  const svg = buildFaviconSvg(state, pulsePhase);
  link.type = 'image/svg+xml';
  link.href = `data:image/svg+xml,${encodeURIComponent(svg)}`;
}
