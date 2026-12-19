package node

import (
	"context"
	"log/slog"
	"time"

	"github.com/nosana-ci/host-agent/internal/podman"
	"github.com/nosana-ci/host-agent/internal/store"
)

// Image is the node image the release names, the one the container runs or will run.
func (s *Supervisor) Image() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.image
}

// SetImage changes the node image; the container is recreated once the node is idle.
func (s *Supervisor) SetImage(image string) {
	if image == "" {
		return
	}
	s.mu.Lock()
	changed := image != s.image
	if changed {
		s.releasePull = pullFailure{}
	}
	s.image = image
	s.mu.Unlock()
	if changed {
		_ = s.st.Update(func(state *store.State) { state.NodeImage = image })
		s.poke()
	}
}

// ensureImage pulls image when it is not here yet and reports whether it did.
func (s *Supervisor) ensureImage(ctx context.Context, image string) (bool, error) {
	exists, err := s.pc.ImageExists(ctx, image)
	if err != nil {
		return false, err
	}
	if !exists {
		slog.Info("node: pulling image", "image", image)
		err = s.pc.Pull(ctx, image)
	}
	var failure pullFailure
	if err != nil {
		failure = pullFailure{at: time.Now(), detail: err.Error()}
	}
	s.mu.Lock()
	if s.image == image {
		s.releasePull = failure
	}
	s.mu.Unlock()
	return !exists, err
}

// Pull fetches the node image unless it is there already, so a node held back starts at once.
func (s *Supervisor) Pull(ctx context.Context) error {
	_, err := s.ensureImage(ctx, s.Image())
	return err
}

// PullProblem separates a failed image transfer from the live Podman probe.
// The supervisor retries its own pull. Only the node can retry a job's pull.
func (s *Supervisor) PullProblem(now time.Time) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	const recent = 10 * time.Minute
	last := s.nodePull
	if s.releasePull.at.After(last.at) {
		last = s.releasePull
	}
	if now.Sub(last.at) < recent {
		return last.detail
	}
	return ""
}

type pullFailure struct {
	at     time.Time
	detail string
}

// A successful retry resolves that image's failure, even with other pulls in flight.
func (i *Info) lastPullFailure() pullFailure {
	succeeded := make(map[string]bool)
	for j := len(i.History) - 1; j >= 0; j-- {
		h := i.History[j]
		switch h.Status {
		case "pulling-image-success":
			succeeded[str(h.Details["image"])] = true
		case "pulling-image-failed":
			if !succeeded[str(h.Details["image"])] {
				return pullFailure{at: h.At, detail: "The node reported a failed image pull. " + podman.PullCause(str(h.Details["error"]))}
			}
		}
	}
	return pullFailure{}
}
