/** One capability channel per loaded, sandboxed telemetry document. */
export type TelemetryBridgeOptions = {
  port: Pick<MessagePort, 'postMessage' | 'close' | 'start' | 'onmessage'>;
  connected: () => boolean;
  revision: () => number;
  client: () => { get(path: string, options: { params: Record<string, string> }): Promise<unknown> };
};

const paths = new Set(['status', 'requests', 'body', 'filters', 'quotas']);
const parameters = new Set(['from', 'to', 'provider', 'account', 'window', 'model', 'status', 'cursor', 'limit', 'request_id']);

export function createTelemetryBridge(options: TelemetryBridgeOptions) {
  let disposed = false;
  const pending = new Set<string>();
  const handle = async (event: MessageEvent) => {
    if (disposed) return;
    const message = event.data;
    if (!message || message.type !== 'cpa:telemetry:request' ||
        typeof message.id !== 'string' || !/^[a-zA-Z0-9_-]{1,128}$/.test(message.id)) return;
    const reply = (ok: boolean, value: unknown) => {
      if (!disposed) {
        options.port.postMessage({ type: 'cpa:telemetry:response', id: message.id, ok,
          ...(ok ? { data: value } : { error: value }) });
      }
    };
    if (!options.connected()) { reply(false, 'connection_required'); return; }
    if (!paths.has(message.path) || !message.params || typeof message.params !== 'object' ||
        Array.isArray(message.params)) { reply(false, 'invalid_request'); return; }
    const params: Record<string, string> = {};
    for (const [key, value] of Object.entries(message.params)) {
      if (!parameters.has(key) || !['string', 'number'].includes(typeof value) || String(value).length > 2048) {
        reply(false, 'invalid_parameters'); return;
      }
      params[key] = String(value);
    }
    if (pending.has(message.id)) return;
    if (pending.size >= 4) { reply(false, 'busy'); return; }
    pending.add(message.id);
    const revision = options.revision();
    try {
      const result = await options.client().get(`/telemetry/${message.path}`, { params });
      if (!options.connected() || options.revision() !== revision) { reply(false, 'connection_changed'); return; }
      if (JSON.stringify(result).length > 8 * 1024 * 1024) { reply(false, 'response_too_large'); return; }
      reply(true, result);
    } catch {
      reply(false, 'request_failed');
    } finally {
      pending.delete(message.id);
    }
  };
  options.port.onmessage = event => { void handle(event); };
  options.port.start();
  return { handle, dispose: () => { disposed = true; pending.clear(); options.port.onmessage = null; options.port.close(); } };
}

/** The wildcard only transfers a fresh port to the validated opaque child, never credentials. */
export function connectTelemetryFrame(frame: HTMLIFrameElement, origin: string,
  options: Omit<TelemetryBridgeOptions, 'port'>) {
  const url = new URL(frame.src, origin);
  if (url.origin !== origin || url.pathname !== '/v0/resource/plugins/telemetry/index.html' ||
      frame.getAttribute('sandbox') !== 'allow-scripts' || !frame.contentWindow) return undefined;
  const channel = new MessageChannel();
  const bridge = createTelemetryBridge({ ...options, port: channel.port1 });
  try {
    frame.contentWindow.postMessage({ type: 'cpa:telemetry:init' }, '*', [channel.port2]);
  } catch {
    bridge.dispose(); channel.port2.close(); return undefined;
  }
  return bridge.dispose;
}
