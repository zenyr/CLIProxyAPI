/** One capability channel per loaded, sandboxed telemetry document. */
export type TelemetryBridgeOptions = {
  port: Pick<MessagePort, 'postMessage' | 'close' | 'start' | 'onmessage'>;
  connected: () => boolean;
  current?: () => boolean;
  revision: () => number;
  client: () => { get(path: string, options: { params: Record<string, string> }): Promise<unknown> };
};

const paths = new Set(['status', 'requests', 'body', 'filters', 'quotas']);
const parameters = new Set(['from', 'to', 'provider', 'account', 'window', 'model', 'status', 'cursor', 'limit', 'request_id']);

export function createTelemetryBridge(options: TelemetryBridgeOptions) {
  let disposed = false;
  const revision = options.revision();
  const client = options.client();
  const pending = new Set<string>();
  const probes = new Map<string, { resolve: (live: boolean) => void; timer: ReturnType<typeof setTimeout> }>();
  const current = () => !disposed && (options.current?.() ?? true);
  const alive = () => new Promise<boolean>(resolve => {
    const id = Array.from(crypto.getRandomValues(new Uint8Array(16)), n => n.toString(16).padStart(2, '0')).join('');
    const timer = setTimeout(() => { probes.delete(id); resolve(false); }, 3000);
    probes.set(id, { resolve, timer });
    try { options.port.postMessage({ type: 'cpa:telemetry:probe', id }); }
    catch { probes.delete(id); clearTimeout(timer); resolve(false); }
  });
  const handle = async (event: MessageEvent) => {
    if (!current()) return;
    const message = event.data;
    if (message?.type === 'cpa:telemetry:alive' && typeof message.id === 'string') {
      const probe = probes.get(message.id);
      if (probe) { probes.delete(message.id); clearTimeout(probe.timer); probe.resolve(true); }
      return;
    }
    if (!message || message.type !== 'cpa:telemetry:request' ||
        typeof message.id !== 'string' || !/^[a-zA-Z0-9_-]{1,128}$/.test(message.id)) return;
    const reply = (ok: boolean, value: unknown) => {
      if (current()) {
        options.port.postMessage({ type: 'cpa:telemetry:response', id: message.id, ok,
          ...(ok ? { data: value } : { error: value }) });
      }
    };
    if (!options.connected() || options.revision() !== revision) { reply(false, 'connection_changed'); return; }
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
    try {
      if (!await alive() || !current()) return;
      if (!options.connected() || options.revision() !== revision) { reply(false, 'connection_changed'); return; }
      const result = await client.get(`/telemetry/${message.path}`, { params });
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
  return { handle, dispose: () => {
    disposed = true; pending.clear();
    for (const probe of probes.values()) { clearTimeout(probe.timer); probe.resolve(false); }
    probes.clear(); options.port.onmessage = null; options.port.close();
  } };
}

/** A received port stays bound to its creating document, even if WindowProxy navigates. */
export function createTelemetryReadyReceiver(options: Omit<TelemetryBridgeOptions, 'port'> & {
  nonce: string;
  frame: () => Window | null;
}) {
  const revision = options.revision();
  let claimed = false;
  let bridge: ReturnType<typeof createTelemetryBridge> | undefined;
  return {
    handle(event: MessageEvent) {
      if (claimed || !options.frame() || event.source !== options.frame() || event.origin !== 'null' ||
          event.data?.type !== 'cpa:telemetry:ready' || event.data?.nonce !== options.nonce ||
          event.ports?.length !== 1 || !options.connected() || options.revision() !== revision) return;
      claimed = true;
      const source = event.source;
      bridge = createTelemetryBridge({ ...options, current: () => options.frame() === source, port: event.ports[0] });
    },
    revoke() { claimed = true; bridge?.dispose(); },
  };
}
