# Shared Claude quota reads

CPA owns one process-wide Claude usage query service. The v8 management API-call route and `host.quota.fetch` share account-keyed in-flight requests, cached responses, and HTTP 429 cooldowns. The legacy v0 route retains its existing behavior.

The service accepts only active file-backed Claude OAuth credentials from the auth manager. It rechecks the credential before and after fetching the fixed `https://api.anthropic.com/api/oauth/usage` endpoint. It never refreshes OAuth itself. The existing auth-manager lifecycle owns credential refreshes and the existing management transport owns proxy selection. Redirects and request retries are disabled.

Success responses remain cached for one minute. HTTP 429 responses impose five, ten, then fifteen minutes of cooldown. A positive Retry-After can extend that to one hour. Error bodies are discarded. Other failures wait thirty seconds. Account aliases with the same organization and account UUID share one cache entry. Expired idle entries can be evicted at the 1000-entry bound. Four requests can run concurrently.

The plugin callback returns immediately with HTTP status 202 while work is pending. The plugin treats 202 as pending and rechecks after at least 15 seconds without increasing failure backoff. This avoids retaining a plugin callback across provider I/O. Server shutdown cancels and joins all active queries. Cached timestamps preserve data age.

Upgrade CPA before installing a plugin that requires this callback. An old host cannot serve Claude quota to that plugin. The plugin must not bypass the host with a direct usage request.
