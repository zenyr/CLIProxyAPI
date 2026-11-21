"""Apply Grok usage enrichment to the pinned management panel source."""
from pathlib import Path
import hashlib
import sys

root = Path(sys.argv[1])
source = Path(__file__).parent
updates = []

PATCHES = [('src/features/quota/providers/xai/data.ts',
  '238a6a3c6343a6d19c364f4e8725dd9514c55d2867d38e6142b17943d48a0ac2',
  '2299e68c4a0e9d33d5698fe0aad9e93aaa8a7340a530ee736de72afb20b6a293',
  [('import { normalizeAuthIndex }',
    "import { enrichGrokUsage } from './enrichGrokUsage';\n"
    "import { grokPrimaryPeriod } from './grokPeriod';\n"
    'import { normalizeAuthIndex }'),
   ('  return buildXaiBillingSummary(payload?.config);',
    '  const summary = buildXaiBillingSummary(payload?.config);\n'
    '  return summary ? { ...summary, grokPrimaryPeriod: grokPrimaryPeriod(payload?.config) } : '
    'null;'),
   ('  if (summary) return summary;',
    '  if (summary) return { ...summary, grokPrimaryPeriod: weeklySummary?.grokPrimaryPeriod };'),
   ('  enrichQuota: async (file, summary) => {',
    '  enrichQuota: async (file, summary, _t, publish) => {'),
   ('    return withSubscriptionPlan(summary, await requestXaiSubscription(authIndex));',
    '    let combined = summary;\n'
    '    await Promise.all([\n'
    '      enrichGrokUsage(authIndex, summary).then((usage) => {\n'
    '        if (usage === summary) return;\n'
    '        combined = { ...combined, usagePercent: usage.usagePercent, usageSource: '
    'usage.usageSource };\n'
    '        publish?.(combined);\n'
    '      }),\n'
    '      requestXaiSubscription(authIndex).then((plan) => {\n'
    '        const next = withSubscriptionPlan(combined, plan);\n'
    '        if (next === combined) return;\n'
    '        combined = next;\n'
    '        publish?.(combined);\n'
    '      }),\n'
    '    ]);\n'
    '    return combined;')]),
 ('src/services/api/apiCall.ts',
  '69fb0910fdc0f733317385339473612a7ae367ba568d5eb2ce6a552c660306b1',
  'de7cda101c000c7c517e584af2f13945cb71404dda79133545a2da223fe9a406',
  [('  data?: string;', "  data?: string;\n  response_encoding?: 'base64';"),
   ('  bodyText: string;', '  bodyText: string;\n  bodyEncoding?: string;'),
   ('    const { bodyText, body } = normalizeBody(response?.body);',
    "    const { bodyText, body } = response?.body_encoding === 'base64' && typeof response?.body "
    "=== 'string'\n"
    '      ? { bodyText: response.body, body: response.body }\n'
    '      : normalizeBody(response?.body);'),
   ('      statusCode,\n      header,',
    '      statusCode,\n'
    "      bodyEncoding: typeof response?.body_encoding === 'string' ? response.body_encoding : "
    'undefined,\n'
    '      header,')]),
 ('src/types/quota.ts',
  'a8e1db10aff9049f3c37a4c5eefa16734cddfb0b32749cca92f1d1e8aff2c70a',
  '6613183a4f1ea9a3634037a329657646a3d6310a38a352b9b6b4338235cdcdfa',
  [('export interface XaiBillingSummary {',
    'export interface XaiBillingSummary {\n'
    "  usageSource?: 'grok-grpc';\n"
    "  grokPrimaryPeriod?: { type: 'weekly'; startNs: string; endNs: string };")]),
 ('src/features/quota/providers/index.ts',
  '062a6bc4b01da85f61edb83ae9023f09e0e907bbba26c2b1eb3381430f72784b',
  '1406514223eceb56ef15033632d8a19d11339c8f2aeff116194fdc311771568b',
  [('enrichQuota?: (file: AuthFileItem, data: unknown, t: TFunction) => Promise<unknown>;',
    'enrichQuota?: (file: AuthFileItem, data: unknown, t: TFunction, publish?: (data: unknown) => '
    'void) => Promise<unknown>;')]),
 ('src/features/quota/providers/types.ts',
  '04c421372063a25d3421577f9cbc7cbf3e741fa5c22859ff5464f17cced75364',
  'a0e74b11ce35b1c702bd1d251a99f0d1705a1a5b8b0c848c96d7a0b9335ba16f',
  [('enrichQuota?: (file: AuthFileItem, data: TData, t: TFunction) => Promise<TData>;',
    'enrichQuota?: (file: AuthFileItem, data: TData, t: TFunction, publish?: (data: TData) => '
    'void) => Promise<TData>;')]),
 ('src/features/quota/quotaEnrichment.ts',
  '67529ccd37ab439e9354dc7b855b21009b4d479e3666084c950c372f227658cf',
  'fc6277163e19961e2e7e9c803027c659564f859314098c9aad7cfdefcd2d81fd',
  [("import type { TFunction } from 'i18next';\n"
    "import type { AuthFileItem } from '@/types';\n"
    'import {\n'
    '  captureQuotaCacheGeneration,\n'
    '  commitIfQuotaCacheCurrent,\n'
    '  useQuotaStore,\n'
    "} from '@/stores/useQuotaStore';\n"
    "import { getQuotaCacheKey } from '@/utils/quota/identity';\n"
    "import type { QuotaAdapter, QuotaCardState, QuotaMapUpdater } from './providers';\n"
    '\n'
    '/** Optional metadata must neither delay quota rendering nor replace a newer result. */\n'
    'export async function enrichQuotaInBackground(\n'
    '  adapter: QuotaAdapter,\n'
    '  file: AuthFileItem,\n'
    '  data: unknown,\n'
    '  expectedState: QuotaCardState,\n'
    '  t: TFunction\n'
    '): Promise<void> {\n'
    '  if (!adapter.enrichQuota) return;\n'
    '  const cacheKey = getQuotaCacheKey(file);\n'
    '  const currentState = () => adapter.storeSelector(useQuotaStore.getState())[cacheKey];\n'
    '  if (currentState() !== expectedState) return;\n'
    '  const generation = captureQuotaCacheGeneration(file.name);\n'
    '\n'
    '  try {\n'
    '    const enriched = await adapter.enrichQuota(file, data, t);\n'
    '    if (enriched === data) return;\n'
    '    commitIfQuotaCacheCurrent(generation, () => {\n'
    '      const setQuota = useQuotaStore.getState()[adapter.storeSetter] as QuotaMapUpdater;\n'
    '      setQuota((prev) => {\n'
    '        if (prev[cacheKey] !== expectedState) return prev;\n'
    '        return { ...prev, [cacheKey]: adapter.buildSuccessState(enriched) };\n'
    '      });\n'
    '    });\n'
    '  } catch {\n'
    '    // Keep the successful quota and its original plan fallback on optional failures.\n'
    '  }\n'
    '}\n',
    "import type { TFunction } from 'i18next';\n"
    "import type { AuthFileItem } from '@/types';\n"
    'import {\n'
    '  captureQuotaCacheGeneration,\n'
    '  commitIfQuotaCacheCurrent,\n'
    '  useQuotaStore,\n'
    "} from '@/stores/useQuotaStore';\n"
    "import { getQuotaCacheKey } from '@/utils/quota/identity';\n"
    "import type { QuotaAdapter, QuotaCardState, QuotaMapUpdater } from './providers';\n"
    '\n'
    '/** Optional metadata must neither delay quota rendering nor replace a newer result. */\n'
    'export async function enrichQuotaInBackground(\n'
    '  adapter: QuotaAdapter,\n'
    '  file: AuthFileItem,\n'
    '  data: unknown,\n'
    '  expectedState: QuotaCardState,\n'
    '  t: TFunction\n'
    '): Promise<void> {\n'
    '  if (!adapter.enrichQuota) return;\n'
    '  const cacheKey = getQuotaCacheKey(file);\n'
    '  if (adapter.storeSelector(useQuotaStore.getState())[cacheKey] !== expectedState) return;\n'
    '  const generation = captureQuotaCacheGeneration(file.name);\n'
    '  let latestData = data;\n'
    '  let latestState = expectedState;\n'
    '  const publish = (enriched: unknown) => {\n'
    '    if (enriched === latestData) return;\n'
    '    commitIfQuotaCacheCurrent(generation, () => {\n'
    '      const setQuota = useQuotaStore.getState()[adapter.storeSetter] as QuotaMapUpdater;\n'
    '      setQuota((prev) => {\n'
    '        if (prev[cacheKey] !== latestState) return prev;\n'
    '        latestData = enriched;\n'
    '        latestState = adapter.buildSuccessState(enriched);\n'
    '        return { ...prev, [cacheKey]: latestState };\n'
    '      });\n'
    '    });\n'
    '  };\n'
    '  try {\n'
    '    publish(await adapter.enrichQuota(file, data, t, publish));\n'
    '  } catch {\n'
    '    // Keep each already-published result when another optional lookup fails.\n'
    '  }\n'
    '}\n')])]

for relative, before, after, replacements in PATCHES:
    path = root / relative
    if path.is_symlink():
        raise SystemExit(f"Panel source is a symlink: {relative}")
    data = path.read_bytes()
    digest = hashlib.sha256(data).hexdigest()
    if digest == after:
        continue
    if digest != before:
        raise SystemExit(f"Panel source differs: {relative}")
    text = data.decode()
    for old, new in replacements:
        if text.count(old) != 1:
            raise SystemExit(f"Panel anchor differs: {relative}")
        text = text.replace(old, new, 1)
    updates.append((path, text.encode()))

COPIES = [
    ('grokUsage.ts', 'src/features/quota/providers/xai/grokUsage.ts'),
    ('grokPeriod.ts', 'src/features/quota/providers/xai/grokPeriod.ts'),
    ('enrichGrokUsage.ts', 'src/features/quota/providers/xai/enrichGrokUsage.ts'),
    ('grokUsage.test.ts', 'tests/grokUsageParser.test.ts'),
    ('grokPeriod.test.ts', 'tests/grokPeriod.test.ts'),
    ('apiCallBinary.test.ts', 'tests/apiCallBinary.test.ts'),
    ('quotaEnrichmentUpdates.test.ts', 'tests/quotaEnrichmentUpdates.test.ts'),
    ('enrichGrokUsage.test.ts', 'tests/grokUsageEnrichment.test.ts'),
]
for name, relative in COPIES:
    path = root / relative
    data = (source / name).read_bytes()
    if name in ('grokUsage.test.ts', 'grokPeriod.test.ts'):
        data = data.replace(b"from './grokUsage'", b"from '@/features/quota/providers/xai/grokUsage'")
        data = data.replace(b"from './grokPeriod'", b"from '@/features/quota/providers/xai/grokPeriod'")
    if path.is_symlink() or (path.exists() and path.read_bytes() != data):
        raise SystemExit(f"Panel source differs: {relative}")
    updates.append((path, data))

for path, data in updates:
    path.write_bytes(data)
