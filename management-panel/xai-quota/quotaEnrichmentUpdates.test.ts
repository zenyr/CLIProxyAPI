import { afterEach, beforeEach, expect, setSystemTime, test } from 'bun:test';
import type { QuotaAdapter } from '@/features/quota/providers';
import { XAI_CONFIG } from '@/features/quota/providers/xai/data';
import { grokPrimaryPeriod } from '@/features/quota/providers/xai/grokPeriod';
import { enrichQuotaInBackground } from '@/features/quota/quotaEnrichment';
import { useQuotaStore } from '@/stores/useQuotaStore';
import { apiCallApi, type ApiCallResult } from '@/services/api';
import { buildXaiBillingSummary } from '@/utils/quota';
import { getQuotaCacheKey } from '@/utils/quota/identity';
import i18n from '@/i18n';

const original = apiCallApi.request;
beforeEach(() => setSystemTime(new Date('2026-11-22T00:00:00Z')));
afterEach(() => {
  apiCallApi.request = original;
  useQuotaStore.getState().clearQuotaCache();
  setSystemTime();
});

for (const stale of [false, true]) {
  test(`independent enrichment ${stale ? 'rejects stale usage after plan update' : 'keeps the plan when usage completes'}`, async () => {
    const file = { name: 'independent.json', type: 'xai', auth_index: 'independent' };
    const key = getQuotaCacheKey(file);
    const raw = {
      currentPeriod: {
        type: 'weekly',
        start: '2026-11-21T07:12:17.128629Z',
        end: '2026-11-28T07:12:17.128629Z',
      },
    };
    const data = { ...buildXaiBillingSummary(raw)!, grokPrimaryPeriod: grokPrimaryPeriod(raw) };
    const state = XAI_CONFIG.buildSuccessState(data);
    useQuotaStore.getState().setXaiQuota({ [key]: state });
    let release!: (value: ApiCallResult) => void;
    let planPublished!: () => void;
    const planReady = new Promise<void>((resolve) => {
      planPublished = resolve;
    });
    const stop = useQuotaStore.subscribe((store) => {
      if (store.xaiQuota[key]?.billing?.planLabel === 'SuperGrok Heavy') planPublished();
    });
    apiCallApi.request = async ({ url }) =>
      url.startsWith('https://grok.com/')
        ? new Promise<ApiCallResult>((resolve) => {
            release = resolve;
          })
        : {
            statusCode: 200,
            header: {},
            bodyText: '',
            body: { subscription_tier_display: 'SuperGrok Heavy' },
          };
    const pending = enrichQuotaInBackground(
      XAI_CONFIG as unknown as QuotaAdapter,
      file,
      data,
      state,
      i18n.t
    );
    await planReady;
    stop();
    expect(useQuotaStore.getState().xaiQuota[key].billing?.usagePercent).toBeNull();
    const newer = XAI_CONFIG.buildLoadingState();
    if (stale) useQuotaStore.getState().setXaiQuota({ [key]: newer });
    let bytes = Buffer.from(
      '00000000440a4212001a00220b08d18885d8061088f2aa3d2a0b08d1fda9d8061088f2aa3d421c0802120b08d18885d8061088f2aa3d1a0b08d1fda9d8061088f2aa3d580162006801800000000f677270632d7374617475733a300d0a',
      'hex'
    );
    const config = [...bytes.subarray(7, 73), 13, 0, 0, 200, 65];
    bytes = Buffer.from([
      0,
      0,
      0,
      0,
      config.length + 2,
      10,
      config.length,
      ...config,
      ...bytes.subarray(-20),
    ]);
    release({
      statusCode: 200,
      header: {},
      bodyEncoding: 'base64',
      bodyText: '',
      body: bytes.toString('base64'),
    });
    await pending;
    const current = useQuotaStore.getState().xaiQuota[key];
    if (stale) expect(current).toBe(newer);
    else expect(current.billing).toMatchObject({ planLabel: 'SuperGrok Heavy', usagePercent: 25 });
  });
}
