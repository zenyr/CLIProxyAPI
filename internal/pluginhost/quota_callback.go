package pluginhost

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/quotaquery"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

func (h *Host) SetQuotaService(s *quotaquery.Service) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.quotaService = s
}

func (h *Host) callHostQuotaFetch(ctx context.Context, raw []byte) ([]byte, error) {
	var request pluginapi.HostQuotaFetchRequest
	if json.Unmarshal(raw, &request) != nil || request.Provider != "claude" || request.AuthID == "" {
		return marshalRPCError("quota_request_invalid", "quota_request_invalid"), nil
	}
	a, err := h.authByIndex(request.AuthIndex)
	if err != nil || a.ID != request.AuthID || a.Provider != "claude" {
		return marshalRPCError("quota_identity_mismatch", "quota_identity_mismatch"), nil
	}
	h.mu.Lock()
	service := h.quotaService
	h.mu.Unlock()
	if service == nil {
		return marshalRPCError("quota_service_unavailable", "quota_service_unavailable"), nil
	}
	result, err := service.Snapshot(a.ID)
	if err != nil {
		code := "quota_service_unavailable"
		if errors.Is(err, quotaquery.ErrCredential) {
			code = "quota_credential_unavailable"
		}
		return marshalRPCError(code, code), nil
	}
	account, _ := a.Metadata["account_uuid"].(string)
	current, err := h.authByIndex(request.AuthIndex)
	if err != nil || current.ID != a.ID || current.Disabled || current.Provider != "claude" {
		return marshalRPCError("quota_identity_mismatch", "quota_identity_mismatch"), nil
	}
	currentAccount, _ := current.Metadata["account_uuid"].(string)
	organization, _ := a.Metadata["organization_uuid"].(string)
	currentOrganization, _ := current.Metadata["organization_uuid"].(string)
	if currentAccount != account || result.AccountUUID != account || currentOrganization != organization || result.OrganizationUUID != organization {
		return marshalRPCError("quota_identity_mismatch", "quota_identity_mismatch"), nil
	}
	if result.Status == 200 {
		result.Body, err = quotaquery.UsageWindows(result.Body)
		if err != nil {
			return marshalRPCError("quota_response_invalid", "quota_response_invalid"), nil
		}
	}
	return marshalRPCResult(pluginapi.HostQuotaFetchResponse{AuthID: a.ID, AuthIndex: a.Index, Provider: "claude", AccountUUID: account, StatusCode: result.Status, Body: result.Body, Date: result.Header.Get("Date"), Age: result.Header.Get("Age"), FetchedAt: result.At, RetryAt: result.RetryAt, Cached: result.Cached})
}
