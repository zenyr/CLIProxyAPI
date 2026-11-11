package management

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/quotaquery"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
)

func TestV8QuotaUsesSharedCache(t *testing.T) {
	m := coreauth.NewManager(nil, nil, nil)
	a := &coreauth.Auth{ID: "a", Provider: "claude", FileName: "a.json", Status: coreauth.StatusActive, Metadata: map[string]any{"access_token": "secret", "expired": "2099-01-01T00:00:00Z"}}
	a.EnsureIndex()
	if _, err := m.Register(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	s := quotaquery.New(m, func(context.Context, *coreauth.Auth) (quotaquery.Result, error) {
		calls.Add(1)
		return quotaquery.Result{Status: 200, Body: json.RawMessage(`{"five_hour":{"utilization":5}}`)}, nil
	})
	defer s.Close()
	if _, err := s.Get(t.Context(), a.ID); err != nil {
		t.Fatal(err)
	}
	h := NewHandler(&config.Config{}, "", m)
	h.SetQuotaService(s)
	router := gin.New()
	router.POST("/requests/api-call", h.APICallV8)
	for range 2 {
		raw, _ := json.Marshal(map[string]string{"auth_index": a.Index, "method": "GET", "url": quotaquery.UsageURL})
		req := httptest.NewRequest("POST", "/requests/api-call", strings.NewReader(string(raw)))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		var response apiCallResponse
		if json.Unmarshal(rec.Body.Bytes(), &response) != nil || rec.Code != 200 || response.StatusCode != 200 {
			t.Fatal(rec.Code, rec.Body.String())
		}
	}
	if calls.Load() != 1 {
		t.Fatal(calls.Load())
	}
}
