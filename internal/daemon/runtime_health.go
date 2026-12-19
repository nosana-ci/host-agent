package daemon

import (
	"context"
	"time"

	"github.com/nosana-ci/host-agent/internal/api"
	"github.com/nosana-ci/host-agent/internal/bundle"
)

// liveChecks uses a single /info result for both the runtime and its health check.
// The slower machine checks are shared with the doctor loop and must stay unchanged.
func (d *daemon) liveChecks(ctx context.Context, checks []api.Check) ([]api.Check, api.RuntimeStatus) {
	runtime, service := d.runtimeStatus(ctx)
	checks = append(checks[:len(checks):len(checks)], service)
	if detail := d.sup.PullProblem(time.Now()); detail != "" {
		group := "runtime"
		fix := "Check registry availability and the host's outbound connection. The host service retries its own node image automatically."
		checks = append(checks, api.Check{Id: "image-pull", Group: &group, Title: "Image pull failed", Status: api.CheckStatusWarn, Detail: &detail, Fix: &fix})
	}
	return append(checks, *d.reach.check(d.sup.Status().Container == "running")), runtime
}

func (d *daemon) runtimeStatus(ctx context.Context) (api.RuntimeStatus, api.Check) {
	st := api.RuntimeStatus{}
	if b := bundle.Current(); b != "" {
		st.Bundle = &b
	}
	group := "runtime"
	check := api.Check{Id: "podman", Group: &group, Title: "Podman service"}
	info, err := d.pc.Probe(ctx)
	if err != nil {
		detail := err.Error()
		fix := "Restart Podman. If it still fails, run nosana-host logs podman on the host."
		fixable := true
		check.Status, check.Detail, check.Fix, check.Fixable = api.CheckStatusFail, &detail, &fix, &fixable
		return st, check
	}
	st.Reachable = true
	st.PodmanVersion = &info.Version.Version
	st.Storage = d.storage.status()
	detail := "Podman " + info.Version.Version
	if st.Bundle != nil {
		detail += " (" + *st.Bundle + ")"
	}
	check.Status, check.Detail = api.CheckStatusOk, &detail
	return st, check
}
