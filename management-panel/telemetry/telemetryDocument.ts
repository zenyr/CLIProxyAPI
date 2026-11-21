/** Fetch the local document through cookie-authenticated gateways without following redirects. */
export async function fetchTelemetryDocument(expected: URL, signal: AbortSignal): Promise<string> {
  const response = await fetch(expected.href, {
    credentials: 'same-origin',
    redirect: 'error',
    cache: 'no-store',
    signal,
  });
  if (!response.ok || response.redirected || response.url !== expected.href) {
    throw Error('Telemetry document unavailable.');
  }
  const html = await response.text();
  if (html.length > 4 * 1024 * 1024) throw Error('Telemetry document too large.');
  return html;
}
