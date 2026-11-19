package pluginhost

import (
	"net/http"

	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

// passiveQuotaObservation copies only the selected credential's allowed signals.
func passiveQuotaObservation(auth *coreauth.Auth) *pluginapi.HostQuotaObservation {
	if auth == nil || auth.Quota.ObservedAt.IsZero() || len(auth.Quota.Signals) == 0 {
		return nil
	}
	headers := make(http.Header, len(auth.Quota.Signals))
	for name, value := range auth.Quota.Signals {
		headers.Set(name, value)
	}
	var clean coreauth.QuotaState
	if !clean.ObserveResponseHeadersForProvider(auth.Provider, headers, auth.Quota.ObservedAt) {
		return nil
	}
	return &pluginapi.HostQuotaObservation{ObservedAt: clean.ObservedAt, Signals: clean.Signals}
}
