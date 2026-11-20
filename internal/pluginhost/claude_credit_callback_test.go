package pluginhost

import (
	"context"
	"crypto/sha256"
	"fmt"
	"testing"

	"github.com/MoeForge/moego/json"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/quotaquery"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
)

func TestClaudeCreditReadRequiresPluginAndExactCredential(t *testing.T) {
	m := coreauth.NewManager(nil, nil, nil)
	a := &coreauth.Auth{ID: "selected", Provider: "claude", FileName: "selected.json", Status: coreauth.StatusActive, Metadata: map[string]any{"account_uuid": "account", "access_token": "fake-token", "expired": "2099-01-01T00:00:00Z"}}
	if _, err := m.Register(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	s := quotaquery.New(m, nil)
	defer s.Close()
	h := New()
	h.SetQuotaService(s)
	calls := 0
	h.SetClaudeCreditFetcher(func(_ context.Context, credential *coreauth.Auth, kind string) (quotaquery.Result, error) {
		calls++
		if credential.ID != a.ID || kind != "profile" {
			t.Fatal("wrong account or purpose")
		}
		return quotaquery.Result{Status: 200, Body: json.RawMessage(`{"account":{"uuid":"account"}}`)}, nil
	})
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte("fake-token")))
	for _, test := range []struct {
		plugin, hash string
		ok           bool
	}{
		{"telemetry", hash, false}, {"cpa-quota", fmt.Sprintf("%064d", 0), false}, {"cpa-quota", hash, true},
	} {
		ctx := context.WithValue(t.Context(), hostCallbackPluginIDKey{}, test.plugin)
		request, _ := json.Marshal(map[string]string{"auth_id": a.ID, "kind": "profile", "token_hash": test.hash})
		raw, err := h.callFromPlugin(ctx, "host.quota.claude.credit_read", request)
		var result struct {
			OK bool `json:"ok"`
		}
		if err != nil || json.Unmarshal(raw, &result) != nil || result.OK != test.ok {
			t.Fatal(test.plugin, err, result)
		}
	}
	if calls != 1 {
		t.Fatal(calls)
	}
}
