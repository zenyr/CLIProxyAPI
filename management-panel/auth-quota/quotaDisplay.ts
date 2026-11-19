const internalLabels = new Set(['provider_field', 'duration', 'unknown']);
const names: Record<string, string> = { five_hour: '5h', seven_day: '7d', weekly: '7d' };

/** Keep collection metadata out of visible quota labels. */
export function quotaDisplayName(value: string, fallback = ''): string {
  const label = internalLabels.has(value) ? fallback : value;
  return names[label] ?? label;
}

export function quotaObservationTime(key: string, value: number, unit?: string): string | null {
  if (key !== 'observed_at' || unit !== 's') return null;
  const date = new Date(value * 1000);
  return Number.isFinite(date.getTime()) ? date.toLocaleString() : null;
}
