import { afterEach, expect, test } from 'bun:test';
import { fetchTelemetryDocument } from './telemetryDocument';

const originalFetch = globalThis.fetch;
const expected = new URL('https://cpa.example/v0/resource/plugins/telemetry/index.html');
const signal = new AbortController().signal;

afterEach(() => { globalThis.fetch = originalFetch; });

function response(body: string, options: { url?: string; status?: number; redirected?: boolean } = {}) {
  const result = new Response(body, { status: options.status ?? 200 });
  Object.defineProperties(result, {
    url: { value: options.url ?? expected.href },
    redirected: { value: options.redirected ?? false },
  });
  return result;
}

test('cookie-authenticated gateway receives same-origin credentials without redirect permission', async () => {
  globalThis.fetch = (async (url, options) => {
    expect(url).toBe(expected.href);
    expect(options?.redirect).toBe('error');
    expect(options?.cache).toBe('no-store');
    expect(options?.signal).toBe(signal);
    expect(options?.headers).toBeUndefined();
    if (options?.credentials !== 'same-origin') throw new TypeError('Gateway requires its cookie');
    return response('<html>telemetry</html>');
  }) as typeof fetch;
  expect(await fetchTelemetryDocument(expected, signal)).toBe('<html>telemetry</html>');
});

test.each([
  { status: 302 },
  { status: 403 },
  { redirected: true },
  { url: 'https://login.example/' },
])('rejects an unavailable or substituted document: %j', async options => {
  globalThis.fetch = (async () => response('untrusted', options)) as typeof fetch;
  await expect(fetchTelemetryDocument(expected, signal)).rejects.toThrow('Telemetry document unavailable.');
});

test('rejects oversized documents', async () => {
  globalThis.fetch = (async () => response('x'.repeat(4 * 1024 * 1024 + 1))) as typeof fetch;
  await expect(fetchTelemetryDocument(expected, signal)).rejects.toThrow('Telemetry document too large.');
});
