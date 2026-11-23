package pluginhost

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/MoeForge/moego/json"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
)

func TestHostCredentialValidityUsesCanonicalExpiration(t *testing.T) {
	for _, tc := range []struct {
		name   string
		extra  map[string]any
		status coreauth.Status
		valid  bool
	}{
		{"future", map[string]any{"expired": "9999-01-01T00:00:00Z"}, coreauth.StatusActive, true},
		{"expired", map[string]any{"expired": "2000-01-01T00:00:00Z"}, coreauth.StatusActive, false},
		{"expires_at", map[string]any{"expires_at": 946684800}, coreauth.StatusActive, false},
		{"expiresAt", map[string]any{"expiresAt": "2000-01-01T00:00:00Z"}, coreauth.StatusActive, false},
		{"disabled status", map[string]any{}, coreauth.StatusDisabled, false},
		{"disabled on disk", map[string]any{"disabled": true}, coreauth.StatusActive, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			metadata := map[string]any{"type": "claude", "access_token": "synthetic"}
			for k, v := range tc.extra {
				metadata[k] = v
			}
			raw, _ := json.Marshal(metadata)
			path := filepath.Join(t.TempDir(), "credential.json")
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			auth := &coreauth.Auth{ID: "credential.json", FileName: "credential.json", Provider: "claude", Status: tc.status, Metadata: metadata, Attributes: map[string]string{"path": path}}
			auth.EnsureIndex()
			host := New()
			host.SetAuthManager(coreauth.NewManager(nil, nil, nil))
			if _, err := host.currentAuthManager().Register(context.Background(), auth); err != nil {
				t.Fatal(err)
			}
			request, _ := json.Marshal(rpcHostAuthGetRequest{AuthIndex: auth.Index})
			response, err := host.callHostAuthGet(context.Background(), request)
			if err != nil {
				t.Fatal(err)
			}
			actual, err := decodeRPCEnvelope[rpcHostAuthGetResponse](response)
			if err != nil || actual.AccessTokenValid != tc.valid {
				t.Fatalf("validity=%v, expected=%v, err=%v", actual.AccessTokenValid, tc.valid, err)
			}
		})
	}
}
