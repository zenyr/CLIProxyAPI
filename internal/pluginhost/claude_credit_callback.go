package pluginhost

import (
	"context"
	"crypto/sha256"
	"fmt"

	"github.com/MoeForge/moego/json"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/quotaquery"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
)

type claudeCreditFetcher func(context.Context, *coreauth.Auth, string) (quotaquery.Result, error)

func (h *Host) SetClaudeCreditFetcher(fetch claudeCreditFetcher) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.claudeCreditRead = fetch
}

func (h *Host) callClaudeCreditRead(ctx context.Context, raw []byte) ([]byte, error) {
	if hostCallbackPluginIDFromContext(ctx) != "cpa-quota" {
		return marshalRPCError("quota_request_invalid", "quota_request_invalid"), nil
	}
	var req struct {
		AuthID    string `json:"auth_id"`
		Kind      string `json:"kind"`
		TokenHash string `json:"token_hash"`
	}
	if json.Unmarshal(raw, &req) != nil || req.AuthID == "" || (req.Kind != "profile" && req.Kind != "credits") || len(req.TokenHash) != 64 {
		return marshalRPCError("quota_request_invalid", "quota_request_invalid"), nil
	}
	h.mu.Lock()
	service, fetch := h.quotaService, h.claudeCreditRead
	h.mu.Unlock()
	if service == nil || fetch == nil {
		return marshalRPCError("quota_service_unavailable", "quota_service_unavailable"), nil
	}
	result, err := service.CreditRead(ctx, req.AuthID, func(ctx context.Context, a *coreauth.Auth) (quotaquery.Result, error) {
		token, _ := a.Metadata["access_token"].(string)
		if fmt.Sprintf("%x", sha256.Sum256([]byte(token))) != req.TokenHash {
			return quotaquery.Result{}, quotaquery.ErrCredential
		}
		return fetch(ctx, a, req.Kind)
	})
	if err != nil || len(result.Body) > quotaquery.MaxBody {
		return marshalRPCError("quota_read_failed", "quota_read_failed"), nil
	}
	return marshalRPCResult(result)
}
