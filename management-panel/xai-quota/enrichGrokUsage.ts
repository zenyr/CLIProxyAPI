import type { XaiBillingSummary } from '@/types';
import { apiCallApi } from '@/services/api';
import { parseGrokUsage } from './grokUsage';

export async function enrichGrokUsage(
  authIndex: string,
  summary: XaiBillingSummary
): Promise<XaiBillingSummary> {
  if (
    summary.mode !== 'billing' ||
    summary.periodType !== 'weekly' ||
    summary.usagePercent !== null ||
    !summary.grokPrimaryPeriod
  )
    return summary;
  try {
    const result = await apiCallApi.request({
      authIndex,
      method: 'POST',
      url: 'https://grok.com/grok_api_v2.GrokBuildBilling/GetGrokCreditsConfig',
      header: {
        Authorization: 'Bearer $TOKEN$',
        Origin: 'https://grok.com',
        Referer: 'https://grok.com/?_s=usage',
        Accept: '*/*',
        'Content-Type': 'application/grpc-web+proto',
        'x-grpc-web': '1',
        'x-user-agent': 'connect-es/2.1.1',
        'User-Agent': 'CLIProxyAPI',
      },
      data: String.fromCharCode(0, 0, 0, 0, 2, 8, 0),
      response_encoding: 'base64',
    });
    if (
      result.statusCode !== 200 ||
      result.bodyEncoding !== 'base64' ||
      typeof result.body !== 'string' ||
      result.body.length > 1398104
    )
      return summary;
    const statuses = Object.entries(result.header)
      .filter(([name]) => name.toLowerCase() === 'grpc-status')
      .flatMap(([, values]) => values);
    if (statuses.some((status) => status !== '0')) return summary;
    const bytes = Uint8Array.from(atob(result.body), (value) => value.charCodeAt(0));
    const usage = parseGrokUsage(bytes, Date.now());
    if (
      !usage ||
      usage.periodType !== summary.grokPrimaryPeriod.type ||
      usage.periodStartNs.toString() !== summary.grokPrimaryPeriod.startNs ||
      usage.periodEndNs.toString() !== summary.grokPrimaryPeriod.endNs
    )
      return summary;
    return {
      ...summary,
      usagePercent: usage.percent,
      usageSource: 'grok-grpc',
    };
  } catch {
    return summary;
  }
}
