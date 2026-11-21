package management

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/quotaquery"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
)

func (h *Handler) SetQuotaService(service *quotaquery.Service) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.quotaService = service
}

// FetchClaudeUsage runs only the host-owned fixed-endpoint quota request.
func (h *Handler) FetchClaudeUsage(ctx context.Context, a *coreauth.Auth) (quotaquery.Result, error) {
	return h.fetchClaudeQuotaEndpoint(ctx, a, quotaquery.UsageURL)
}

func (h *Handler) FetchClaudeCreditRead(ctx context.Context, a *coreauth.Auth, kind string) (quotaquery.Result, error) {
	var endpoint string
	switch kind {
	case "profile":
		endpoint = "https://api.anthropic.com/api/oauth/profile"
	case "credits":
		endpoint = quotaquery.UsageURL + "?cedar_ember=1&skip_spend=1"
	default:
		return quotaquery.Result{}, quotaquery.ErrUnavailable
	}
	return h.fetchClaudeQuotaEndpoint(ctx, a, endpoint)
}

func (h *Handler) fetchClaudeQuotaEndpoint(ctx context.Context, a *coreauth.Auth, endpoint string) (quotaquery.Result, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return quotaquery.Result{}, quotaquery.ErrUnavailable
	}
	token, _ := a.Metadata["access_token"].(string)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Anthropic-Beta", "oauth-2025-04-20")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("Cache-Control", "no-cache, no-store")
	req.Header.Set("User-Agent", "cliproxyapi/quota")
	req.Close = true
	h.mu.Lock()
	client := h.quotaHTTPClient(a)
	h.mu.Unlock()
	if t, ok := client.Transport.(interface{ CloseIdleConnections() }); ok {
		defer t.CloseIdleConnections()
	}
	response, err := client.Do(req)
	if err != nil {
		return quotaquery.Result{}, quotaquery.ErrUnavailable
	}
	defer func() { _ = response.Body.Close() }()
	result := quotaquery.Result{Status: response.StatusCode, Header: make(http.Header)}
	for _, name := range []string{"Content-Type", "Content-Encoding", "Date", "Age", "Retry-After"} {
		if values := response.Header.Values(name); len(values) > 0 {
			result.Header[name] = append([]string(nil), values...)
		}
	}
	if response.StatusCode == http.StatusOK {
		result.Body, err = io.ReadAll(io.LimitReader(response.Body, quotaquery.MaxBody+1))
		if err != nil {
			return quotaquery.Result{}, quotaquery.ErrUnavailable
		}
	}
	return result, nil
}

func (h *Handler) sharedClaudeUsage(c *gin.Context, body apiCallRequest, a *coreauth.Auth) bool {
	if body.Method != "GET" || body.URL != quotaquery.UsageURL || body.Data != "" || body.ProxyURL != "" || a == nil || a.Provider != "claude" {
		return false
	}
	encoding, validEncoding := apiCallResponseEncoding(c, body)
	if !validEncoding {
		return true
	}

	h.mu.Lock()
	service := h.quotaService
	h.mu.Unlock()
	if service == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "quota_service_unavailable"})
		return true
	}
	result, err := service.Get(c.Request.Context(), a.ID)
	if err != nil {
		code := http.StatusBadGateway
		if errors.Is(err, quotaquery.ErrCredential) {
			code = http.StatusForbidden
		}
		c.JSON(code, gin.H{"error": "quota_query_failed"})
		return true
	}
	header := result.Header.Clone()
	if header == nil {
		header = make(http.Header)
	}
	header.Set("X-CPA-Quota-Cache", map[bool]string{true: "hit", false: "miss"}[result.Cached])
	if !result.RetryAt.IsZero() {
		header.Set("Retry-After", strconv.Itoa(max(1, int(time.Until(result.RetryAt).Seconds()))))
	}
	raw := result.Body
	if len(raw) == 0 {
		raw, _ = json.Marshal(map[string]string{"error": "quota_query_unavailable"})
	}
	c.JSON(http.StatusOK, encodeAPICallResponse(result.Status, header, raw, encoding))
	return true
}

// APICallV8 shares Claude usage reads while retaining generic proxy behavior.
func (h *Handler) APICallV8(c *gin.Context) {
	raw, err := io.ReadAll(c.Request.Body)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body"})
		return
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(raw))
	var body apiCallRequest
	if json.Unmarshal(raw, &body) == nil {
		body.Method = strings.ToUpper(strings.TrimSpace(body.Method))
		body.URL = strings.TrimSpace(body.URL)
		body.ProxyURL = strings.TrimSpace(body.ProxyURL)
		a := h.authByIndex(firstNonEmptyString(body.AuthIndexSnake, body.AuthIndexCamel, body.AuthIndexPascal))
		if h.sharedClaudeUsage(c, body, a) {
			return
		}
	}
	h.APICall(c)
}
