export type BadgeTone = 'neutral' | 'primary' | 'secondary' | 'success' | 'warning' | 'error';

export function stateToTone(state: string): BadgeTone {
  switch (state.toLowerCase()) {
    case 'completed':
    case 'active':
    case 'idle':
    case 'connected':
    case 'authoritative':
      return 'success';
    case 'running':
    case 'leased':
    case 'busy':
    case 'derived':
      return 'primary';
    case 'pending':
    case 'warning':
    case 'expired':
    case 'retrying':
      return 'warning';
    case 'failed':
    case 'error':
    case 'revoked':
      return 'error';
    default:
      return 'neutral';
  }
}
