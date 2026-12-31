package main

import (
	"testing"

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
