package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/pluginhost"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

type frontendRouteTestPlugin struct{ calls int }

func (p *frontendRouteTestPlugin) RegisterManagement(context.Context, pluginapi.ManagementRegistrationRequest) (pluginapi.ManagementRegistrationResponse, error) {
	return pluginapi.ManagementRegistrationResponse{FrontendRoutes: []pluginapi.FrontendRoute{
		{Method: "POST", Path: "/v1/claude/artifacts/fetch", Handler: p},
		{Method: "GET", Path: "/v1/models", Handler: p},
	}}, nil
}
func (p *frontendRouteTestPlugin) HandleManagement(_ context.Context, req pluginapi.ManagementRequest) (pluginapi.ManagementResponse, error) {
	p.calls++
	return pluginapi.ManagementResponse{StatusCode: 200, Headers: http.Header{"Content-Type": {"application/json"}}, Body: req.Body}, nil
}

func TestPluginFrontendUsesOrdinaryAPIAuthentication(t *testing.T) {
	host := pluginhost.New()
	server := newTestServerWithOptions(t, WithPluginHost(host))
	plugin := &frontendRouteTestPlugin{}
	host.RegisterPluginForTest("artifact", pluginapi.Plugin{SchemaVersion: 6, Capabilities: pluginapi.Capabilities{ManagementAPI: plugin}})
	server.RefreshPluginManagementRoutes()
	if server.managementRoutesEnabled.Load() {
		t.Fatal("test requires management authentication to be disabled")
	}
	for _, tc := range []struct {
		name, key string
		want      int
	}{
		{"missing", "", 401}, {"invalid", "wrong", 401}, {"ordinary", "test-key", 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := plugin.calls
			req := httptest.NewRequest("POST", "/v1/claude/artifacts/fetch", strings.NewReader(`{"html":"<h1>artifact</h1>"}`))
			if tc.key != "" {
				req.Header.Set("Authorization", "Bearer "+tc.key)
			}
			rec := httptest.NewRecorder()
			server.engine.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status %d, want %d: %s", rec.Code, tc.want, rec.Body.String())
			}
			if tc.want == 200 {
				if rec.Body.String() != `{"html":"<h1>artifact</h1>"}` || plugin.calls != before+1 {
					t.Fatal("authenticated payload was changed or not dispatched")
				}
			} else if plugin.calls != before {
				t.Fatal("unauthenticated request reached plugin")
			}
		})
	}
	before := plugin.calls
	req := httptest.NewRequest("GET", "/v1/models", nil)
	req.Header.Set("Authorization", "Bearer test-key")
	server.engine.ServeHTTP(httptest.NewRecorder(), req)
	if plugin.calls != before {
		t.Fatal("plugin replaced native route")
	}
	req = httptest.NewRequest("POST", "/v1/claude/artifacts/fetch", strings.NewReader(strings.Repeat("x", (1<<20)+1)))
	req.Header.Set("Authorization", "Bearer test-key")
	rec := httptest.NewRecorder()
	server.engine.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge || plugin.calls != before {
		t.Fatalf("oversized request: %d, calls %d", rec.Code, plugin.calls)
	}
}

func TestPluginFrontendFailsClosedAndPreservesUnknownRoutes(t *testing.T) {
	host := pluginhost.New()
	server := newTestServerWithOptions(t, WithPluginHost(host))
	plugin := &frontendRouteTestPlugin{}
	host.RegisterPluginForTest("artifact", pluginapi.Plugin{SchemaVersion: 6, Capabilities: pluginapi.Capabilities{ManagementAPI: plugin}})
	server.RefreshPluginManagementRoutes()
	for _, noManager := range []bool{false, true} {
		if noManager {
			server.accessManager = nil
		} else {
			server.accessManager.SetProviders(nil)
		}
		for _, tc := range []struct {
			method, path string
			status       int
		}{
			{"POST", "/v1/claude/artifacts/fetch", 401}, {"GET", "/v1/claude/artifacts/fetch", 404}, {"POST", "/v1/missing", 404}, {"POST", "/v1/claude/artifacts/fetch%20", 404}, {"post", "/v1/claude/artifacts/fetch", 404}, {"GET", "/v1/models", 200},
		} {
			rec := httptest.NewRecorder()
			server.engine.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
			if rec.Code != tc.status {
				t.Fatalf("nil manager=%v %s %s: %d", noManager, tc.method, tc.path, rec.Code)
			}
		}
	}
	if plugin.calls != 0 {
		t.Fatal("unauthenticated request reached plugin")
	}
}
