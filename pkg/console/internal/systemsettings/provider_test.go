package systemsettings

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	consoleconfig "github.com/pole-io/pole-server/pkg/console/config"
	"github.com/pole-io/pole-server/pkg/systemconfig"
)

func TestNewSystemSettingsProviderNormalizesObservabilityAndRedactsSecrets(t *testing.T) {
	cfg := &consoleconfig.Config{
		WebServer: consoleconfig.WebServer{
			Mode: "release",
			JWT:  consoleconfig.JWT{SecretKey: "console-private-secret", Expired: 1800},
		},
	}
	cfg.SystemConfigSources = systemconfig.SourceIndex{
		"webServer.mode":             {Kind: systemconfig.SourceStaticFile},
		"webServer.jwt.secretKey":    {Kind: systemconfig.SourceEnvironment, Reference: "env:CONSOLE_JWT_SECRET"},
		"observabilityQuery.timeout": {Kind: systemconfig.SourceStaticFile},
	}

	provider, err := NewSystemSettingsProvider(cfg)
	if err != nil {
		t.Fatalf("NewSystemSettingsProvider() error = %v", err)
	}
	snapshot, err := provider.Effective(context.Background(), systemconfig.Scope{Component: systemconfig.ComponentConsole})
	if err != nil {
		t.Fatalf("Effective() error = %v", err)
	}
	settings := make(map[string]systemconfig.EffectiveSetting)
	for _, setting := range snapshot.Settings {
		settings[setting.Key] = setting
	}
	if got := settings["console.observability.timeout"].Value; got != "10s" {
		t.Fatalf("observability timeout = %#v, want 10s", got)
	}
	if got := settings["console.observability.timeout"].Source.Kind; got != systemconfig.SourceCompiledDefault {
		t.Fatalf("normalized observability source = %q", got)
	}
	secret := settings["console.web.jwt.secret_key"]
	if !secret.Redacted || secret.Value != nil || secret.Source.Reference != "env:CONSOLE_JWT_SECRET" {
		t.Fatalf("jwt secret setting = %#v", secret)
	}
	body, _ := json.Marshal(snapshot)
	if strings.Contains(string(body), "console-private-secret") {
		t.Fatalf("snapshot leaked JWT secret: %s", body)
	}
}

func TestConsoleSystemSettingsHaveExplicitFieldEditPolicies(t *testing.T) {
	provider, err := NewSystemSettingsProvider(&consoleconfig.Config{})
	if err != nil {
		t.Fatalf("NewSystemSettingsProvider() error = %v", err)
	}
	definitions, err := provider.Describe(context.Background(), systemconfig.Scope{Component: systemconfig.ComponentConsole})
	if err != nil {
		t.Fatalf("Describe() error = %v", err)
	}
	if len(definitions) != 20 {
		t.Fatalf("definition count = %d, want 20", len(definitions))
	}
	editable := 0
	for _, definition := range definitions {
		if definition.Description == "" || definition.EditReason == "" {
			t.Fatalf("setting %s has no explicit edit policy: %#v", definition.Key, definition)
		}
		if definition.Editable {
			editable++
		}
	}
	if editable != 10 {
		t.Fatalf("editable count = %d, want 10", editable)
	}
}
