package pluginhost

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

func TestManagementAuthenticationMarkerCannotComeFromResourceHeaders(t *testing.T) {
	var markers []bool
	handler := managementHandlerFunc(func(_ context.Context, request pluginapi.ManagementRequest) (pluginapi.ManagementResponse, error) {
		markers = append(markers, request.ManagementAuthenticated)
		return pluginapi.ManagementResponse{Body: []byte("ok")}, nil
	})
	h := newHostWithRecords(capabilityRecord{id: "telemetry", plugin: pluginapi.Plugin{Capabilities: pluginapi.Capabilities{ManagementAPI: &managementPluginDouble{
		routes:    []pluginapi.ManagementRoute{{Method: "GET", Path: "/v8/management/telemetry/status", Handler: handler}},
		resources: []pluginapi.ResourceRoute{{Path: "/status", Handler: handler}},
	}}}})
	h.RegisterManagementRoutes(context.Background(), nil)
	req := httptest.NewRequest(http.MethodGet, "/v8/management/telemetry/status", nil)
	if !h.ServeManagementHTTP(httptest.NewRecorder(), req) {
		t.Fatal("v8 route not registered")
	}
	req = httptest.NewRequest(http.MethodGet, "/v0/resource/plugins/telemetry/status?ManagementAuthenticated=true", nil)
	req.Header.Set("ManagementAuthenticated", "true")
	if !h.ServeResourceHTTP(httptest.NewRecorder(), req) {
		t.Fatal("resource not registered")
	}
	if len(markers) != 2 || !markers[0] || markers[1] {
		t.Fatalf("authentication markers: %v", markers)
	}
}
