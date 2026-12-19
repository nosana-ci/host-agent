package node

import (
	"context"
	"time"

	"github.com/nosana-ci/host-agent/internal/api"
	"github.com/nosana-ci/host-agent/internal/podman"
)

// observe refreshes the status from the container and the node's own API.
func (s *Supervisor) observe(ctx context.Context, ctr *podman.Container, image string) {
	status := api.NodeStatus{Container: "missing", Image: image}
	var info *Info
	tunnel := false
	if ctr == nil && image == "" {
		status.Container = "unknown"
	}
	if ctr != nil {
		status.Container = ctr.State.Status
		if img := ctr.Config.Labels[LabelImage]; img != "" {
			status.Image = img
		}
		if ctr.State.Running {
			info = readInfo(ctx)
			if info != nil {
				s.observeInfo(&status, info, ctr.State.StartedAt)
			}
			started := ctr.State.StartedAt
			tunnel = s.tunnelFor.Equal(started) || time.Since(started) > tunnelGrace
		}
	}
	s.mu.Lock()
	status.Desired, status.Restarts, status.LastError = s.status.Desired, s.status.Restarts, s.status.LastError
	s.status, s.observed, s.tunnel = status, true, tunnel
	// A failed probe is not evidence that the last pull recovered.
	if info != nil {
		s.nodePull = info.lastPullFailure()
	}
	s.mu.Unlock()
}

func (s *Supervisor) observeInfo(status *api.NodeStatus, info *Info, started time.Time) {
	status.State = &info.State
	status.Activity = info.Activity()
	if p := info.Prompt(); p != "" {
		status.Prompt = &p
	}
	events, last := info.Events(s.eventsAt)
	s.eventsAt = last
	for _, e := range events {
		s.st.Record("node", e.Level, "", "%s", e.Message)
	}
	if info.Opened(started) {
		s.tunnelFor = started
	}
}
