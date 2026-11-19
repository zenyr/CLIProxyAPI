package pluginhost

import (
	"context"
	"strings"
	"testing"

	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

func TestHostQuotaObserveIsReadOnlyAndExcludesCredentials(t *testing.T) {
	h := New()
	h.SetAuthManager(coreauth.NewManager(nil, nil, nil))
	a := &coreauth.Auth{ID: "test-account", Provider: "demo", Metadata: map[string]any{"access_token": "private-secret"}}
	a.EnsureIndex()
	if _, err := h.currentAuthManager().Register(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	h.RegisterPluginForTest("demo", pluginapi.Plugin{Capabilities: pluginapi.Capabilities{QuotaProvider: &testQuotaProvider{identifier: "demo"}}})
	raw, err := h.callFromPlugin(context.Background(), pluginabi.MethodHostQuotaObserve, []byte(`{"auth_index":"`+a.Index+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "private-secret") || !strings.Contains(string(raw), `"handled":true`) {
		t.Fatal(string(raw))
	}
	if _, err = h.callHostQuotaObserve(context.Background(), []byte(`{"auth_index":"missing"}`)); err == nil {
		t.Fatal("missing account accepted")
	}
}

func TestHostQuotaObserveStatusAndRuntimeCredential(t *testing.T) {
	h := New()
	h.SetAuthManager(coreauth.NewManager(nil, nil, nil))
	a := &coreauth.Auth{ID: "runtime-account", Provider: "runtime-demo", Metadata: map[string]any{"account": "account-value", "access_token": "secret"}, Attributes: map[string]string{"region": "test"}}
	a.EnsureIndex()
	if _, err := h.currentAuthManager().Register(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	request := []byte(`{"auth_index":"` + a.Index + `"}`)
	raw, err := h.callFromPlugin(t.Context(), pluginabi.MethodHostQuotaObserve, request)
	if err != nil || !strings.Contains(string(raw), `"handled":false`) {
		t.Fatalf("unsupported quota: %s %v", raw, err)
	}
	provider := &testQuotaProvider{identifier: "runtime-demo", fetchFn: func(_ context.Context, req pluginapi.QuotaFetchRequest) (pluginapi.QuotaFetchResponse, error) {
		if req.Metadata["account"] != "account-value" || req.Attributes["region"] != "test" {
			t.Fatal("runtime credential context missing")
		}
		return pluginapi.QuotaFetchResponse{Groups: []pluginapi.QuotaGroup{{Buckets: []pluginapi.QuotaBucket{{Window: "5h", RemainingFraction: 0}}}}}, nil
	}}
	h.RegisterPluginForTest("runtime-demo", pluginapi.Plugin{Capabilities: pluginapi.Capabilities{QuotaProvider: provider}})
	raw, err = h.callFromPlugin(t.Context(), pluginabi.MethodHostQuotaObserve, request)
	if err != nil || !strings.Contains(string(raw), `"remainingFraction":0`) || strings.Contains(string(raw), "secret") {
		t.Fatalf("runtime quota: %s %v", raw, err)
	}
	for _, invalid := range []string{`{`, `{}`, `{"auth_index":" "}`} {
		if _, err = h.callHostQuotaObserve(t.Context(), []byte(invalid)); err == nil {
			t.Fatalf("invalid request accepted: %s", invalid)
		}
	}
}
