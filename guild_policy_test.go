package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNormalStartupRejectsLegacyPolicyBeforeDiscord(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "fixture.env")
	for _, value := range []string{"", "123456789012345678:party"} {
		if err := os.WriteFile(path, []byte("DISCORD_TOKEN=fixture\nBOT_DENIED_MODULES="+value+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		err := runWithConsole(context.Background(), []string{"-env-file", path}, false, nil)
		if err == nil || !strings.Contains(err.Error(), "policy set") {
			t.Fatalf("startup should reject legacy policy before Discord access: %v", err)
		}
	}
}

func TestWizardRejectsLegacyPolicyBeforeTokenPrompt(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile(".env", []byte("BOT_DENIED_MODULES=\n"), 0600); err != nil {
		t.Fatal(err)
	}
	prompted := false
	err := runWithConsole(context.Background(), []string{"-setup"}, true, func(context.Context, bool) (string, error) {
		prompted = true
		return "fixture", nil
	})
	if err == nil || prompted || !strings.Contains(err.Error(), "policy set") {
		t.Fatalf("wizard should stop before prompting: prompted=%t err=%v", prompted, err)
	}
}

func TestOfflinePolicyCommandSetsAndVerifiesSQLiteRestriction(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bot.db")
	missing := filepath.Join(t.TempDir(), "missing.db")
	if err := runPolicyCommand(context.Background(), []string{"list", "-db", missing}, &bytes.Buffer{}); err == nil {
		t.Fatal("policy list should require an existing database")
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("policy list created a database: %v", err)
	}
	args := []string{"set", "-db", path, "-actor", "123456789012345678", "-guild", "223456789012345678", "-group", "party", "-restricted", "true"}
	var output bytes.Buffer
	if err := runPolicyCommand(context.Background(), args, &output); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "previous=false new=true") {
		t.Fatalf("missing change evidence: %s", output.String())
	}
	output.Reset()
	if err := runPolicyCommand(context.Background(), args, &output); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "Verified current restriction=true") || !strings.Contains(output.String(), "no change was needed") {
		t.Fatalf("repeat set should verify without creating a redundant change: %s", output.String())
	}
	output.Reset()
	if err := runPolicyCommand(context.Background(), []string{"list", "-db", path, "-guild", "223456789012345678"}, &output); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"actor=123456789012345678", "group=party", "previous=false", "new=true"} {
		if !strings.Contains(output.String(), want) {
			t.Fatalf("missing %q in evidence: %s", want, output.String())
		}
	}
}
