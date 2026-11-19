package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/api/handlers/management"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/pluginhost"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
	"golang.org/x/crypto/bcrypt"
)

type authenticatedPluginRoute struct{ calls int }

func (p *authenticatedPluginRoute) RegisterManagement(context.Context, pluginapi.ManagementRegistrationRequest) (pluginapi.ManagementRegistrationResponse, error) {
	return pluginapi.ManagementRegistrationResponse{Routes: []pluginapi.ManagementRoute{{Method: "GET", Path: "/v8/management/telemetry/status", Handler: p}}}, nil
}
func (p *authenticatedPluginRoute) HandleManagement(_ context.Context, r pluginapi.ManagementRequest) (pluginapi.ManagementResponse, error) {
	p.calls++
	if !r.ManagementAuthenticated {
		panic("missing host auth marker")
	}
	return pluginapi.ManagementResponse{Body: []byte(`{"ok":true}`)}, nil
}
func TestV8PluginManagementRequiresAuthentication(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg := &config.Config{}
	hash, err := bcrypt.GenerateFromPassword([]byte("owner-secret"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	cfg.RemoteManagement.SecretKey = string(hash)
	p := &authenticatedPluginRoute{}
	h := pluginhost.New()
	h.RegisterPluginForTest("telemetry", pluginapi.Plugin{Capabilities: pluginapi.Capabilities{ManagementAPI: p}})
	handler := management.NewHandler(cfg, "", nil)
	handler.SetLocalPassword("owner-secret")
	s := &Server{cfg: cfg, engine: gin.New(), mgmt: handler, pluginHost: h}
	s.managementRoutesEnabled.Store(true)
	s.refreshPluginManagementRoutes()
	s.engine.NoRoute(s.pluginManagementNoRoute)
	for _, authorized := range []bool{false, true} {
		req := httptest.NewRequest("GET", "/v8/management/telemetry/status", nil)
		req.RemoteAddr = "127.0.0.1:12345"
		req.Header.Set("ManagementAuthenticated", "true")
		if authorized {
			req.Header.Set("Authorization", "Bearer owner-secret")
		}
		rec := httptest.NewRecorder()
		s.engine.ServeHTTP(rec, req)
		want := http.StatusUnauthorized
		if authorized {
			want = http.StatusOK
		}
		if rec.Code != want {
			t.Fatalf("authorized=%v: %d %s", authorized, rec.Code, rec.Body.String())
		}
	}
	if p.calls != 1 {
		t.Fatalf("unauthorized request reached plugin: %d", p.calls)
	}
}

func TestRegisteredManagementRouteKeysIncludesV8(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s := &Server{engine: gin.New()}
	s.engine.GET("/v8/management/config", func(*gin.Context) {})
	s.engine.GET("/v0/management/config", func(*gin.Context) {})
	keys := s.registeredManagementRouteKeys()
	if _, ok := keys["GET /v8/management/config"]; !ok {
		t.Fatal("v8 reserved route absent")
	}
	if _, ok := keys["GET /v0/management/config"]; !ok {
		t.Fatal("legacy reserved route absent")
	}
}
