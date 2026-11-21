import type { TFunction } from 'i18next';
import type { AuthFileItem } from '@/types';
import {
  captureQuotaCacheGeneration,
  commitIfQuotaCacheCurrent,
  useQuotaStore,
} from '@/stores/useQuotaStore';
import { getQuotaCacheKey } from '@/utils/quota/identity';
import type { QuotaAdapter, QuotaCardState, QuotaMapUpdater } from './providers';

/** Optional metadata must neither delay quota rendering nor replace a newer result. */
export async function enrichQuotaInBackground(
  adapter: QuotaAdapter,
  file: AuthFileItem,
  data: unknown,
  expectedState: QuotaCardState,
  t: TFunction
): Promise<void> {
  if (!adapter.enrichQuota) return;
  const cacheKey = getQuotaCacheKey(file);
  if (adapter.storeSelector(useQuotaStore.getState())[cacheKey] !== expectedState) return;
  const generation = captureQuotaCacheGeneration(file.name);
  let latestData = data;
  let latestState = expectedState;
  const publish = (enriched: unknown) => {
    if (enriched === latestData) return;
    commitIfQuotaCacheCurrent(generation, () => {
      const setQuota = useQuotaStore.getState()[adapter.storeSetter] as QuotaMapUpdater;
      setQuota((prev) => {
        if (prev[cacheKey] !== latestState) return prev;
        latestData = enriched;
        latestState = adapter.buildSuccessState(enriched);
        return { ...prev, [cacheKey]: latestState };
      });
    });
  };
  try {
    publish(await adapter.enrichQuota(file, data, t, publish));
  } catch {
    // Keep each already-published result when another optional lookup fails.
  }
}
