import { afterEach, beforeEach, expect, setSystemTime, test } from 'bun:test';
import type { TFunction } from 'i18next';
import { grokPrimaryPeriod } from '@/features/quota/providers/xai/grokPeriod';
import { XAI_CONFIG } from '@/features/quota/providers/xai/data';
import { apiCallApi } from '@/services/api';
import { buildXaiBillingSummary } from '@/utils/quota';
import { enrichGrokUsage } from '@/features/quota/providers/xai/enrichGrokUsage';

const original = apiCallApi.request;
beforeEach(() => {
  setSystemTime(new Date('2026-11-22T00:00:00Z'));
});
afterEach(() => {
  apiCallApi.request = original;
  setSystemTime();
});
const summary = () => {
  const config = {
    currentPeriod: {
      type: 'weekly',
      start: '2026-11-21T07:12:17.128629Z',
      end: '2026-11-28T07:12:17.128629Z',
    },
  };
  return { ...buildXaiBillingSummary(config)!, grokPrimaryPeriod: grokPrimaryPeriod(config) };
};

const config = [
  ...Buffer.from(
    '12001a00220b08d18885d8061088f2aa3d2a0b08d1fda9d8061088f2aa3d421c0802120b08d18885d8061088f2aa3d1a0b08d1fda9d8061088f2aa3d580162006801',
    'hex'
  ),
];
const stub = (percent: number | null) => {
  const bytes = percent === null ? [] : [...new Uint8Array(new Float32Array([percent]).buffer)];
  const fields = [...config, ...(percent === null ? [] : [13, ...bytes])];
  const body = Buffer.from([
    0,
    0,
    0,
    0,
    fields.length + 2,
    10,
    fields.length,
    ...fields,
    128,
    0,
    0,
    0,
    15,
    ...new TextEncoder().encode('grpc-status:0\r\n'),
  ]).toString('base64');
  apiCallApi.request = async (request) => {
    expect(request.authIndex).toBe('selected-account');
    expect(request.response_encoding).toBe('base64');
    return { statusCode: 200, header: {}, bodyEncoding: 'base64', body, bodyText: '' };
  };
};

test('enriches matching periods and preserves product and billing data', async () => {
  stub(25);
  const before = {
    ...summary(),
    productUsage: [{ product: 'Build', usagePercent: 12 }],
    prepaidBalanceCents: 45,
  };
  expect(await enrichGrokUsage('selected-account', before)).toEqual({
    ...before,
    usagePercent: 25,
    usageSource: 'grok-grpc',
  });
});

test('does not attach usage to missing, different, or nanosecond-mismatched primary periods', async () => {
  stub(25);
  const raw = summary().grokPrimaryPeriod!;
  for (const before of [
    { ...summary(), grokPrimaryPeriod: undefined },
    {
      ...summary(),
      grokPrimaryPeriod: { ...raw, startNs: (BigInt(raw.startNs) + 370999n).toString() },
    },
    { ...summary(), grokPrimaryPeriod: { ...raw, startNs: (BigInt(raw.startNs) + 1n).toString() } },
    { ...summary(), grokPrimaryPeriod: { ...raw, endNs: (BigInt(raw.endNs) + 1n).toString() } },
    { ...summary(), periodType: 'monthly' as const },
  ]) {
    expect(await enrichGrokUsage('selected-account', before)).toBe(before);
  }
});

test('does not infer zero against nonzero or unknown product usage', async () => {
  stub(null);
  for (const usagePercent of [42, null]) {
    const before = { ...summary(), productUsage: [{ product: 'Build', usagePercent }] };
    expect(await enrichGrokUsage('selected-account', before)).toBe(before);
  }
});

test('preserves unknown usage when an old backend omits binary encoding', async () => {
  apiCallApi.request = async () => ({ statusCode: 200, header: {}, body: 'corrupt', bodyText: '' });
  const before = summary();
  expect(await enrichGrokUsage('selected-account', before)).toBe(before);
});

test('preserves the summary on authentication failure and skips known usage', async () => {
  let calls = 0;
  apiCallApi.request = async () => {
    calls++;
    throw new Error('unavailable');
  };
  const before = summary();
  expect(await enrichGrokUsage('selected-account', before)).toBe(before);
  const known = { ...before, usagePercent: 12 };
  expect(await enrichGrokUsage('selected-account', known)).toBe(known);
  expect(calls).toBe(1);
});

test('keeps omitted usage unknown even with a valid current period', async () => {
  stub(null);
  const before = summary();
  expect(await enrichGrokUsage('selected-account', before)).toBe(before);
});

test('skips monthly usage without querying Grok', async () => {
  let calls = 0;
  apiCallApi.request = async () => {
    calls++;
    throw new Error('unexpected');
  };
  const before = { ...summary(), periodType: 'monthly' as const };
  expect(await enrichGrokUsage('selected-account', before)).toBe(before);
  expect(calls).toBe(0);
});

test('preserves the summary for failed HTTP or gRPC status', async () => {
  for (const [statusCode, header] of [
    [403, {}],
    [200, { 'grpc-status': ['7'] }],
  ] as const) {
    apiCallApi.request = async () => ({
      statusCode,
      header: { ...header },
      bodyEncoding: 'base64',
      body: '',
      bodyText: '',
    });
    const before = summary();
    expect(await enrichGrokUsage('selected-account', before)).toBe(before);
  }
});

test('publishes primary billing before optional background usage completes', async () => {
  const requests: string[] = [];
  let release: (() => void) | undefined;
  apiCallApi.request = async (request) => {
    requests.push(request.url);
    if (request.url.startsWith('https://grok.com/')) {
      await new Promise<void>((resolve) => {
        release = resolve;
      });
    }
    return {
      statusCode: 200,
      header: {},
      bodyText: '',
      body: {
        config: {
          currentPeriod: { type: 'weekly', start: summary().periodStart, end: summary().periodEnd },
        },
      },
    };
  };
  const file = { name: 'test.json', type: 'xai', auth_index: 'selected-account' };
  const t = ((key: string) => key) as TFunction;
  const primary = await XAI_CONFIG.fetchQuota(file, t);
  expect(primary.usagePercent).toBeNull();
  expect(requests.some((url) => url.startsWith('https://grok.com/'))).toBe(false);
  const pending = XAI_CONFIG.enrichQuota!(file, primary, t);
  expect(release).toBeDefined();
  release!();
  expect(await pending).toBe(primary);
});

test('incomplete primary boundaries cannot be filled from billing fields', async () => {
  let grpcCalls = 0;
  apiCallApi.request = async (request) => {
    if (request.url.startsWith('https://grok.com/')) grpcCalls++;
    return {
      statusCode: 200,
      header: {},
      bodyText: '',
      body: {
        config: {
          currentPeriod: { type: 'weekly', end: '2026-11-28T07:12:17.128629Z' },
          billingPeriodStart: '2026-11-21T07:12:17.128629Z',
        },
      },
    };
  };
  const file = { name: 'test.json', type: 'xai', auth_index: 'selected-account' };
  const primary = await XAI_CONFIG.fetchQuota(file, ((key: string) => key) as TFunction);
  expect(primary.grokPrimaryPeriod).toBeUndefined();
  expect(await enrichGrokUsage('selected-account', primary)).toBe(primary);
  expect(grpcCalls).toBe(0);
});

test('publishes a ready plan while the usage request remains pending', async () => {
  let release!: () => void;
  let markPlan!: () => void;
  const planReady = new Promise<void>((resolve) => {
    markPlan = resolve;
  });
  apiCallApi.request = async (request) => {
    if (request.url.startsWith('https://grok.com/')) {
      await new Promise<void>((resolve) => {
        release = resolve;
      });
      return { statusCode: 503, header: {}, body: null, bodyText: '' };
    }
    return {
      statusCode: 200,
      header: {},
      bodyText: '',
      body: { subscription_tier_display: 'SuperGrok Heavy' },
    };
  };
  const updates: string[] = [];
  const pending = XAI_CONFIG.enrichQuota!(
    { name: 'test.json', type: 'xai', auth_index: 'selected-account' },
    summary(),
    ((key: string) => key) as TFunction,
    (value) => {
      updates.push(value.planLabel ?? '');
      markPlan();
    }
  );
  await planReady;
  expect(updates).toEqual(['SuperGrok Heavy']);
  release();
  expect((await pending).planLabel).toBe('SuperGrok Heavy');
});

test('does not infer zero when primary billing reports spending', async () => {
  stub(null);
  for (const field of ['usedCents', 'includedUsedCents', 'onDemandUsedCents'] as const) {
    const before = { ...summary(), [field]: 500 };
    expect(await enrichGrokUsage('selected-account', before)).toBe(before);
  }
});
