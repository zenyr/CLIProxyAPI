package pluginhost

import (
	"context"

	"github.com/MoeForge/moego/json"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

// callHostQuotaObserve exposes only normalized quota data to telemetry consumers.
func (h *Host) callHostQuotaObserve(ctx context.Context, raw []byte) ([]byte, error) {
	var req pluginapi.HostQuotaObserveRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, err
	}
	auth, err := h.authByIndex(req.AuthIndex)
	if err != nil {
		return nil, err
	}
	quota, handled, err := h.FetchQuota(ctx, pluginapi.QuotaFetchRequest{AuthIndex: auth.Index, AuthID: auth.ID, Provider: auth.Provider, Metadata: auth.Metadata, Attributes: auth.Attributes})
	if err != nil {
		return nil, err
	}
	return marshalRPCResult(pluginapi.HostQuotaObserveResponse{Handled: handled, Quota: quota})
}
