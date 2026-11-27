// Package registry holds the embedded provider registry: the static provider
// catalog loaded once at boot.
//
// @file      internal/registry/provider_tokenharbor_test.go
// @for       The Token Harbor entry: transport, retry override, aliases, and the chat-only seed catalog.
// @uses      testing.
// @reason    tokenharbor is an app-serv declaration the pinned reference does not carry, so no second copy guards its transport or seed list; pinning them here catches a hand edit between generator runs.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     schema
// @stability stable
// @since     2026-11-27
package registry

import "testing"

// TestRegistry_TokenHarborEntry pins the transport, the retry override, the
// aliases, and the six-model seed of the chat-only provider.
func TestRegistry_TokenHarborEntry(t *testing.T) {
	idx, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	entry, ok := idx.Provider("tokenharbor")
	if !ok {
		t.Fatal("tokenharbor is missing from the embedded registry")
	}
	// The reference declares `authType: apikey`; AuthAPIKey is the value the
	// loader derives only when an entry omits the field.
	if entry.AuthType != "apikey" {
		t.Fatalf("auth_type = %q, want apikey", entry.AuthType)
	}
	if !entry.PassthroughModels {
		t.Fatal("passthrough_models must be set: the provider accepts ids beyond its seed list")
	}
	if entry.Transport.Format != "openai" {
		t.Fatalf("format = %q, want openai", entry.Transport.Format)
	}
	if entry.Transport.BaseURL != "https://tokenharbor.ai/v1/chat/completions" {
		t.Fatalf("base_url = %q", entry.Transport.BaseURL)
	}
	if entry.Transport.ValidateURL != "https://tokenharbor.ai/v1/models" {
		t.Fatalf("validate_url = %q", entry.Transport.ValidateURL)
	}
	if attempts := entry.Transport.Retry.Attempts(429); attempts != 2 {
		t.Fatalf("retry attempts for 429 = %d, want 2", attempts)
	}
	for _, alias := range []string{"th", "thh"} {
		resolved, ok := idx.Provider(alias)
		if !ok || resolved.ID != "tokenharbor" {
			t.Fatalf("alias %q resolves to %q, want tokenharbor", alias, resolved.ID)
		}
	}
	for _, id := range []string{
		"claude-opus-5.5", "claude-sonnet-5", "gpt-6-astra",
		"gpt-6-sol", "deepseek-v4.1-flash:free", "grok-4.7",
	} {
		model, ok := idx.Model("tokenharbor", id)
		if !ok {
			t.Fatalf("seed model %q is missing", id)
		}
		if !model.IsChat() {
			t.Fatalf("model %q must be chat-routable", id)
		}
	}
}
