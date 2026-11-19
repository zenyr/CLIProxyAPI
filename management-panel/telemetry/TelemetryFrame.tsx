import { useEffect, useRef, useState } from 'react';
import { apiClient } from '@/services/api/client';
import { useAuthStore } from '@/stores';
import { createTelemetryBridge } from './telemetryBridge';

type Props = { src: string; title: string; className: string };

/** Fetch an exact local document and give only that sandboxed document a channel. */
export function TelemetryFrame({ src, title, className }: Props) {
  const frame = useRef<HTMLIFrameElement>(null);
  const connectionStatus = useAuthStore(state => state.connectionStatus);
  const apiBase = useAuthStore(state => state.apiBase);
  const managementKey = useAuthStore(state => state.managementKey);
  const [document, setDocument] = useState<{ html: string; generation: string }>();
  const [error, setError] = useState('');
  const revoke = useRef<() => void>(() => {});

  useEffect(() => {
    const controller = new AbortController();
    const origin = window.location.origin;
    const expected = new URL('/v0/resource/plugins/telemetry/index.html', origin);
    const url = new URL(src, origin);
    const generation = Array.from(crypto.getRandomValues(new Uint8Array(32)), n => n.toString(16).padStart(2, '0')).join('');
    const revision = apiClient.getConnectionRevision();
    let claimed = false, disposed = false;
    let bridge: ReturnType<typeof createTelemetryBridge> | undefined;
    setDocument(undefined);
    setError('');
    const close = () => { claimed = true; bridge?.dispose(); };
    revoke.current = close;
    const onReady = (event: MessageEvent) => {
      if (disposed || claimed || event.origin !== 'null' || event.source !== frame.current?.contentWindow ||
          event.data?.type !== 'cpa:telemetry:ready' || event.data?.nonce !== generation) return;
      if (apiClient.getConnectionRevision() !== revision || useAuthStore.getState().connectionStatus !== 'connected') return;
      claimed = true;
      const channel = new MessageChannel();
      bridge = createTelemetryBridge({ port: channel.port1,
        connected: () => useAuthStore.getState().connectionStatus === 'connected',
        revision: () => apiClient.getConnectionRevision(), client: () => apiClient.captureConnection() });
      frame.current!.contentWindow!.postMessage({ type: 'cpa:telemetry:init' }, '*', [channel.port2]);
    };
    window.addEventListener('message', onReady);
    async function load() {
      if (connectionStatus !== 'connected') return;
      if (url.href !== expected.href) { setError('Telemetry must use the local resource URL.'); return; }
      try {
        const response = await fetch(url.href, { credentials: 'omit', redirect: 'error', cache: 'no-store', signal: controller.signal });
        if (!response.ok || response.redirected || response.url !== expected.href) throw Error('Telemetry document unavailable.');
        const html = await response.text();
        if (html.length > 4 * 1024 * 1024) throw Error('Telemetry document too large.');
        if (disposed || apiClient.getConnectionRevision() !== revision) return;
        const bootstrap = JSON.stringify({ parentOrigin: origin, nonce: generation }).replace(/</g, '\\u003c');
        const policy = "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'none'; img-src 'none'; base-uri 'none'; form-action 'none'";
        const prefix = `<meta http-equiv="Content-Security-Policy" content="${policy}"><script>Object.defineProperty(window,'__CPA_TELEMETRY_BOOTSTRAP',{value:Object.freeze(${bootstrap})});</script>`;
        setDocument({ html: prefix + html, generation });
      } catch {
        if (!disposed) setError('Telemetry document unavailable.');
      }
    }
    void load();
    return () => { disposed = true; controller.abort(); close(); window.removeEventListener('message', onReady); };
  }, [src, connectionStatus, apiBase, managementKey]);

  if (error) return <p role="alert">{error}</p>;
  if (!document) return <p>Loading telemetry…</p>;
  return <iframe key={document.generation} ref={frame} srcDoc={document.html} title={title}
    className={className} sandbox="allow-scripts" referrerPolicy="no-referrer"
    onLoad={event => {
      const element = event.currentTarget;
      if (element.dataset.loaded) revoke.current();
      element.dataset.loaded = 'true';
    }} />;
}
