package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	pluginv1 "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
	"github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/manifest"
)

func TestManifestSubscriptions(t *testing.T) {
	m, err := manifest.Load(manifestJSON)
	if err != nil {
		t.Fatal(err)
	}
	if problems := manifest.SubscriptionProblems(m); len(problems) != 0 {
		t.Fatalf("invalid subscriptions: %v", problems)
	}
}

func TestCatalogManifestStandardJSON(t *testing.T) {
	var m pluginv1.PluginManifest
	if err := json.Unmarshal(manifestJSON, &m); err != nil {
		t.Fatalf("Silo catalog JSON decoder: %v", err)
	}
}

func TestGeneratedCatalogStandardJSON(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "dist"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"plugin-linux-amd64", "plugin-linux-arm64"} {
		if err := os.WriteFile(filepath.Join(dir, "dist", file), []byte(file), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), manifestJSON, 0600); err != nil {
		t.Fatal(err)
	}
	script, err := filepath.Abs("scripts/catalog.py")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("python3", script)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "RELEASE_TAG=v0.0.1", "GITHUB_REPOSITORY=sethwv/silo-nfo-tag-sync")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate catalog: %v: %s", err, output)
	}
	data, err := os.ReadFile(filepath.Join(dir, "dist", "catalog.json"))
	if err != nil {
		t.Fatal(err)
	}
	assertCatalogJSON(t, data)
}

func TestPatchedCatalogIfProvided(t *testing.T) {
	path := os.Getenv("SILO_TEST_CATALOG")
	if path == "" {
		t.Skip("no external catalog provided")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	assertCatalogJSON(t, data)
}

func assertCatalogJSON(t *testing.T, data []byte) {
	t.Helper()
	var index struct {
		Plugins []struct {
			Manifest *pluginv1.PluginManifest `json:"manifest"`
		} `json:"plugins"`
	}
	if err := json.Unmarshal(data, &index); err != nil {
		t.Fatalf("Silo catalog JSON decoder: %v", err)
	}
	if len(index.Plugins) != 1 || index.Plugins[0].Manifest.GetPluginId() != "sethwv.nfo-tag-sync" {
		t.Fatalf("unexpected catalog entry: %+v", index.Plugins)
	}
	if err := manifest.Validate(index.Plugins[0].Manifest); err != nil {
		t.Fatalf("catalog manifest validation: %v", err)
	}
}
