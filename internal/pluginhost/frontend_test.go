package pluginhost

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

type frontendPlugin struct{ routes []pluginapi.FrontendRoute }

func (p frontendPlugin) RegisterManagement(context.Context, pluginapi.ManagementRegistrationRequest) (pluginapi.ManagementRegistrationResponse, error) {
	return pluginapi.ManagementRegistrationResponse{FrontendRoutes: p.routes}, nil
}

func TestFrontendRouteDispatchAndRemoval(t *testing.T) {
	handler := managementHandlerFunc(func(_ context.Context, req pluginapi.ManagementRequest) (pluginapi.ManagementResponse, error) {
		if req.ManagementAuthenticated {
			t.Fatal("ordinary request marked as management")
		}
		return pluginapi.ManagementResponse{StatusCode: 200, Body: req.Body}, nil
	})
	host := newHostWithRecords(capabilityRecord{id: "test", plugin: pluginapi.Plugin{Capabilities: pluginapi.Capabilities{ManagementAPI: frontendPlugin{routes: []pluginapi.FrontendRoute{{Method: "POST", Path: "/v1/artifact", Handler: handler}}}}}})
	host.RegisterManagementRoutes(context.Background(), nil)
	if host.HasFrontendRoute("post", "/v1/artifact") || host.HasFrontendRoute("POST", "/v1/artifact ") {
		t.Fatal("inexact route accepted")
	}
	rec := httptest.NewRecorder()
	if !host.ServeFrontendHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/artifact", strings.NewReader("data"))) || rec.Body.String() != "data" {
		t.Fatal("dispatch failed")
	}
	host.mu.Lock()
	host.removePluginRuntimeStateLocked("test")
	host.mu.Unlock()
	if host.HasFrontendRoute("POST", "/v1/artifact") {
		t.Fatal("removed plugin retained route")
	}
}

func TestFrontendEmptyResultIsUnavailable(t *testing.T) {
	handler := managementHandlerFunc(func(context.Context, pluginapi.ManagementRequest) (pluginapi.ManagementResponse, error) {
		return pluginapi.ManagementResponse{}, nil
	})
	host := newHostWithRecords(capabilityRecord{id: "empty", plugin: pluginapi.Plugin{Capabilities: pluginapi.Capabilities{ManagementAPI: frontendPlugin{routes: []pluginapi.FrontendRoute{{Method: "POST", Path: "/v1/empty", Handler: handler}}}}}})
	host.RegisterManagementRoutes(context.Background(), nil)
	recorder := httptest.NewRecorder()
	host.ServeFrontendHTTP(recorder, httptest.NewRequest("POST", "/v1/empty", nil))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("empty result returned %d", recorder.Code)
	}
}
