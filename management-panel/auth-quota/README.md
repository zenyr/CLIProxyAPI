# Passive quota values in auth cards

Apply `python3 integrate.py /path/to/panel` to the pinned management-panel source
after the existing quota and telemetry overlays. This changes no backend route.

Auth cards first render valid Claude/Codex quota response signals from the
credential metadata. Observations expire after five minutes and keep their
original timestamps. Relative resets use the observation time, not render time.
Credential modification invalidates older observations.

Without usable signals, the card reuses its quota store or makes the existing
read-only quota request. A server-declared quota plugin takes precedence over
the built-in direct provider adapter. Automatic requests are throttled and suppressed for
disabled credentials. Existing connection and file-generation guards still
reject responses from obsolete sessions. Manual refresh remains available.

Run `bun test management-panel/auth-quota/passiveQuota.test.ts` in this repository,
then type-check and build the panel with its pinned Bun version. Verify auth cards
without clicking refresh before replacing the installed static asset.
