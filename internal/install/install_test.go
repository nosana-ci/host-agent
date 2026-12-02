package install

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nosana-ci/host-agent/internal/config"
	"github.com/nosana-ci/host-agent/internal/keys"
)

func TestExport(t *testing.T) {
	dir := t.TempDir()
	old := config.WalletPath
	config.WalletPath = filepath.Join(dir, "nosana_key.json")
	t.Cleanup(func() { config.WalletPath = old })
	t.Setenv("SUDO_USER", "")
	key, err := keys.Wallet(config.WalletPath)
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(dir, "other.json")
	if _, err := keys.Wallet(other); err != nil {
		t.Fatal(err)
	}
	notKey := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(notKey, []byte("notes"), 0o600); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(dir, "backups")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		to, want string
		ok       bool
	}{
		{filepath.Join(dir, "copy.json"), filepath.Join(dir, "copy.json"), true},
		{filepath.Join(dir, "copy.json"), filepath.Join(dir, "copy.json"), true}, // the same key again
		{sub, filepath.Join(sub, "nosana_key-"+keys.Address(key)+".json"), true},
		{other, "", false},  // another key: maybe its only copy
		{notKey, "", false}, // not a key at all
	} {
		path, err := Export(tc.to)
		if !tc.ok {
			if err == nil {
				t.Errorf("%s: replaced", tc.to)
			}
			continue
		}
		if err != nil || path != tc.want {
			t.Fatalf("%s: got %q, %v; want %q", tc.to, path, err, tc.want)
		}
		if got, err := keys.Read(path); err != nil || !got.Equal(key) {
			t.Fatalf("%s: exported key differs: %v", tc.to, err)
		}
	}
	if got, err := keys.Read(other); err != nil || got.Equal(key) {
		t.Fatal("the other key was overwritten")
	}
}
