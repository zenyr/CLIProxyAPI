export interface GrokPrimaryPeriod {
  type: 'weekly';
  startNs: string;
  endNs: string;
}

export function grokInstant(value: unknown): bigint | null {
  if (typeof value !== 'string') return null;
  const match = /^(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2})(?:\.(\d{1,9}))?(Z|[+-]\d{2}:\d{2})$/.exec(
    value
  );
  if (!match) return null;
  const utc = Date.parse(`${match[1]}Z`);
  if (!Number.isFinite(utc) || new Date(utc).toISOString().slice(0, 19) !== match[1]) return null;
  const zone = match[3];
  let offset = 0;
  if (zone !== 'Z') {
    const hours = Number(zone.slice(1, 3));
    const minutes = Number(zone.slice(4, 6));
    if (hours > 23 || minutes > 59) return null;
    offset = (zone[0] === '+' ? 1 : -1) * (hours * 60 + minutes) * 60000;
  }
  const seconds = (utc - offset) / 1000;
  if (seconds < 1700000000 || seconds > 2100000000) return null;
  return BigInt(seconds) * 1000000000n + BigInt((match[2] ?? '').padEnd(9, '0'));
}

export function grokPrimaryPeriod(config: unknown): GrokPrimaryPeriod | undefined {
  if (!config || typeof config !== 'object' || Array.isArray(config)) return undefined;
  const fields = config as Record<string, unknown>;
  const raw = fields.currentPeriod ?? fields.current_period;
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return undefined;
  const period = raw as Record<string, unknown>;
  const type = typeof period.type === 'string' ? period.type.trim().toLowerCase() : '';
  if (type !== 'weekly' && type !== 'usage_period_type_weekly') return undefined;
  const start = grokInstant(period.start);
  const end = grokInstant(period.end);
  if (start === null || end === null || start >= end) return undefined;
  return { type: 'weekly', startNs: start.toString(), endNs: end.toString() };
}
