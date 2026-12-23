package daemon

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/nosana-ci/host-agent/internal/api"
	"github.com/nosana-ci/host-agent/internal/config"
	"github.com/nosana-ci/host-agent/internal/control"
	"github.com/nosana-ci/host-agent/internal/store"
	"github.com/nosana-ci/host-agent/internal/updater"
)

// A report without the machine checks would make host-manager date them anew.
func TestFirstHeartbeatWaitsForTheMachineChecks(t *testing.T) {
	reports := make(chan []api.Check, 1)
	hm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Status api.AgentStatus `json:"status"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		reports <- body.Status.Checks
		_, _ = w.Write([]byte(`{"commands":[]}`))
	}))
	t.Cleanup(hm.Close)
	d := runtimeDaemon(t, healthyInfo)
	_, wallet, _ := ed25519.GenerateKey(rand.Reader)
	d.ctrl = control.New(hm.URL, wallet)
	d.upd = updater.New(config.Config{}, d.st, d.sup, d.pc)
	d.bal = newWalletBalance("devnet", "address")
	d.checked = make(chan struct{})
	if err := d.st.Update(func(s *store.State) { s.Claimed = true }); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); d.heartbeatLoop(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	select {
	case <-reports:
		t.Fatal("reported before the machine checks ran")
	case <-time.After(200 * time.Millisecond):
	}
	d.mu.Lock()
	d.checks = []api.Check{{Id: "disk", Status: api.CheckStatusWarn}}
	d.mu.Unlock()
	close(d.checked)
	select {
	case checks := <-reports:
		if len(checks) == 0 || checks[0].Id != "disk" {
			t.Fatalf("checks: %+v", checks)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no report after the machine checks ran")
	}
}
