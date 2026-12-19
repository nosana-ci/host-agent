package daemon

import (
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/nosana-ci/host-agent/internal/api"
	"github.com/nosana-ci/host-agent/internal/node"
	"github.com/nosana-ci/host-agent/internal/podman"
	"github.com/nosana-ci/host-agent/internal/store"
)

func TestLivePodmanFailureAndRecovery(t *testing.T) {
	var probes atomic.Int32
	d := runtimeDaemon(t, func(w http.ResponseWriter, r *http.Request) {
		if probes.Add(1) == 1 {
			http.Error(w, "private response", http.StatusServiceUnavailable)
			return
		}
		healthyInfo(w, r)
	})
	cached := make([]api.Check, 1, 4)
	cached[0].Id = "disk"
	first, down := d.liveChecks(t.Context(), cached)
	check := first[1]
	if down.Reachable || check.Id != "podman" || check.Status != api.CheckStatusFail || check.Fixable == nil || !*check.Fixable || !strings.Contains(*check.Detail, "/info returned HTTP 503") {
		t.Fatalf("down: %+v %+v", down, check)
	}
	next, up := d.liveChecks(t.Context(), cached)
	if !up.Reachable || *up.PodmanVersion != "5.8.8" || next[1].Status != api.CheckStatusOk || next[1].Fixable != nil || next[1].Fix != nil {
		t.Fatalf("up: %+v %+v", up, next)
	}
	if probes.Load() != 2 || first[1].Status != api.CheckStatusFail || cached[:2][1].Id != "" {
		t.Fatal("expected one probe per report with independent snapshots")
	}
}

func TestPullFailureDoesNotFailPodman(t *testing.T) {
	var pulled atomic.Bool
	d := runtimeDaemon(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v5.0.0/libpod/images/pull":
			http.Error(w, "private response", http.StatusServiceUnavailable)
		case "/v5.0.0/libpod/info":
			healthyInfo(w, r)
		default:
			if !pulled.Load() {
				http.NotFound(w, r)
			}
		}
	})
	d.sup.SetImage("example/node:v1")
	if d.sup.Pull(t.Context()) == nil {
		t.Fatal("expected failed pull")
	}
	checks, runtime := d.liveChecks(t.Context(), nil)
	pull := checks[1]
	if !runtime.Reachable || checks[0].Status != api.CheckStatusOk || pull.Id != "image-pull" || pull.Fixable != nil || pull.Status != api.CheckStatusWarn || !strings.Contains(*pull.Detail, "503") {
		t.Fatalf("runtime %+v checks %+v", runtime, checks)
	}
	pulled.Store(true)
	if err := d.sup.Pull(t.Context()); err != nil {
		t.Fatal(err)
	}
	checks, _ = d.liveChecks(t.Context(), nil)
	for _, check := range checks {
		if check.Id == "image-pull" {
			t.Fatal("warning persisted after the image became available")
		}
	}
}

func healthyInfo(w http.ResponseWriter, _ *http.Request) {
	_, _ = w.Write([]byte(`{"version":{"Version":"5.8.8"}}`))
}

func runtimeDaemon(t *testing.T, serve http.HandlerFunc) *daemon {
	t.Helper()
	dir := t.TempDir()
	socket := filepath.Join(dir, "podman.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(serve)
	if err := server.Listener.Close(); err != nil {
		t.Fatal(err)
	}
	server.Listener = listener
	server.Start()
	t.Cleanup(server.Close)
	st, err := store.Open(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	pc := podman.New(socket)
	return &daemon{pc: pc, st: st, sup: node.New(pc, st, "devnet"), reach: &reach{}, storage: newStorage(pc), cmds: make(chan []job, 1)}
}
