package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiscoverAddedAndRemovedFeature(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "features", "fun_roll")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "feature.go"), []byte("package hello"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := generate(root); err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(filepath.Join(root, "features", "catalog_generated.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "personal-discord-bot/features/fun_roll") {
		t.Fatal("feature not discovered")
	}
	if err := checkCatalog(root); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := checkCatalog(root); err == nil {
		t.Fatal("check accepted a catalog importing a deleted feature")
	}
	if err := generate(root); err != nil {
		t.Fatal(err)
	}
	out, err = os.ReadFile(filepath.Join(root, "features", "catalog_generated.go"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "features/fun_roll") {
		t.Fatal("deleted feature still imported")
	}
}

func TestFeatureFolderCollision(t *testing.T) {
	if checkNames([]string{"Fun_roll", "fun_roll"}) == nil {
		t.Fatal("accepted case collision")
	}
	if err := checkNames([]string{"fun_roll", "daily_quote"}); err != nil {
		t.Fatal(err)
	}
}

func TestRejectInvalidFeatureNames(t *testing.T) {
	for _, name := range []string{"type", "main", "New_feature", "Fun_roll", "has-space", strings.Repeat("a", 33)} {
		root := t.TempDir()
		dir := filepath.Join(root, "features", name)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "feature.go"), []byte("package fixture"), 0644); err != nil {
			t.Fatal(err)
		}
		if _, err := catalog(root); err == nil {
			t.Errorf("accepted %q", name)
		}
	}
}
