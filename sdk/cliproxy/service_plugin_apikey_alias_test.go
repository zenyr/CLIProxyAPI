package cliproxy

import (
	"testing"

	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/config"
)

func TestApplyOAuthModelAlias_PluginOwnedAPIKeyKeepsProviderAliases(t *testing.T) {
	cfg := &config.Config{
		OAuthModelAlias: map[string][]config.OAuthModelAlias{
			"opencode-go": {{Name: "gpt-6-luna", Alias: "gpt-6-luna-go", DisplayName: "GPT 6.0 Luna Go"}},
		},
	}
	models := []*ModelInfo{{ID: "gpt-6-luna", Name: "models/gpt-6-luna"}}
	attributes := map[string]string{coreauth.AttributePluginOwned: "true", "api_key": "sk-test"}

	out := applyOAuthModelAliasForAuth(cfg, "opencode-go", coreauth.AuthKindAPIKey, attributes, models)
	if len(out) != 1 || out[0].ID != "gpt-6-luna-go" {
		t.Fatalf("expected plugin-owned API key model to use provider alias, got %#v", out)
	}

	out = applyOAuthModelAliasForAuth(cfg, "opencode-go", coreauth.AuthKindAPIKey, map[string]string{"api_key": "sk-test"}, models)
	if len(out) != 1 || out[0].ID != "gpt-6-luna" {
		t.Fatalf("expected non-plugin API key model to stay unaliased, got %#v", out)
	}
}
