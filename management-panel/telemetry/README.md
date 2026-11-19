# Same-origin telemetry menu bridge

Source target: Cli-Proxy-API-Management-Center commit
`714de0760a3ce86094b178fb46f834d34bc4a2a5` (the installed v8 panel base).

Run `python3 integrate.py /path/to/panel-source` after the existing pinned
management-panel feature patches. This patch only changes imports, the telemetry bridge
hook, and the generic iframe ref; it preserves the existing cpa-quota Harness
panel integration. Build with the panel's pinned Bun lockfile. Do not patch a
minified live HTML file or replace the installed panel before integration tests.

The telemetry iframe uses `sandbox="allow-scripts"` without `allow-same-origin`,
so it cannot read the parent DOM or same-origin storage. Its source URL must
still match the parent's origin and the exact telemetry resource path.
On each iframe load, the parent closes the previous document's channel and
transfers a new MessagePort in `{type:'cpa:telemetry:init'}`. The wildcard target
is required for the opaque sandbox origin; this message contains no credentials.
The child validates the init source and the parent's origin before accepting it.
Requests and replies use only that port. Old document replies are discarded.
The parent checks route/parameter allowlists and uses its existing API client;
no key enters the iframe or a URL.
The v8 host supports `/v8/management/telemetry/*` plugin management routes. Only
the authenticated dispatcher supplies `ManagementAuthenticated: true` to the
plugin. Resource requests cannot set this property through headers or queries.
The child HTML permits `frame-ancestors 'self'`, keeps responses `no-store`, and
keeps legacy public data endpoints unauthorized. Direct page navigation shows
an instruction to open the CPA menu instead of asking for another key.

## Verified build

The integration was built with Bun 1.3.14 after applying the existing
`cpa-quota` v8 panel overlay to the pinned upstream source. `tsc` and Vite passed.
The parent bridge tests run with:

```sh
bun test management-panel/telemetry/telemetryBridge.test.ts
```

Rebuild procedure (do not run against live HTML): prepare the upstream revision
using `scripts/panel.py` from the existing cpa-quota repository, apply its v8
feature overlay, then run this directory's `integrate.py` on that source tree.
Run `bun install --frozen-lockfile` and `bun run build` with Bun 1.3.14 in the
prepared tree. Preserve its `bun.lock` and existing quota-panel features.
Install only after testing the host's auth marker and the child's matching
bridge protocol together; all three pieces are required for authenticated data.
