package pluginhost

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/http"
	"time"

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
		AuthID    string    `json:"auth_id"`
		Kind      string    `json:"kind"`
		TokenHash string    `json:"token_hash"`
		Deadline  time.Time `json:"deadline"`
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
	deadline := time.Now().Add(40 * time.Second)
	if !req.Deadline.IsZero() && req.Deadline.Before(deadline) {
		deadline = req.Deadline
	}
	ctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	authMatches := func(a *coreauth.Auth) bool {
		token, _ := a.Metadata["access_token"].(string)
		hash := sha256.Sum256([]byte(token))
		return subtle.ConstantTimeCompare([]byte(hex.EncodeToString(hash[:])), []byte(req.TokenHash)) == 1
	}
	result, err := service.CreditRead(ctx, req.AuthID, authMatches, func(ctx context.Context, a *coreauth.Auth) (quotaquery.Result, error) {
		return fetch(ctx, a, req.Kind)
	})
	if errors.Is(err, quotaquery.ErrCredential) {
		return marshalRPCError("quota_credit_credential_mismatch", "quota_credit_credential_mismatch"), nil
	}
	if err != nil || len(result.Body) > quotaquery.MaxBody {
		return marshalRPCError("quota_read_failed", "quota_read_failed"), nil
	}
	return marshalRPCResult(struct {
		Status int         `json:"status"`
		Header http.Header `json:"header"`
		Body   []byte      `json:"body"`
	}{result.Status, result.Header, []byte(result.Body)})
}
