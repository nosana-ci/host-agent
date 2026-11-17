package install

import (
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
	path, err := Export(filepath.Join(dir, "copy.json"))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := keys.Read(path); err != nil || !got.Equal(key) {
		t.Fatalf("exported key differs: %v", err)
	}
}
