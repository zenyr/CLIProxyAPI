# Same-origin telemetry menu bridge

Source target: Cli-Proxy-API-Management-Center commit
`714de0760a3ce86094b178fb46f834d34bc4a2a5` (the installed v8 panel base).

Run `python3 integrate.py /path/to/panel-source` after the existing pinned
management-panel feature patches. This patch adds the telemetry-specific frame
branch and preserves the existing cpa-quota Harness integration. Build with the
panel's pinned Bun lockfile. Do not patch a
minified live HTML file or replace the installed panel before integration tests.

The parent fetches only the exact local telemetry HTML URL with same-origin cookies
and redirects rejected. Cookies support an outer authentication gateway and never
enter the iframe. It renders that verified HTML using `srcDoc`
inside `sandbox="allow-scripts"`, without `allow-same-origin`. A per-document
random nonce and parent origin are injected as immutable bootstrap data.
The child creates its MessageChannel and sends one port with its readiness
nonce to the exact parent origin. Only that received document-bound port is
accepted. The parent never sends a port back to a WindowProxy. A subsequent load
revokes the received port without reissuing one. The parent observes login key and API changes and recreates the document.
Each channel captures its client and connection revision at creation, rejecting
requests after any revision change. Neither init nor replies contain credentials.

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
Apply `../auth-quota/integrate.py` afterward to seed Auth Files cards from
passive response headers and reuse existing quota requests for missing values.
Install only after testing the host's auth marker and the child's matching
bridge protocol together; all three pieces are required for authenticated data.

Before each GET, the parent probes the document-owned port. Only a live child
endpoint acknowledges it. No acknowledgment within three seconds means no GET.
Removing the frame revokes synchronously through its ref and layout cleanup;
revocation also resolves outstanding probes without starting queries. A request
already authorized while the document was live may finish, but its result is
still discarded after revocation or a login revision change.

## Browser regressions

The `tests/*.cjs` scripts run against an isolated synthetic canary at
`http://127.0.0.1:28317`, never the production listener. They require Playwright
(`PLAYWRIGHT_MODULE` may select an installed module) and optionally
`CHROME_EXECUTABLE`. The canary uses only the fixed `synthetic-auth-canary` key.

- `srcdoc-canary.cjs`: query, isolation, remount nonce, redirect and logout.
- `ready-race-canary.cjs`: queued ready followed by document replacement.
- `queued-query-canary.cjs`: queued query after child exit, with parent load
  revocation deliberately delayed; no GET may start without a live response.

These scripts invoke the query's DOM handler because inactive cross-site-frame
pointer automation did not invoke it. They do not claim trusted-click coverage.

## Observable cancellation boundary

The parent blocks new queries after it observes frame removal, navigation load,
logout, or a connection revision change. Queries with no live probe response do
not start. A probe response sent while the child was live may remain queued
after the child exits, so a read may start before the parent observes that exit.
The old document's port cannot deliver its response to a replacement document.
No finite acknowledgment chain can atomically synchronize an unobserved browser
document teardown with a network request. We do not promise zero server work
after an unobservable child exit. Revocation and stale-result isolation are the
security guarantees; read-only requests already admitted may finish.
