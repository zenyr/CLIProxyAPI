package management

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/MoeForge/moego/base64"
	"github.com/MoeForge/moego/json"
	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/quotaquery"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
)

func TestV8BinaryQuotaPreservesSharedCache(t *testing.T) {
	manager := coreauth.NewManager(nil, nil, nil)
	auth := &coreauth.Auth{ID: "binary-quota", Provider: "claude", FileName: "binary-quota.json", Status: coreauth.StatusActive,
		Metadata: map[string]any{"access_token": "test-token", "expired": "2099-01-01T00:00:00Z"}}
	auth.EnsureIndex()
	if _, errRegister := manager.Register(t.Context(), auth); errRegister != nil {
		t.Fatal(errRegister)
	}
	var calls atomic.Int32
	payload := []byte(`{"five_hour":{"utilization":5}}`)
	service := quotaquery.New(manager, func(context.Context, *coreauth.Auth) (quotaquery.Result, error) {
		calls.Add(1)
		return quotaquery.Result{Status: http.StatusOK, Body: payload}, nil
	})
	defer service.Close()
	if _, errGet := service.Get(t.Context(), auth.ID); errGet != nil {
		t.Fatal(errGet)
	}
	handler := NewHandler(&config.Config{}, "", manager)
	handler.SetQuotaService(service)
	router := gin.New()
	router.POST("/", func(c *gin.Context) { c.Set(ConfigV8ContextKey, true); handler.APICallV8(c) })
	for range 2 {
		request := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"auth_index":"`+auth.Index+`","method":"GET","url":"`+quotaquery.UsageURL+`","response_encoding":"base64"}`))
		request.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		var response apiCallResponse
		if errDecode := json.Unmarshal(recorder.Body.Bytes(), &response); errDecode != nil {
			t.Fatal(errDecode)
		}
		raw, errDecode := base64.StdEncoding.DecodeString(response.Body)
		if errDecode != nil {
			t.Fatal(errDecode)
		}
		if recorder.Code != http.StatusOK || response.BodyEncoding != "base64" || !bytes.Equal(raw, payload) {
			t.Fatalf("shared response was not encoded: %+v", response)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("shared fetch count = %d, want 1", calls.Load())
	}
}
