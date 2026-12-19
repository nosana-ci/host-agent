package service

import (
	"context"
	"fmt"
	"time"

	"github.com/nosana-ci/host-agent/internal/podman"
)

// RestartPodman waits for a working API. The systemd unit only waits for the socket.
func RestartPodman(ctx context.Context, pc *podman.Client) error {
	if err := Systemctl("restart", PodmanUnit); err != nil {
		return err
	}
	const startup = 45 * time.Second
	ready, cancel := context.WithTimeout(ctx, startup)
	defer cancel()
	if err := waitForPodman(ready, pc.Probe); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("podman health check still failing %s after restart: %w", startup, err)
	}
	return nil
}

func waitForPodman(ctx context.Context, probe func(context.Context) (*podman.Info, error)) error {
	for {
		_, err := probe(ctx)
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(2 * time.Second):
		}
	}
}
