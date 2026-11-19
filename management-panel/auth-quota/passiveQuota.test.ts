import { describe, expect, test } from 'bun:test';
import { passiveQuota, quotaLoadedAt } from './passiveQuota';

const now = Date.parse('2026-11-19T10:00:00Z');
const file = (provider: string, signals: Record<string,string>, age = 0) => ({
  name: 'test', provider, quota: { observed_at: new Date(now-age).toISOString(), signals },
});
describe('passive auth card quota', () => {
  test('renders fresh Claude fractions including zero without fetching', () => {
    const result = passiveQuota(file('claude', {
      'Anthropic-Ratelimit-Unified-5h-Utilization': '0.25',
      'Anthropic-Ratelimit-Unified-7d-Utilization': '0',
    }), now)!;
    expect(result.quota.groups[0].buckets.map(b=>b.remainingFraction)).toEqual([.75,1]);
  });
  test('uses original observed time for relative Codex reset', () => {
    const result = passiveQuota(file('codex', {
      'X-Codex-Primary-Used-Percent': '100', 'X-Codex-Primary-Window-Minutes': '300',
      'X-Codex-Primary-Reset-After-Seconds': '60',
    }, 30000), now)!;
    expect(result.quota.groups[0].buckets[0].remainingFraction).toBe(0);
    expect(result.quota.groups[0].buckets[0].resetTime).toBe(new Date(now+30000).toISOString());
  });
  test('rejects absent, old, future, malformed and credential-old data', () => {
    const signals = {'anthropic-ratelimit-unified-5h-utilization':'0.3'};
    expect(passiveQuota({name:'test'},now)).toBeNull();
    expect(passiveQuota(file('claude',signals,300000),now)).toBeNull();
    expect(passiveQuota(file('claude',signals,-6000),now)).toBeNull();
    expect(passiveQuota(file('claude',{'anthropic-ratelimit-unified-5h-utilization':'2'}),now)).toBeNull();
    expect(passiveQuota({...file('claude',signals),modified:now+1},now)).toBeNull();
    expect(passiveQuota(file('codex',{'Retry-After':'60'}),now)).toBeNull();
  });
  test('recognizes existing cached observation times', () => {
    expect(quotaLoadedAt({summary:[{key:'observed_at',value:now/1000}]})).toBe(now);
    expect(quotaLoadedAt({loadedAt:now})).toBe(now);
    expect(quotaLoadedAt(undefined)).toBe(0);
  });
});
