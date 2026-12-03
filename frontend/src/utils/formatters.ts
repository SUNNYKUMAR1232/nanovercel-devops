export type StatusKey = 'live' | 'building' | 'warning' | 'error' | 'idle';

export interface StatusStyle {
  color: string;
  background: string;
  border: string;
}

export const STATUS_STYLES: Record<StatusKey, StatusStyle> = {
  live: {
    color: '#34d399',
    background: 'rgba(52, 211, 153, 0.12)',
    border: 'rgba(52, 211, 153, 0.28)',
  },
  building: {
    color: '#60a5fa',
    background: 'rgba(96, 165, 250, 0.12)',
    border: 'rgba(96, 165, 250, 0.28)',
  },
  warning: {
    color: '#fbbf24',
    background: 'rgba(251, 191, 36, 0.12)',
    border: 'rgba(251, 191, 36, 0.28)',
  },
  error: {
    color: '#f87171',
    background: 'rgba(248, 113, 113, 0.12)',
    border: 'rgba(248, 113, 113, 0.28)',
  },
  idle: {
    color: '#9ca3af',
    background: 'rgba(156, 163, 175, 0.12)',
    border: 'rgba(156, 163, 175, 0.24)',
  },
};
