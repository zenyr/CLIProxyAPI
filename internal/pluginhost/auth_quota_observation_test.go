package pluginhost

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MoeForge/moego/json"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

func TestHostRuntimePassiveQuotaIsBoundedAndDoesNotRefresh(t *testing.T) {
	at := time.Date(2026, 11, 19, 8, 0, 0, 0, time.UTC)
	a := &coreauth.Auth{ID: "a", Provider: "codex", FileName: "a.json", Label: "Personal", Status: coreauth.StatusActive,
		Attributes:      map[string]string{"path": filepath.Join(t.TempDir(), "a.json")},
		LastRefreshedAt: at.Add(-time.Hour),
		Quota:           coreauth.QuotaState{ObservedAt: at, Signals: map[string]string{"X-Codex-Primary-Used-Percent": "25", "Authorization": "secret"}},
	}
	a.EnsureIndex()
	h := New()
	m := coreauth.NewManager(nil, nil, nil)
	h.SetAuthManager(m)
	if _, err := m.Register(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	request, _ := json.Marshal(rpcHostAuthGetRequest{AuthIndex: a.Index})
	raw, err := h.callFromPlugin(t.Context(), pluginabi.MethodHostAuthGetRuntime, request)
	if err != nil {
		t.Fatal(err)
	}
	response, err := decodeRPCEnvelope[pluginapi.HostAuthGetRuntimeResponse](raw)
	if err != nil {
		t.Fatal(err)
	}
	if response.Auth.Label != "Personal" || response.QuotaObservation == nil || !response.QuotaObservation.ObservedAt.Equal(at) {
		t.Fatalf("unexpected passive snapshot: %#v", response)
	}
	if len(response.QuotaObservation.Signals) != 1 || strings.Contains(string(raw), "secret") {
		t.Fatal("unrelated signal leaked")
	}
	response.QuotaObservation.Signals["X-Codex-Primary-Used-Percent"] = "99"
	current, ok := m.GetByID(a.ID)
	if !ok || current.Quota.Signals["X-Codex-Primary-Used-Percent"] != "25" || !current.LastRefreshedAt.Equal(a.LastRefreshedAt) {
		t.Fatal("read mutated credential")
	}
	list, err := h.callFromPlugin(t.Context(), pluginabi.MethodHostAuthList, nil)
	if err != nil || strings.Contains(string(list), "quota_observation") {
		t.Fatal("auth list exposed signals")
	}
}

func TestPassiveQuotaObservationAbsent(t *testing.T) {
	for _, a := range []*coreauth.Auth{nil, {Provider: "codex"}, {Provider: "gemini", Quota: coreauth.QuotaState{ObservedAt: time.Now(), Signals: map[string]string{"X-Codex-Primary-Used-Percent": "2"}}}, {Provider: "codex", Quota: coreauth.QuotaState{ObservedAt: time.Now()}}} {
		if passiveQuotaObservation(a) != nil {
			t.Fatal("unexpected observation")
		}
	}
}
