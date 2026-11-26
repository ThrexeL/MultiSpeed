package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ThrexeL/MultiSpeed/internal/config"
)

// useTempProfileDir points the wizard at a temp directory so the test never
// writes to, or reads from, the real user profile. It does not depend on
// environment variables whose meaning differs per platform.
func useTempProfileDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	prev := profileBaseDir
	profileBaseDir = dir
	t.Cleanup(func() { profileBaseDir = prev })
	return dir
}

func TestProfileSavePathHonorsInjectedDir(t *testing.T) {
	dir := useTempProfileDir(t)
	want := filepath.Join(dir, "MultiSpeed", "client.json")
	if got := profileSavePath(); got != want {
		t.Fatalf("profileSavePath() = %q, want %q", got, want)
	}
	st := NewApp().GetSetup()
	if !filepath.IsAbs(st.ProfilePath) {
		t.Fatalf("GetSetup reported a non-absolute profile path %q", st.ProfilePath)
	}
	if st.ProfilePath == "" {
		t.Fatal("GetSetup reported an empty profile path")
	}
	// The wizard must offer to save into the directory it reports.
	if filepath.Dir(st.ProfilePath) != filepath.Dir(want) {
		t.Fatalf("GetSetup profile path %q is not under the injected dir", st.ProfilePath)
	}
}

func TestPreviewAndSaveSetup(t *testing.T) {
	dir := useTempProfileDir(t)

	relayKeys, err := config.NewKeys()
	if err != nil {
		t.Fatal(err)
	}
	clientKeys, err := config.NewKeys()
	if err != nil {
		t.Fatal(err)
	}
	code, err := config.NewJoinCode("203.0.113.9:7443", relayKeys.PublicKey, clientKeys.PrivateKey, "test-client")
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := config.EncodeJoinCode(code)
	if err != nil {
		t.Fatal(err)
	}

	app := NewApp()
	preview, err := app.PreviewJoin(encoded)
	if err != nil {
		t.Skipf("no usable adapters on this machine: %v", err)
	}
	if preview.Server != "203.0.113.9:7443" || preview.ClientName != "test-client" {
		t.Fatalf("preview = %+v", preview)
	}
	if len(preview.Adapters) == 0 {
		t.Skip("no usable adapters on this machine")
	}

	var selected []string
	for _, adapter := range preview.Adapters {
		selected = append(selected, adapter.Interface)
	}
	profile, err := app.SaveSetup(encoded, selected)
	if err != nil {
		t.Fatal(err)
	}
	if profile.Server != preview.Server {
		t.Fatalf("profile server = %q", profile.Server)
	}
	if len(profile.Paths) != len(selected) {
		t.Fatalf("profile paths = %v, want %d entries", profile.Paths, len(selected))
	}

	// The profile must land inside the injected directory, not the real one.
	path := profileSavePath()
	if rel, err := filepath.Rel(dir, path); err != nil || rel == ".." || filepath.IsAbs(rel) {
		t.Fatalf("profile path %q is not inside the test directory %q", path, dir)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("profile was not written to %s: %v", path, err)
	}
	var saved config.Client
	if err := config.Load(path, &saved); err != nil {
		t.Fatalf("saved profile is not readable: %v", err)
	}
	if len(saved.Paths) != len(selected) {
		t.Fatalf("saved paths = %v", saved.Paths)
	}

	if _, err := app.SaveSetup(encoded, []string{"does-not-exist"}); err == nil {
		t.Fatal("saved a profile with no real adapters")
	}
}

// SaveSetup must reject an empty selection before touching the filesystem.
func TestSaveSetupRejectsEmptyAdapterList(t *testing.T) {
	dir := useTempProfileDir(t)

	relayKeys, err := config.NewKeys()
	if err != nil {
		t.Fatal(err)
	}
	clientKeys, err := config.NewKeys()
	if err != nil {
		t.Fatal(err)
	}
	code, err := config.NewJoinCode("203.0.113.9:7443", relayKeys.PublicKey, clientKeys.PrivateKey, "test-client")
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := config.EncodeJoinCode(code)
	if err != nil {
		t.Fatal(err)
	}

	app := NewApp()
	if _, err := app.SaveSetup(encoded, nil); err == nil {
		t.Fatal("saved a profile with no adapters selected")
	}
	if _, err := os.Stat(filepath.Join(dir, "MultiSpeed", "client.json")); !os.IsNotExist(err) {
		t.Fatalf("a rejected save still created a profile (stat err = %v)", err)
	}
}

func TestPreviewJoinRejectsGarbage(t *testing.T) {
	useTempProfileDir(t)
	app := NewApp()
	for _, code := range []string{"", "not-a-code", "MS1" + string(make([]byte, 40))} {
		if _, err := app.PreviewJoin(code); err == nil {
			t.Fatalf("PreviewJoin(%q) accepted an invalid join code", code)
		}
	}
}
