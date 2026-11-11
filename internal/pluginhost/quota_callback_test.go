package pluginhost

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/quotaquery"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

func TestHostQuotaSnapshotIsSharedAndRedacted(t *testing.T) {
	m := coreauth.NewManager(nil, nil, nil)
	a := &coreauth.Auth{ID: "a", Provider: "claude", FileName: "a.json", Status: coreauth.StatusActive, Metadata: map[string]any{"access_token": "secret-token", "account_uuid": "account", "expired": "2099-01-01T00:00:00Z"}}
	a.EnsureIndex()
	if _, err := m.Register(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	s := quotaquery.New(m, func(context.Context, *coreauth.Auth) (quotaquery.Result, error) {
		close(entered)
		<-release
		return quotaquery.Result{Status: 200, Body: json.RawMessage(`{"five_hour":{"utilization":5}}`)}, nil
	})
	defer s.Close()
	h := New()
	h.SetAuthManager(m)
	h.SetQuotaService(s)
	raw, _ := json.Marshal(pluginapi.HostQuotaFetchRequest{AuthID: a.ID, AuthIndex: a.Index, Provider: "claude"})
	result, err := h.callFromPlugin(t.Context(), pluginabi.MethodHostQuotaFetch, raw)
	if err != nil || !strings.Contains(string(result), `"status_code":202`) {
		t.Fatal(string(result), err)
	}
	<-entered
	close(release)
	if _, err := s.Get(t.Context(), a.ID); err != nil {
		t.Fatal(err)
	}
	result, err = h.callFromPlugin(t.Context(), pluginabi.MethodHostQuotaFetch, raw)
	if err != nil || !strings.Contains(string(result), `"status_code":200`) || strings.Contains(string(result), "secret-token") {
		t.Fatal(string(result), err)
	}
	wrong, _ := json.Marshal(pluginapi.HostQuotaFetchRequest{AuthID: "other", AuthIndex: a.Index, Provider: "claude"})
	if raw, err := h.callFromPlugin(t.Context(), pluginabi.MethodHostQuotaFetch, wrong); err != nil || !strings.Contains(string(raw), `"quota_identity_mismatch"`) {
		t.Fatal("identity mismatch accepted", string(raw), err)
	}
}
