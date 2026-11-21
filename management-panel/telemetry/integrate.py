"""Add the sandboxed owner API bridge to the pinned management UI source."""
from pathlib import Path
import shutil
import sys

source = Path(sys.argv[1])
page = source / 'src/features/plugins/PluginResourcePage.tsx'
text = page.read_text()
if 'TelemetryFrame' in text:
    raise SystemExit('Telemetry bridge already present')
anchor = "import styles from './PluginResourcePage.module.scss';"
branch = '      ) : (\n        <iframe'
if text.count(anchor) != 1 or text.count(branch) != 1:
    raise SystemExit('Unsupported management panel source')
text = text.replace(anchor, anchor + "\nimport { TelemetryFrame } from './TelemetryFrame';", 1)
text = text.replace(branch, '''      ) : resource.pluginID === 'telemetry' ? (
        <TelemetryFrame src={iframeSrc} title={resource.label} className={styles.frame} />
      ) : (
        <iframe''', 1)
page.write_text(text)
for name in ('telemetryBridge.ts', 'telemetryDocument.ts', 'TelemetryFrame.tsx'):
    shutil.copyfile(Path(__file__).with_name(name), page.with_name(name))
