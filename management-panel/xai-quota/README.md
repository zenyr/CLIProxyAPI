# Grok quota enrichment

The CLI billing endpoint can publish an active period without a usage percentage.
This overlay queries the same OAuth account through Grok's billing gRPC endpoint
only when the primary weekly percentage is unknown. It preserves the primary period,
plan, wallet, and monthly billing fields. The period type and both boundaries
must match before usage is applied. Product usage is preserved, and nonzero or
unknown product usage prevents an inferred zero. Failures leave usage unknown.

Only an explicitly published protobuf usage scalar updates the percentage. An
omitted scalar remains unknown, even when proto3 consumers would default it to
zero. This avoids presenting withheld or otherwise incomplete usage as 0%.
Malformed frames, timestamps, periods, and gRPC failures also remain unknown.

The backend's v8 management request relay supports opt-in
`response_encoding: "base64"` and returns `body_encoding: "base64"`. Existing
callers retain their text response. Legacy v0 calls ignore the new option. Install the backend change before the panel.
An older backend leaves enrichment unavailable without changing the summary.

Apply to the pinned panel source:

```sh
python3 management-panel/xai-quota/integrate.py /path/to/panel
bun test management-panel/xai-quota/grokUsage.test.ts
python3 management-panel/xai-quota/test_integrate.py /path/to/panel
cd /path/to/panel
bun run verify
```

The installer checks every source and target before writing and installs both
parser and enrichment tests. It is idempotent. It refuses unrelated panel
revisions. The generated single-file HTML must be built from the panel source.

Protocol reference: https://github.com/steipete/CodexBar/blob/main/docs/grok.md

## Rollout boundary

Build only this patch against the actual deployed source revision, preserving its
local Claude quota integration. The prepared release base is `8df5cdb5`; the full
main branch must not replace it without a separate upgrade review.

The operator must stop all CPA clients and confirm no new requests can arrive
before deployment. The current release has no atomic admission/drain operation.
A zero in-flight snapshot alone is insufficient. A temporary interceptor plugin
was evaluated but rejected because it cannot cover Realtime, pre-admission races,
and retries without changing the already-running server.

Before deployment, verify `management.disable-auto-update-panel: true`, launchd
`KeepAlive: true`, and a launch command using the release symlink. Preserve the
current Telemetry plugin version and all unrelated configuration.

After external ingress is quiescent, verify no model requests and no active
Realtime sessions and back up the old binary/panel. Write the new panel to a
sibling temporary file and replace it by atomic rename, without a missing-file
interval. Atomically switch the release symlink, send SIGTERM, verify the restarted service, and only then resume clients.
If verification fails, keep clients stopped. Atomically restore the previous
release symlink and panel, send SIGTERM to the failed candidate process, and wait
for launchd to start the previous binary. Verify its new PID, executable hash,
management readiness, and served panel hash before permitting clients to resume.
Restoring the symlink alone does not replace an already-running process.

Period matching uses nanoseconds and only raw current-period boundaries. Billing
cycle fallback values cannot authorize enrichment. Plan and usage updates publish
independently with the same cache generation guards.
