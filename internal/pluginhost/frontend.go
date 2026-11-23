package pluginhost

import (
	"errors"
	"io"
	"net/http"
	"path"
	"strings"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

func frontendRouteKey(method, path string) string { return method + " " + path }

func registerFrontendRoutes(routes map[string]managementRouteRecord, reserved map[string]struct{}, record capabilityRecord, items []pluginapi.FrontendRoute) {
	for _, item := range items {
		method := strings.ToUpper(item.Method)
		if item.Handler == nil || !strings.HasPrefix(item.Path, "/v1/") || path.Clean(item.Path) != item.Path || strings.ContainsAny(item.Path, " :*?%#\\\t\r\n") {
			continue
		}
		switch method {
		case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
		default:
			continue
		}
		key := frontendRouteKey(method, item.Path)
		if _, exists := reserved[key]; exists {
			continue
		}
		if _, exists := routes[key]; exists {
			continue
		}
		routes[key] = managementRouteRecord{pluginID: record.id, path: record.path, version: record.version, route: pluginapi.ManagementRoute{Method: method, Path: item.Path, Handler: item.Handler}}
	}
}

func (h *Host) frontendRoute(method, path string) (managementRouteRecord, bool) {
	if h == nil {
		return managementRouteRecord{}, false
	}
	h.mu.Lock()
	record, ok := h.frontendRoutes[frontendRouteKey(method, path)]
	h.mu.Unlock()
	return record, ok && record.route.Handler != nil && !h.isPluginFused(record.pluginID) && h.pluginIdentityCurrent(record.pluginID, record.path, record.version)
}

// HasFrontendRoute matches only exact request methods and paths.
func (h *Host) HasFrontendRoute(method, path string) bool {
	_, ok := h.frontendRoute(method, path)
	return ok
}

// ServeFrontendHTTP is called only after ordinary API authentication succeeds.
func (h *Host) ServeFrontendHTTP(w http.ResponseWriter, r *http.Request) bool {
	if w == nil || r == nil || r.URL == nil {
		return false
	}
	record, ok := h.frontendRoute(r.Method, r.URL.Path)
	if !ok {
		return false
	}
	var body []byte
	if r.Body != nil {
		var err error
		body, err = io.ReadAll(r.Body)
		if err != nil {
			status := http.StatusBadRequest
			var limit *http.MaxBytesError
			if errors.As(err, &limit) {
				status = http.StatusRequestEntityTooLarge
			}
			http.Error(w, "cannot read plugin request", status)
			return true
		}
	}
	if !h.HasFrontendRoute(r.Method, r.URL.Path) {
		http.NotFound(w, r)
		return true
	}
	response, err := h.callManagementHandler(r.Context(), record, pluginapi.ManagementRequest{Method: r.Method, Path: r.URL.Path, Headers: cloneHeader(r.Header), Query: cloneValues(r.URL.Query()), Body: body})
	if err != nil {
		http.Error(w, "plugin request failed", http.StatusBadGateway)
		return true
	}
	if response.StatusCode == 0 && len(response.Body) == 0 {
		http.Error(w, "plugin unavailable", http.StatusServiceUnavailable)
		return true
	}
	for key, values := range response.Headers {
		for _, value := range values {
			w.Header().Add(key, value)
		}
	}
	status := response.StatusCode
	if status == 0 {
		status = http.StatusOK
	}
	w.WriteHeader(status)
	_, _ = w.Write(response.Body)
	return true
}
