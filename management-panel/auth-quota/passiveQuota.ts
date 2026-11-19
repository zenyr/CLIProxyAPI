import type { AuthFileItem, PluginQuotaState } from '@/types';

const MAX_AGE_MS = 300_000;
type Snapshot = { observed_at?: unknown; signals?: unknown };

/** Read only quota fields carried by the selected credential's response. */
export function passiveQuota(file: AuthFileItem, now = Date.now()): {
  quota: PluginQuotaState;
  observedAt: string;
} | null {
  const source = file.quota as Snapshot | undefined;
  if (!source || typeof source.observed_at !== 'string') return null;
  const at = Date.parse(source.observed_at);
  if (!Number.isFinite(at) || now - at < -5000 || now - at >= MAX_AGE_MS) return null;
  if (typeof file.modified === 'number' && file.modified > at) return null;
  if (!source.signals || typeof source.signals !== 'object' || Array.isArray(source.signals)) return null;
  const entries = Object.entries(source.signals);
  if (entries.length > 64) return null;
  const signals = new Map<string, string>();
  for (const [key, value] of entries) {
    if (typeof value === 'string' && value.length <= 512) signals.set(key.toLowerCase(), value);
  }
  const number = (key: string): number | null => {
    const text = signals.get(key);
    if (!text?.trim()) return null;
    const value = Number(text);
    return Number.isFinite(value) ? value : null;
  };
  const buckets: PluginQuotaState['groups'][number]['buckets'] = [];
  const add = (id: string, label: string, used: number | null, reset: number | null) => {
    if (used === null || used < 0 || used > 100) return;
    const resetMs = reset === null ? null : reset * 1000;
    if (resetMs !== null && !Number.isFinite(new Date(resetMs).getTime())) return;
    buckets.push({ id, label, remainingFraction: 1 - used / 100,
      ...(resetMs === null ? {} : { resetTime: new Date(resetMs).toISOString() }) });
  };
  const provider = String(file.provider ?? file.type ?? '').toLowerCase();
  if (provider === 'codex') {
    for (const name of ['primary', 'secondary']) {
      const prefix = `x-codex-${name}-`;
      const minutes = number(prefix + 'window-minutes');
      if (minutes === null || minutes <= 0) continue;
      const absolute = number(prefix + 'reset-at');
      const after = number(prefix + 'reset-after-seconds');
      const reset = absolute ?? (after === null ? null : at / 1000 + after);
      const label = minutes === 300 ? '5h' : minutes === 10080 ? '7d' : `${minutes} min`;
      add(name, label, number(prefix + 'used-percent'), reset);
    }
  } else if (provider === 'claude') {
    for (const [scope, label] of [['5h', '5h'], ['7d', '7d'], ['7d_oi', '7d · Opus']]) {
      const prefix = `anthropic-ratelimit-unified-${scope}-`;
      const fraction = number(prefix + 'utilization');
      add(scope, label, fraction === null ? null : fraction * 100, number(prefix + 'reset'));
    }
  }
  if (!buckets.length) return null;
  return { observedAt: source.observed_at, quota: { status: 'success', groups: [
    { id: 'passive', label: provider === 'claude' ? 'Claude' : 'Codex', buckets },
  ], subscription: null, summary: [] } };
}

export function quotaLoadedAt(value: unknown): number {
  const quota = value as { loadedAt?: number; observedAt?: string; summary?: { key: string; value: number }[] } | undefined;
  if (!quota) return 0;
  const observed = quota.observedAt ? Date.parse(quota.observedAt) : 0;
  const summary = quota.summary?.find((item) => item.key === 'observed_at')?.value;
  return Math.max(Number.isFinite(observed) ? observed : 0, summary ? summary * 1000 : 0, quota.loadedAt ?? 0);
}
