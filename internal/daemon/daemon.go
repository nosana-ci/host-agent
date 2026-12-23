// Package daemon wires the agent together: the node supervisor, the updater, the host checks and
// the link to host-manager (claim, heartbeats, commands).
package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/nosana-ci/host-agent/internal/api"
	"github.com/nosana-ci/host-agent/internal/config"
	"github.com/nosana-ci/host-agent/internal/control"
	"github.com/nosana-ci/host-agent/internal/doctor"
	"github.com/nosana-ci/host-agent/internal/keys"
	"github.com/nosana-ci/host-agent/internal/node"
	"github.com/nosana-ci/host-agent/internal/podman"
	"github.com/nosana-ci/host-agent/internal/service"
	"github.com/nosana-ci/host-agent/internal/store"
	"github.com/nosana-ci/host-agent/internal/updater"
	"github.com/nosana-ci/host-agent/internal/version"
)

const (
	heartbeatEvery = 15 * time.Second
	doctorEvery    = 10 * time.Minute
	// firstChecksWait caps how long the first heartbeat waits for the machine checks. After a quick
	// restart the host must report again before host-manager calls it offline, at 60 seconds.
	firstChecksWait = 30 * time.Second
)

type daemon struct {
	cfg     config.Config
	address string // the node address
	st      *store.Store
	pc      *podman.Client
	sup     *node.Supervisor
	upd     *updater.Updater
	ctrl    *control.Client
	bal     *walletBalance
	reach   *reach
	storage *storage
	cmds    chan []job
	cli     *http.Server  // the CLI socket
	checked chan struct{} // closed after the first doctor run

	mu     sync.Mutex
	gpu    api.GpuStatus
	checks []api.Check
	auto   bool   // the autoUpdate setting, as set-config may change it
	moving string // what a handover from the old node waits for
}

func Run(ctx context.Context) error {
	st, err := store.Open(config.StatePath)
	if err != nil {
		return err
	}
	updater.Preflight(st) // before anything a new version could fail at
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("not installed: %w", err)
	}

	if changed, err := service.WriteUnits(); err == nil && changed {
		_ = service.Systemctl("daemon-reload") // the new units take effect at the next restart
	}
	wallet, err := keys.Wallet(config.WalletPath)
	if err != nil {
		return err
	}
	pc := podman.New(config.PodmanSocket)
	sup := node.New(pc, st, cfg.Network)
	bal := newWalletBalance(cfg.Network, keys.Address(wallet))
	sup.WaitingForSOL = bal.waitingForSOL
	d := &daemon{
		cfg: cfg, address: keys.Address(wallet), st: st, pc: pc, sup: sup,
		upd:     updater.New(cfg, st, sup, pc),
		ctrl:    control.New(cfg.HostManager, wallet),
		bal:     bal,
		reach:   newReach(node.Domain(cfg.Network, keys.Address(wallet)), keys.Address(wallet), sup.TunnelOpen),
		storage: newStorage(pc),
		cmds:    make(chan []job, 16),
		checked: make(chan struct{}),
		auto:    cfg.AutoUpdateOn(),
		// host-manager wants arrays before the first doctor run too
		gpu:    api.GpuStatus{Gpus: []api.Gpu{}},
		checks: []api.Check{},
	}
	d.upd.AutoUpdate = d.autoUpdate
	d.cli = &http.Server{Handler: d.localHandler(), ReadHeaderTimeout: 5 * time.Second}
	slog.Info("nosana-host", "version", version.Version, "node", d.address, "host-manager", cfg.HostManager)
	if p := st.State().Update.Pending; p == nil || p.Version != version.Version { // an update says so itself
		st.Info("agent", "host service %s started", version.Version)
	}

	var wg sync.WaitGroup
	for _, run := range []func(context.Context){d.sup.Run, d.upd.Run, d.bal.run, d.reach.run, d.storage.run, d.rebootLoop, d.legacyLoop, d.doctorLoop, d.heartbeatLoop, d.pollLoop, d.commandLoop, d.eventLoop, d.serveLocal} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			run(ctx)
		}()
	}
	wg.Wait()
	return nil
}

func (d *daemon) doctorLoop(ctx context.Context) {
	first := sync.OnceFunc(func() { close(d.checked) })
	for ctx.Err() == nil {
		d.runDoctor(ctx)
		first()
		sleep(ctx, doctorEvery)
	}
}

// runDoctor caches machine checks. Each report adds the live runtime and domain checks.
func (d *daemon) runDoctor(ctx context.Context) []api.Check {
	g, checks := doctor.Run(ctx, d.cfg)
	d.reach.refresh(ctx, time.Now())
	d.mu.Lock()
	d.gpu, d.checks = g, checks
	d.mu.Unlock()
	all, _ := d.liveChecks(ctx, checks)
	return all
}

// heartbeatLoop claims the host while a claim token is saved, and otherwise reports the status
// every heartbeatEvery while the host is linked. Failures back off up to five minutes. The first
// report waits for the machine checks: host-manager dates a check by when it first saw its status,
// so a report without them would make old problems look new after every restart.
func (d *daemon) heartbeatLoop(ctx context.Context) {
	firstChecks, cancel := context.WithTimeout(ctx, firstChecksWait)
	defer cancel()
	fails := 0
	for ctx.Err() == nil {
		var err error
		switch state := d.st.State(); {
		case state.ClaimToken != "":
			err = d.claim(ctx, state.ClaimToken)
		case state.Claimed:
			select {
			case <-d.checked:
			case <-firstChecks.Done():
			}
			err = d.heartbeat(ctx)
		default:
			err = errors.New("not linked to an account: run the install command from the console again")
		}
		wait := heartbeatEvery
		if err != nil {
			fails++
			wait = min(heartbeatEvery<<min(fails, 5), 5*time.Minute)
			if ctx.Err() == nil {
				slog.Warn("control", "err", err, "retryIn", wait)
			}
		} else {
			fails = 0
		}
		sleep(ctx, wait)
	}
}

// claim links the host with the token the installer saved. A token host-manager refuses is
// dropped: the owner makes a new one and runs the install command again. A host that is linked
// already stays linked either way.
func (d *daemon) claim(ctx context.Context, token string) error {
	hostname, _ := os.Hostname()
	err := d.ctrl.Claim(ctx, token, hostname)
	var he *control.HTTPError
	if errors.As(err, &he) && he.Status != 429 && he.Status < 500 {
		_ = d.st.Update(func(s *store.State) { s.ClaimToken = "" })
		return fmt.Errorf("claim refused (%s); make a new install command in the console", he.Message)
	}
	if err != nil {
		return fmt.Errorf("claim: %w", err)
	}
	if err := d.st.Update(func(s *store.State) { s.Claimed, s.ClaimToken = true, "" }); err != nil {
		return err
	}
	slog.Info("linked to the account")
	return nil

}

func (d *daemon) heartbeat(ctx context.Context) error {
	cmds, err := d.ctrl.Heartbeat(ctx, d.status(ctx))
	switch {
	case errors.Is(err, control.ErrUnknownHost):
		_ = d.st.Update(func(s *store.State) { s.Claimed = false })
		return errors.New("host-manager does not know this host anymore; waiting for a new claim")
	case err != nil:
		return fmt.Errorf("heartbeat: %w", err)
	}
	d.queue(ctx, cmds)
	return nil
}

// pollLoop long-polls for commands while the host is linked.
func (d *daemon) pollLoop(ctx context.Context) {
	for ctx.Err() == nil {
		if !d.st.State().Claimed {
			sleep(ctx, heartbeatEvery)
			continue
		}
		cmds, err := d.ctrl.WaitCommands(ctx)
		if err != nil {
			if ctx.Err() == nil && !errors.Is(err, control.ErrUnknownHost) {
				slog.Warn("command poll", "err", err)
			}
			sleep(ctx, heartbeatEvery)
			continue
		}
		d.queue(ctx, cmds)
	}
}

// queue hands the console's commands to commandLoop, each answered to host-manager. host-manager
// delivers each command once, so the heartbeat and the long-poll must not drop or run them
// themselves.
func (d *daemon) queue(ctx context.Context, cmds []api.AgentCommand) {
	if len(cmds) == 0 {
		return
	}
	jobs := make([]job, len(cmds))
	for i, c := range cmds {
		jobs[i] = job{AgentCommand: c, answer: func(result api.CommandResult) {
			if err := d.ctrl.Report(ctx, c.Id, result); err != nil {
				slog.Warn("report command result", "id", c.Id, "err", err)
			}
		}}
	}
	select {
	case d.cmds <- jobs:
	case <-ctx.Done():
	}
}

// commandLoop runs the queued commands, from the console and the CLI, one at a time, and switches
// to a new agent only when no command is waiting: every command it took is answered before the
// process is replaced, the CLI's included.
func (d *daemon) commandLoop(ctx context.Context) {
	switching := false
	for {
		select {
		case <-ctx.Done():
			return
		case jobs := <-d.cmds:
			d.runJobs(ctx, jobs)
		case <-d.upd.Ready():
			switching = true
		}
		if switching && len(d.cmds) == 0 {
			d.closeLocal()
			if len(d.cmds) == 0 { // the CLI may have queued one while the socket closed
				updater.Exec()
			}
		}
	}
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

func (d *daemon) status(ctx context.Context) api.AgentStatus {
	d.mu.Lock()
	g, checks, settings := d.gpu, d.checks, api.AgentSettings{AutoUpdate: d.auto}
	d.mu.Unlock()
	network := api.AgentStatusNetwork(d.cfg.Network)
	n := d.sup.Status()
	n.Reach = d.reach.status()
	if m := d.movingStatus(d.st.State()); m != "" {
		n.Moving = &m
	}
	checks, runtime := d.liveChecks(ctx, checks)
	return api.AgentStatus{
		Version: 1,
		Agent:   api.AgentInfo{Version: version.Version, Commands: d.verbs(), Update: d.upd.Status(), Settings: &settings},
		Node:    n,
		Gpu:     g,
		Disk:    doctor.Disk(),
		Checks:  checks,
		Runtime: runtime,
		Wallet:  d.bal.status(),
		Network: &network,
		System:  d.systemStatus(),
	}
}
