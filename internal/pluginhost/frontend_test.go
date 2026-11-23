package pluginhost

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

type frontendPlugin struct{ routes []pluginapi.FrontendRoute }

func (p frontendPlugin) RegisterManagement(_ context.Context, req pluginapi.ManagementRegistrationRequest) (pluginapi.ManagementRegistrationResponse, error) {
	if req.FrontendBasePath != "/v1" {
		panic("missing frontend base path")
	}
	return pluginapi.ManagementRegistrationResponse{FrontendRoutes: p.routes}, nil
}

func TestFrontendRoutesSeparateRegistrationAndReload(t *testing.T) {
	handler := managementHandlerFunc(func(_ context.Context, req pluginapi.ManagementRequest) (pluginapi.ManagementResponse, error) {
		return pluginapi.ManagementResponse{Body: req.Body}, nil
	})
	host := newHostWithRecords(capabilityRecord{id: "frontend", plugin: pluginapi.Plugin{Capabilities: pluginapi.Capabilities{ManagementAPI: frontendPlugin{routes: []pluginapi.FrontendRoute{
		{Method: "POST", Path: "/v1/artifact", Handler: handler},
		{Method: "POST", Path: "/v1/messages", Handler: handler},
		{Method: "POST", Path: "/v0/management/unsafe", Handler: handler},
	}}}}})
	host.RegisterManagementRoutes(context.Background(), map[string]struct{}{"POST /v1/messages": {}})
	req := httptest.NewRequest("POST", "/v1/artifact", strings.NewReader("artifact"))
	rec := httptest.NewRecorder()
	if !host.ServeFrontendHTTP(rec, req) || rec.Body.String() != "artifact" {
		t.Fatal("frontend route did not dispatch")
	}
	for _, route := range []string{"/v1/messages", "/v0/management/unsafe"} {
		if host.ServeFrontendHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", route, nil)) {
			t.Fatalf("served forbidden route %s", route)
		}
	}
	if host.ServeManagementHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/v1/artifact", nil)) {
		t.Fatal("frontend route entered management table")
	}
	host.mu.Lock()
	host.removePluginRuntimeStateLocked("frontend")
	host.mu.Unlock()
	if host.ServeFrontendHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/v1/artifact", nil)) {
		t.Fatal("removed plugin still serves route")
	}
}

func TestNormalizeFrontendRoute(t *testing.T) {
	handler := managementHandlerFunc(func(context.Context, pluginapi.ManagementRequest) (pluginapi.ManagementResponse, error) {
		return pluginapi.ManagementResponse{}, nil
	})
	for _, path := range []string{"/v1", "/v1/", "/v1/../management", "/v1/a//b", "/v1/a/*path", "/v1/a/:id", "/v1/a?x=1", "/v1/a%2fb", "/v1/a\\b", " /v1/a"} {
		if _, _, ok := normalizeFrontendRoute(pluginapi.FrontendRoute{Method: "POST", Path: path, Handler: handler}); ok {
			t.Errorf("accepted %q", path)
		}
	}
	if _, _, ok := normalizeFrontendRoute(pluginapi.FrontendRoute{Method: "POST", Path: "/v1/artifact", Handler: handler}); !ok {
		t.Fatal("valid path rejected")
	}
	if _, _, ok := normalizeFrontendRoute(pluginapi.FrontendRoute{Method: "INVALID", Path: "/v1/artifact", Handler: handler}); ok {
		t.Fatal("invalid method accepted")
	}
}

func TestFrontendRoutePriority(t *testing.T) {
	makePlugin := func(body string) pluginapi.Plugin {
		return pluginapi.Plugin{Capabilities: pluginapi.Capabilities{ManagementAPI: frontendPlugin{routes: []pluginapi.FrontendRoute{{Method: http.MethodGet, Path: "/v1/plugin", Handler: managementHandlerFunc(func(context.Context, pluginapi.ManagementRequest) (pluginapi.ManagementResponse, error) {
			return pluginapi.ManagementResponse{Body: []byte(body)}, nil
		})}}}}}
	}
	host := newHostWithRecords(capabilityRecord{id: "low", priority: 1, plugin: makePlugin("low")}, capabilityRecord{id: "high", priority: 10, plugin: makePlugin("high")})
	host.RegisterManagementRoutes(context.Background(), nil)
	rec := httptest.NewRecorder()
	host.ServeFrontendHTTP(rec, httptest.NewRequest("GET", "/v1/plugin", nil))
	if rec.Body.String() != "high" {
		t.Fatalf("priority ignored: %s", rec.Body.String())
	}
}

type frontendRPCClient struct{}

func (frontendRPCClient) Call(_ context.Context, method string, _ []byte) ([]byte, error) {
	if method == "management.register" {
		return []byte(`{"ok":true,"result":{"frontend_routes":[{"Method":"POST","Path":"/v1/artifact"}]}}`), nil
	}
	return []byte(`{"ok":true,"result":{"StatusCode":201}}`), nil
}
func (frontendRPCClient) Shutdown() {}

func TestFrontendRPCRegistrationAttachesHandler(t *testing.T) {
	adapter := &rpcPluginAdapter{host: New(), client: frontendRPCClient{}}
	registration, err := adapter.RegisterManagement(context.Background(), pluginapi.ManagementRegistrationRequest{FrontendBasePath: "/v1"})
	if err != nil || len(registration.FrontendRoutes) != 1 {
		t.Fatalf("registration: %+v %v", registration, err)
	}
	route := registration.FrontendRoutes[0]
	if route.Handler == nil || route.Path != "/v1/artifact" {
		t.Fatal("RPC frontend handler missing")
	}
	response, err := route.Handler.HandleManagement(context.Background(), pluginapi.ManagementRequest{Method: "POST", Path: route.Path})
	if err != nil || response.StatusCode != 201 {
		t.Fatalf("dispatch: %+v %v", response, err)
	}
}

func TestFrontendDoesNotInheritManagementAuthentication(t *testing.T) {
	var observed []bool
	handler := managementHandlerFunc(func(_ context.Context, req pluginapi.ManagementRequest) (pluginapi.ManagementResponse, error) {
		observed = append(observed, req.ManagementAuthenticated)
		return pluginapi.ManagementResponse{}, nil
	})
	host := newHostWithRecords(capabilityRecord{id: "both", plugin: pluginapi.Plugin{Capabilities: pluginapi.Capabilities{ManagementAPI: combinedRoutePlugin{handler: handler}}}})
	host.RegisterManagementRoutes(context.Background(), nil)
	request := httptest.NewRequest("POST", "/v1/artifact?ManagementAuthenticated=true", strings.NewReader(`{"ManagementAuthenticated":true}`))
	request.Header.Set("ManagementAuthenticated", "true")
	host.ServeFrontendHTTP(httptest.NewRecorder(), request)
	host.ServeManagementHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/v8/management/artifact", nil))
	if len(observed) != 2 || observed[0] || !observed[1] {
		t.Fatalf("authentication flags: %v", observed)
	}
	host.ApplyConfig(context.Background(), &config.Config{})
	if host.HasFrontendRoute("POST", "/v1/artifact") {
		t.Fatal("disabled plugin retained frontend route")
	}
}

type combinedRoutePlugin struct{ handler pluginapi.ManagementHandler }

func (p combinedRoutePlugin) RegisterManagement(context.Context, pluginapi.ManagementRegistrationRequest) (pluginapi.ManagementRegistrationResponse, error) {
	return pluginapi.ManagementRegistrationResponse{
		FrontendRoutes: []pluginapi.FrontendRoute{{Method: "POST", Path: "/v1/artifact", Handler: p.handler}},
		Routes:         []pluginapi.ManagementRoute{{Method: "POST", Path: "/v8/management/artifact", Handler: p.handler}},
	}, nil
}

func TestFrontendNativeWildcardReservations(t *testing.T) {
	reserved := map[string]struct{}{"GET /v1/models/*model": {}, "GET /v1/videos/:request_id": {}}
	for _, path := range []string{"/v1/models/a", "/v1/models/a/b", "/v1/videos/id"} {
		if !frontendRouteReserved("GET", path, reserved) {
			t.Errorf("native route did not reserve %s", path)
		}
	}
	if frontendRouteReserved("POST", "/v1/models/a", reserved) || frontendRouteReserved("GET", "/v1/other/a", reserved) {
		t.Fatal("unrelated route was reserved")
	}
}

type pausedRequestBody struct {
	started chan struct{}
	resume  chan struct{}
}

func (b pausedRequestBody) Read([]byte) (int, error) { close(b.started); <-b.resume; return 0, io.EOF }
func (b pausedRequestBody) Close() error             { return nil }

func TestFrontendRemovedWhileReadingBodyReturnsNotFound(t *testing.T) {
	handler := managementHandlerFunc(func(context.Context, pluginapi.ManagementRequest) (pluginapi.ManagementResponse, error) {
		t.Error("removed handler called")
		return pluginapi.ManagementResponse{}, nil
	})
	host := newHostWithRecords(capabilityRecord{id: "removed", plugin: pluginapi.Plugin{Capabilities: pluginapi.Capabilities{ManagementAPI: frontendPlugin{routes: []pluginapi.FrontendRoute{{Method: "POST", Path: "/v1/removed", Handler: handler}}}}}})
	host.RegisterManagementRoutes(context.Background(), nil)
	started, resume, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	req := httptest.NewRequest("POST", "/v1/removed", nil)
	req.Body = pausedRequestBody{started: started, resume: resume}
	rec := httptest.NewRecorder()
	go func() { defer close(done); host.ServeFrontendHTTP(rec, req) }()
	<-started
	host.ApplyConfig(context.Background(), &config.Config{})
	close(resume)
	<-done
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status=%d, want 404", rec.Code)
	}
}

type delayedFrontendPlugin struct {
	entered chan struct{}
	resume  chan struct{}
	handler pluginapi.ManagementHandler
}

func (p delayedFrontendPlugin) RegisterManagement(context.Context, pluginapi.ManagementRegistrationRequest) (pluginapi.ManagementRegistrationResponse, error) {
	close(p.entered)
	<-p.resume
	return pluginapi.ManagementRegistrationResponse{FrontendRoutes: []pluginapi.FrontendRoute{{Method: "GET", Path: "/v1/generation", Handler: p.handler}}}, nil
}

func TestOlderRegistrationCannotReplaceNewSnapshot(t *testing.T) {
	entered, resume, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	handler := managementHandlerFunc(func(context.Context, pluginapi.ManagementRequest) (pluginapi.ManagementResponse, error) {
		return pluginapi.ManagementResponse{Body: []byte("new")}, nil
	})
	host := newHostWithRecords(capabilityRecord{id: "old", plugin: pluginapi.Plugin{Capabilities: pluginapi.Capabilities{ManagementAPI: delayedFrontendPlugin{entered: entered, resume: resume, handler: handler}}}})
	go func() { defer close(done); host.RegisterManagementRoutes(context.Background(), nil) }()
	<-entered
	host.ApplyConfig(context.Background(), &config.Config{})
	host.RegisterPluginForTest("new", pluginapi.Plugin{Capabilities: pluginapi.Capabilities{ManagementAPI: frontendPlugin{routes: []pluginapi.FrontendRoute{{Method: "GET", Path: "/v1/generation", Handler: handler}}}}})
	host.RegisterManagementRoutes(context.Background(), nil)
	close(resume)
	<-done
	rec := httptest.NewRecorder()
	if !host.ServeFrontendHTTP(rec, httptest.NewRequest("GET", "/v1/generation", nil)) || rec.Body.String() != "new" {
		t.Fatalf("old registration replaced active route: %d %s", rec.Code, rec.Body.String())
	}
}

type delayedPanicRegistrar struct {
	entered chan struct{}
	resume  chan struct{}
}

func (p delayedPanicRegistrar) RegisterManagement(context.Context, pluginapi.ManagementRegistrationRequest) (pluginapi.ManagementRegistrationResponse, error) {
	close(p.entered)
	<-p.resume
	panic("old registrar")
}

func TestOldRegistrarPanicDoesNotFuseReplacement(t *testing.T) {
	entered, resume, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	host := newHostWithRecords(capabilityRecord{id: "replace", plugin: pluginapi.Plugin{Capabilities: pluginapi.Capabilities{ManagementAPI: delayedPanicRegistrar{entered: entered, resume: resume}}}})
	go func() { defer close(done); host.RegisterManagementRoutes(context.Background(), nil) }()
	<-entered
	host.ApplyConfig(context.Background(), &config.Config{})
	installReplacementRoute(host)
	close(resume)
	<-done
	assertReplacementRoute(t, host)
}

func TestOldHandlerPanicDoesNotFuseReplacement(t *testing.T) {
	entered, resume, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	handler := managementHandlerFunc(func(context.Context, pluginapi.ManagementRequest) (pluginapi.ManagementResponse, error) {
		close(entered)
		<-resume
		panic("old handler")
	})
	host := newHostWithRecords(capabilityRecord{id: "replace", plugin: pluginapi.Plugin{Capabilities: pluginapi.Capabilities{ManagementAPI: frontendPlugin{routes: []pluginapi.FrontendRoute{{Method: "GET", Path: "/v1/replaced", Handler: handler}}}}}})
	host.RegisterManagementRoutes(context.Background(), nil)
	go func() {
		defer close(done)
		host.ServeFrontendHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/v1/replaced", nil))
	}()
	<-entered
	host.ApplyConfig(context.Background(), &config.Config{})
	installReplacementRoute(host)
	close(resume)
	<-done
	assertReplacementRoute(t, host)
}

func installReplacementRoute(host *Host) {
	handler := managementHandlerFunc(func(context.Context, pluginapi.ManagementRequest) (pluginapi.ManagementResponse, error) {
		return pluginapi.ManagementResponse{Body: []byte("replacement")}, nil
	})
	host.RegisterPluginForTest("replace", pluginapi.Plugin{Capabilities: pluginapi.Capabilities{ManagementAPI: frontendPlugin{routes: []pluginapi.FrontendRoute{{Method: "GET", Path: "/v1/replaced", Handler: handler}}}}})
	host.RegisterManagementRoutes(context.Background(), nil)
}

func assertReplacementRoute(t *testing.T, host *Host) {
	t.Helper()
	if host.isPluginFused("replace") {
		t.Fatal("old panic fused the replacement")
	}
	rec := httptest.NewRecorder()
	if !host.ServeFrontendHTTP(rec, httptest.NewRequest("GET", "/v1/replaced", nil)) || rec.Body.String() != "replacement" {
		t.Fatalf("replacement unavailable: %s", rec.Body.String())
	}
}

func TestOldOwnerPanicDuringInstallDoesNotFuseReplacement(t *testing.T) {
	host := New()
	oldOwner := &loadedPlugin{id: "replace"}
	newOwner := &loadedPlugin{id: "replace"}
	expected := emptySnapshot()
	host.mu.Lock()
	host.loaded["replace"] = newOwner
	host.snapshot.Store(expected)
	host.mu.Unlock()
	host.fusePluginSnapshot("replace", "old registration", "panic", expected, oldOwner)
	if host.isPluginFused("replace") {
		t.Fatal("old owner fused replacement before snapshot update")
	}
	host.fusePluginSnapshot("replace", "current registration", "panic", expected, newOwner)
	if !host.isPluginFused("replace") {
		t.Fatal("current owner panic was ignored")
	}
}

type overlappingRegistrar struct {
	calls   atomic.Int32
	entered chan struct{}
	resume  chan struct{}
}

func (p *overlappingRegistrar) RegisterManagement(context.Context, pluginapi.ManagementRegistrationRequest) (pluginapi.ManagementRegistrationResponse, error) {
	call := p.calls.Add(1)
	if call == 1 {
		close(p.entered)
		<-p.resume
	}
	body := "new"
	if call == 1 {
		body = "old"
	}
	handler := managementHandlerFunc(func(context.Context, pluginapi.ManagementRequest) (pluginapi.ManagementResponse, error) {
		return pluginapi.ManagementResponse{Body: []byte(body)}, nil
	})
	return pluginapi.ManagementRegistrationResponse{FrontendRoutes: []pluginapi.FrontendRoute{{Method: "GET", Path: "/v1/order", Handler: handler}}}, nil
}

func TestLatestRegistrationWinsWithinSameSnapshot(t *testing.T) {
	registrar := &overlappingRegistrar{entered: make(chan struct{}), resume: make(chan struct{})}
	host := newHostWithRecords(capabilityRecord{id: "order", plugin: pluginapi.Plugin{Capabilities: pluginapi.Capabilities{ManagementAPI: registrar}}})
	done := make(chan struct{})
	go func() { defer close(done); host.RegisterManagementRoutes(context.Background(), nil) }()
	<-registrar.entered
	host.RegisterManagementRoutes(context.Background(), nil)
	close(registrar.resume)
	<-done
	rec := httptest.NewRecorder()
	host.ServeFrontendHTTP(rec, httptest.NewRequest("GET", "/v1/order", nil))
	if rec.Body.String() != "new" {
		t.Fatalf("older registration won: %s", rec.Body.String())
	}
}

type changingRouteRegistrar struct {
	enabled bool
	handler pluginapi.ManagementHandler
}

func (p *changingRouteRegistrar) RegisterManagement(context.Context, pluginapi.ManagementRegistrationRequest) (pluginapi.ManagementRegistrationResponse, error) {
	if !p.enabled {
		return pluginapi.ManagementRegistrationResponse{}, nil
	}
	return pluginapi.ManagementRegistrationResponse{FrontendRoutes: []pluginapi.FrontendRoute{{Method: "POST", Path: "/v1/change", Handler: p.handler}}}, nil
}

func TestReregisteredRouteRemovedWhileBodyRead(t *testing.T) {
	registrar := &changingRouteRegistrar{enabled: true, handler: managementHandlerFunc(func(context.Context, pluginapi.ManagementRequest) (pluginapi.ManagementResponse, error) {
		t.Error("removed route handler ran")
		return pluginapi.ManagementResponse{}, nil
	})}
	host := newHostWithRecords(capabilityRecord{id: "change", plugin: pluginapi.Plugin{Capabilities: pluginapi.Capabilities{ManagementAPI: registrar}}})
	host.RegisterManagementRoutes(context.Background(), nil)
	started, resume, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	req := httptest.NewRequest("POST", "/v1/change", nil)
	req.Body = pausedRequestBody{started: started, resume: resume}
	rec := httptest.NewRecorder()
	go func() { defer close(done); host.ServeFrontendHTTP(rec, req) }()
	<-started
	registrar.enabled = false
	host.RegisterManagementRoutes(context.Background(), nil)
	close(resume)
	<-done
	if rec.Code != http.StatusNotFound {
		t.Fatalf("removed route returned %d", rec.Code)
	}
}

func TestFrontendAdmissionRejectsReplacedLoadedOwner(t *testing.T) {
	handler := managementHandlerFunc(func(context.Context, pluginapi.ManagementRequest) (pluginapi.ManagementResponse, error) {
		t.Error("replaced owner executed")
		return pluginapi.ManagementResponse{}, nil
	})
	host := New()
	host.RegisterPluginForTest("replace", pluginapi.Plugin{Capabilities: pluginapi.Capabilities{ManagementAPI: frontendPlugin{routes: []pluginapi.FrontendRoute{{Method: "POST", Path: "/v1/replace", Handler: handler}}}}})
	host.RegisterManagementRoutes(context.Background(), nil)
	started, resume, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	request := httptest.NewRequest("POST", "/v1/replace", nil)
	request.Body = pausedRequestBody{started: started, resume: resume}
	recorder := httptest.NewRecorder()
	go func() { defer close(done); host.ServeFrontendHTTP(recorder, request) }()
	<-started
	host.mu.Lock()
	host.loaded["replace"] = &loadedPlugin{id: "replace"}
	host.mu.Unlock()
	close(resume)
	<-done
	if recorder.Code != 404 {
		t.Fatalf("replaced owner returned %d", recorder.Code)
	}
}
