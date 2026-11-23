package pluginhost

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"path"
	"strings"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
	log "github.com/sirupsen/logrus"
)

const frontendBasePath = "/v1"

func frontendRouteKey(method, path string) string { return method + " " + path }

func registerFrontendRoutes(routes map[string]managementRouteRecord, reserved map[string]struct{}, record capabilityRecord, items []pluginapi.FrontendRoute, snapshot *Snapshot) {
	for _, item := range items {
		method, routePath, ok := normalizeFrontendRoute(item)
		if !ok {
			log.Warnf("pluginhost: plugin %s declared an invalid frontend route", record.id)
			continue
		}
		key := frontendRouteKey(method, routePath)
		if frontendRouteReserved(method, routePath, reserved) {
			log.Warnf("pluginhost: plugin %s frontend route %s conflicts with a native route", record.id, key)
			continue
		}
		if _, exists := routes[key]; exists {
			continue
		}
		routes[key] = managementRouteRecord{
			pluginID: record.id, path: record.path, version: record.version,
			schemaVersion: record.plugin.SchemaVersion,
			snapshot:      snapshot,
			owner:         record.owner,
			route:         pluginapi.ManagementRoute{Method: method, Path: routePath, Handler: item.Handler},
		}
	}
}

func frontendRouteReserved(method, routePath string, reserved map[string]struct{}) bool {
	for key := range reserved {
		reservedMethod, pattern, ok := strings.Cut(key, " ")
		if !ok || method != reservedMethod {
			continue
		}
		expected := strings.Split(pattern, "/")
		actual := strings.Split(routePath, "/")
		matched := true
		for i, segment := range expected {
			if strings.HasPrefix(segment, "*") {
				if matched && i < len(actual) {
					return true
				}
				matched = false
				break
			}
			if i >= len(actual) || (!strings.HasPrefix(segment, ":") && segment != actual[i]) {
				matched = false
				break
			}
		}
		if matched && len(expected) == len(actual) {
			return true
		}
	}
	return false
}

func normalizeFrontendRoute(item pluginapi.FrontendRoute) (string, string, bool) {
	method := strings.ToUpper(strings.TrimSpace(item.Method))
	switch method {
	case "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS":
	default:
		return "", "", false
	}
	routePath := item.Path
	if item.Handler == nil || !strings.HasPrefix(routePath, frontendBasePath+"/") || path.Clean(routePath) != routePath || strings.ContainsAny(routePath, " \t\r\n:*?%#\\") {
		return "", "", false
	}
	return method, routePath, true
}

// HasFrontendRoute reports whether an active plugin handles this exact request.
func (h *Host) HasFrontendRoute(method, path string) bool {
	if h == nil {
		return false
	}
	h.mu.Lock()
	record, ok := h.frontendRoutes[frontendRouteKey(method, path)]
	h.mu.Unlock()
	return ok && record.route.Handler != nil && !h.isPluginFused(record.pluginID)
}

// ServeFrontendHTTP dispatches an API request after the caller authenticates it.
func (h *Host) ServeFrontendHTTP(w http.ResponseWriter, r *http.Request) bool {
	if h == nil || w == nil || r == nil || r.URL == nil {
		return false
	}
	key := frontendRouteKey(r.Method, r.URL.Path)
	h.mu.Lock()
	record, ok := h.frontendRoutes[key]
	h.mu.Unlock()
	if !ok || record.route.Handler == nil || h.isPluginFused(record.pluginID) {
		return false
	}
	return h.serveRegisteredHTTP(w, r, record, false)
}

func (h *Host) serveRegisteredHTTP(w http.ResponseWriter, r *http.Request, record managementRouteRecord, managementAuthenticated bool) bool {
	var body []byte
	if r.Body != nil {
		var errRead error
		body, errRead = io.ReadAll(r.Body)
		if errRead != nil {
			status := http.StatusBadRequest
			var maxBytesErr *http.MaxBytesError
			if errors.As(errRead, &maxBytesErr) {
				status = http.StatusRequestEntityTooLarge
			}
			http.Error(w, "failed to read plugin management request body", status)
			return true
		}
		if errClose := r.Body.Close(); errClose != nil {
			log.Warnf("pluginhost: failed to close plugin management request body: %v", errClose)
		}
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	// Revalidate the current route before dispatch after reading the request body.
	if !managementAuthenticated {
		h.mu.Lock()
		current, exists := h.frontendRoutes[frontendRouteKey(r.Method, r.URL.Path)]
		admitted := exists && current.generation == record.generation && current.owner == record.owner && (record.owner == nil || h.loaded[record.pluginID] == record.owner)
		h.mu.Unlock()
		if !admitted {
			http.NotFound(w, r)
			return true
		}
	}

	resp, errHandle := h.callManagementHandler(r.Context(), record, pluginapi.ManagementRequest{
		ManagementAuthenticated: managementAuthenticated,
		Method:                  r.Method,
		Path:                    r.URL.Path,
		Headers:                 cloneHeader(r.Header),
		Query:                   cloneValues(r.URL.Query()),
		Body:                    bytes.Clone(body),
	})
	if errors.Is(errHandle, errPluginRouteUnavailable) {
		if !managementAuthenticated {
			http.NotFound(w, r)
			return true
		}
		errHandle = nil
	}
	if errHandle != nil {
		log.Warnf("pluginhost: management handler %s failed: %v", record.pluginID, errHandle)
		http.Error(w, "plugin management handler failed", http.StatusBadGateway)
		return true
	}
	if managementResponseEscapesHTML(record.schemaVersion) {
		resp.Body = escapeManagementResponseBody(resp)
	}

	for keyHeader, values := range resp.Headers {
		for _, value := range values {
			w.Header().Add(keyHeader, value)
		}
	}
	statusCode := resp.StatusCode
	if statusCode == 0 {
		statusCode = http.StatusOK
	}
	w.WriteHeader(statusCode)
	if _, errWrite := w.Write(resp.Body); errWrite != nil {
		log.Warnf("pluginhost: failed to write plugin management response: %v", errWrite)
	}
	return true
}
