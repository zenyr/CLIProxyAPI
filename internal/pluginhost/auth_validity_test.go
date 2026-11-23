package pluginhost

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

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
		{"disabled string", map[string]any{"disabled": "true"}, coreauth.StatusActive, false},
		{"nested SIWC does not override outer expiry", map[string]any{"expired": "2000-01-01T00:00:00Z", "use_siwc": true, "siwc": map[string]any{"access_token": "inner", "expired": "9999-01-01T00:00:00Z"}}, coreauth.StatusActive, false},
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

func TestHostCredentialRejectsChangedEmail(t *testing.T) {
	raw := []byte(`{"type":"claude","access_token":"account-b-token","email":"b@example.com"}`)
	path := filepath.Join(t.TempDir(), "credential.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	auth := &coreauth.Auth{ID: "credential.json", FileName: "credential.json", Provider: "claude", Status: coreauth.StatusActive, Metadata: map[string]any{"email": "a@example.com"}, Attributes: map[string]string{"path": path}}
	auth.EnsureIndex()
	host := New()
	host.SetAuthManager(coreauth.NewManager(nil, nil, nil))
	if _, err := host.currentAuthManager().Register(context.Background(), auth); err != nil {
		t.Fatal(err)
	}
	email := "a@example.com"
	request, _ := json.Marshal(rpcHostAuthGetRequest{AuthIndex: auth.Index, ExpectedEmail: &email})
	rawResponse, err := host.callHostAuthGet(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	response, err := decodeRPCEnvelope[rpcHostAuthGetResponse](rawResponse)
	var credential map[string]any
	errJSON := json.Unmarshal(response.JSON, &credential)
	if err != nil || errJSON != nil || !response.IdentityChanged || credential != nil || response.AccessTokenValid {
		t.Fatal("changed physical account was returned")
	}
}

func TestHostAuthListIncludesUnavailableIdentitiesOnRequest(t *testing.T) {
	host := New()
	host.SetAuthManager(coreauth.NewManager(nil, nil, nil))
	auth := &coreauth.Auth{ID: "missing.json", FileName: "missing.json", Provider: "claude", Disabled: true, Status: coreauth.StatusDisabled, Metadata: map[string]any{"email": "same@example.com"}, Attributes: map[string]string{"path": filepath.Join(t.TempDir(), "missing.json")}}
	if _, err := host.currentAuthManager().Register(context.Background(), auth); err != nil {
		t.Fatal(err)
	}
	ordinary, err := host.listAuthFiles()
	if err != nil || len(ordinary) != 0 {
		t.Fatal("ordinary listing behavior changed")
	}
	included, err := host.listAuthFiles(true)
	if err != nil || len(included) != 1 || included[0].Email != "same@example.com" || !included[0].Disabled {
		t.Fatal("unavailable identity hidden from explicit selection")
	}
}

func TestHostCanonicalTokenIgnoresCaseAlias(t *testing.T) {
	raw := []byte(`{"type":"claude","email":"a@example.com","access_token":" valid-lower ","ACCESS_TOKEN":"unverified-upper"}`)
	path := filepath.Join(t.TempDir(), "credential.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	auth := &coreauth.Auth{ID: "credential.json", FileName: "credential.json", Provider: "claude", Status: coreauth.StatusActive, Metadata: map[string]any{}, Attributes: map[string]string{"path": path}}
	auth.EnsureIndex()
	host := New()
	host.SetAuthManager(coreauth.NewManager(nil, nil, nil))
	if _, err := host.currentAuthManager().Register(context.Background(), auth); err != nil {
		t.Fatal(err)
	}
	email := "a@example.com"
	request, _ := json.Marshal(rpcHostAuthGetRequest{AuthIndex: auth.Index, ExpectedEmail: &email})
	rawResponse, err := host.callHostAuthGet(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	response, err := decodeRPCEnvelope[rpcHostAuthGetResponse](rawResponse)
	if err != nil || !response.AccessTokenValid || response.AccessToken != "valid-lower" || response.Provider != "claude" {
		t.Fatal("canonical token did not match validation")
	}
	if err := os.WriteFile(path, []byte(`{"type":"claude","access_token":"no-email"}`), 0600); err != nil {
		t.Fatal(err)
	}
	email = ""
	request, _ = json.Marshal(rpcHostAuthGetRequest{AuthIndex: auth.Index, ExpectedEmail: &email})
	rawResponse, err = host.callHostAuthGet(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	response, err = decodeRPCEnvelope[rpcHostAuthGetResponse](rawResponse)
	if err != nil || !response.IdentityChanged || response.AccessToken != "" {
		t.Fatal("empty identity was accepted")
	}
}

func TestHostCanonicalProviderMatchesFileNormalization(t *testing.T) {
	raw := []byte(`{"type":" ClAuDe ","email":"a@example.com","access_token":"token"}`)
	path := filepath.Join(t.TempDir(), "credential.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	auth := &coreauth.Auth{ID: "credential.json", FileName: "credential.json", Provider: "claude", Status: coreauth.StatusActive, Metadata: map[string]any{}, Attributes: map[string]string{"path": path}}
	auth.EnsureIndex()
	host := New()
	host.SetAuthManager(coreauth.NewManager(nil, nil, nil))
	if _, err := host.currentAuthManager().Register(context.Background(), auth); err != nil {
		t.Fatal(err)
	}
	request, _ := json.Marshal(rpcHostAuthGetRequest{AuthIndex: auth.Index})
	rawResponse, err := host.callHostAuthGet(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	response, err := decodeRPCEnvelope[rpcHostAuthGetResponse](rawResponse)
	if err != nil || response.Provider != "claude" || !response.AccessTokenValid {
		t.Fatal("provider normalization differed from file loader")
	}
}

func TestPathlessCredentialIsUnavailableForArtifactSelection(t *testing.T) {
	host := New()
	entry := host.buildHostAuthFileEntry(&coreauth.Auth{ID: "config-key", Provider: "claude", Status: coreauth.StatusActive}, true)
	if entry == nil || !entry.Unavailable {
		t.Fatal("pathless credential appeared available")
	}
}

func TestArtifactAvailabilityClearsElapsedCooldown(t *testing.T) {
	path := filepath.Join(t.TempDir(), "credential.json")
	if err := os.WriteFile(path, []byte(`{"type":"claude"}`), 0600); err != nil {
		t.Fatal(err)
	}
	auth := &coreauth.Auth{ID: "credential.json", Provider: "claude", Status: coreauth.StatusActive, Unavailable: true, NextRetryAfter: time.Unix(1, 0), Attributes: map[string]string{"path": path}}
	host := New()
	current := host.buildHostAuthFileEntry(auth, true)
	legacy := host.buildHostAuthFileEntry(auth)
	if current == nil || current.Unavailable || legacy == nil || !legacy.Unavailable {
		t.Fatal("elapsed availability or legacy behavior incorrect")
	}
	auth.NextRetryAfter = time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)
	if !host.buildHostAuthFileEntry(auth, true).Unavailable {
		t.Fatal("active cooldown ignored")
	}
}
