package service

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nosana-ci/host-agent/internal/podman"
)

func TestWaitForPodman(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		attempts := 0
		err := waitForPodman(t.Context(), func(context.Context) (*podman.Info, error) {
			attempts++
			if attempts == 1 {
				return nil, errors.New("socket missing")
			}
			return &podman.Info{}, nil
		})
		if err != nil || attempts != 2 {
			t.Fatalf("got %v after %d probes", err, attempts)
		}
	})
}

func TestWaitForPodmanReturnsLastFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		last := errors.New("HTTP 503")
		attempts := 0
		err := waitForPodman(ctx, func(context.Context) (*podman.Info, error) {
			attempts++
			if attempts == 1 {
				return nil, errors.New("socket missing")
			}
			return nil, last
		})
		if !errors.Is(err, last) || ctx.Err() == nil {
			t.Fatalf("expected final probe error on timeout, got %v", err)
		}
	})
}
