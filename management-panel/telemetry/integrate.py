"""Add the telemetry-only owner API bridge to the pinned management UI source."""
from pathlib import Path
import shutil
import sys

source = Path(sys.argv[1])
page = source / 'src/features/plugins/PluginResourcePage.tsx'
text = page.read_text()
if 'connectTelemetryFrame' in text:
    raise SystemExit('Telemetry bridge already present')
anchor = "  const iframeSrc = resource ? resolvePluginAssetURL(resource.menu.path, apiBase) : '';"
if text.count(anchor) != 1 or "import styles from './PluginResourcePage.module.scss';" not in text:
    raise SystemExit('Unsupported management panel source')
text = text.replace('useMemo, useState', 'useMemo, useRef, useState', 1)
text = text.replace("import styles from './PluginResourcePage.module.scss';", "import styles from './PluginResourcePage.module.scss';\nimport { apiClient } from '@/services/api/client';\nimport { connectTelemetryFrame } from './telemetryBridge';", 1)
text = text.replace(anchor, anchor + """
  const frame = useRef<HTMLIFrameElement>(null);
  const disconnect = useRef<(() => void) | undefined>(undefined);
  useEffect(() => () => { disconnect.current?.(); disconnect.current = undefined; }, [connected, iframeSrc, pluginID]);
  const connectTelemetry = useCallback(() => {
    disconnect.current?.(); disconnect.current = undefined;
    if (!connected || pluginID !== 'telemetry' || !frame.current) return;
    disconnect.current = connectTelemetryFrame(frame.current, window.location.origin, {
      connected: () => useAuthStore.getState().connectionStatus === 'connected',
      revision: () => apiClient.getConnectionRevision(),
      client: () => apiClient.captureConnection(),
    });
  }, [connected, pluginID]);
""", 1)
text = text.replace('<iframe\n', "<iframe\n          ref={frame}\n          onLoad={connectTelemetry}\n          sandbox={pluginID === 'telemetry' ? 'allow-scripts' : undefined}\n")
text = text.replace(anchor, """  const iframeSrc = useMemo(() => {
    const resolved = resource ? resolvePluginAssetURL(resource.menu.path, apiBase) : '';
    if (!resolved || pluginID !== 'telemetry') return resolved;
    const url = new URL(resolved, window.location.href);
    return url.origin === window.location.origin && url.pathname === '/v0/resource/plugins/telemetry/index.html' ? resolved : '';
  }, [resource, apiBase, pluginID]);""", 1)
page.write_text(text)
shutil.copyfile(Path(__file__).with_name('telemetryBridge.ts'), page.with_name('telemetryBridge.ts'))
