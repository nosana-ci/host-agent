package doctor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"time"

	"github.com/nosana-ci/host-agent/internal/service"
	"github.com/nosana-ci/host-agent/internal/store"
)

// NVIDIA's apt repository for the container toolkit. apt reads the armored key as it is (.asc),
// so the host needs no gpg.
const (
	toolkitKeyURL = "https://nvidia.github.io/libnvidia-container/gpgkey"
	toolkitKey    = "/usr/share/keyrings/nvidia-container-toolkit.asc"
	toolkitList   = "/etc/apt/sources.list.d/nvidia-container-toolkit.list"
	toolkitRepo   = "deb [signed-by=" + toolkitKey + "] https://nvidia.github.io/libnvidia-container/stable/deb/$(ARCH) /\n"
)

// EnsureGPUTooling installs what the node's GPU containers need besides the driver: the NVIDIA
// Container Toolkit and a CDI spec. It says what it did; a host without a working driver gets
// neither (the driver needs a reboot, so it stays the owner's).
func EnsureGPUTooling(ctx context.Context, say func(string, ...any)) error {
	installed, err := EnsureToolkit(ctx)
	if err != nil {
		return err
	}
	if installed {
		say("NVIDIA Container Toolkit installed")
	}
	spec, err := EnsureCDI(ctx)
	if err != nil {
		return err
	}
	if spec != "" {
		say("CDI spec for the GPUs written to %s", spec)
	}
	return nil
}

// EnsureToolkit installs nvidia-container-toolkit from NVIDIA's repository when nvidia-ctk is
// missing; true when it did.
func EnsureToolkit(ctx context.Context) (bool, error) {
	if _, err := exec.LookPath("nvidia-ctk"); err == nil {
		return false, nil
	}
	if g, err := detectGPUs(ctx); err != nil || !g.Detected {
		return false, errors.New("the NVIDIA Container Toolkit needs a working NVIDIA driver; install the driver (R550 or newer) first")
	}
	if _, err := exec.LookPath("apt-get"); err != nil {
		return false, errors.New("the GPU needs nvidia-container-toolkit; install it from NVIDIA's repository")
	}
	// A repository set up by hand (NVIDIA's own instructions) stays: two keys for one source break apt.
	if _, err := os.Stat(toolkitList); err != nil {
		if err := fetchFile(ctx, toolkitKeyURL, toolkitKey); err != nil {
			return false, fmt.Errorf("NVIDIA's repository key: %w", err)
		}
		if err := store.WriteFile(toolkitList, []byte(toolkitRepo), 0o644); err != nil {
			return false, err
		}
	}
	if err := aptInstall(ctx, "nvidia-container-toolkit"); err != nil {
		return false, err
	}
	return true, nil
}

// EnsureCDI makes a CDI spec for the GPUs when there is none; the spec's path when it did. The
// toolkit's own refresh units are preferred: they write the spec again at every boot and driver
// upgrade, which a spec generated once does not follow.
func EnsureCDI(ctx context.Context) (string, error) {
	if cdiSpec() != "" {
		return "", nil
	}
	if _, err := exec.LookPath("nvidia-ctk"); err != nil {
		return "", errors.New("a CDI spec needs the NVIDIA Container Toolkit")
	}
	if service.Systemctl("enable", "--now", "nvidia-cdi-refresh.path") == nil &&
		service.Systemctl("enable", "nvidia-cdi-refresh.service") == nil {
		_ = service.Systemctl("start", "nvidia-cdi-refresh.service") // a oneshot: done when it returns
		if p := cdiSpec(); p != "" {
			return p, nil
		}
	}
	const spec = "/etc/cdi/nvidia.yaml"
	if err := run(ctx, "nvidia-ctk", "cdi", "generate", "--output="+spec); err != nil {
		return "", err
	}
	return spec, nil
}

// cdiSpec is the first CDI spec for NVIDIA GPUs found, "" without one.
func cdiSpec() string {
	for _, p := range cdiSpecs {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func aptInstall(ctx context.Context, pkg string) error {
	for _, args := range [][]string{{"update", "-qq"}, {"install", "-y", "-qq", pkg}} {
		cmd := exec.CommandContext(ctx, "apt-get", args...)
		cmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("apt-get %s: %v: %s", args[0], err, lastLine(out))
		}
	}
	return nil
}

func fetchFile(ctx context.Context, url, path string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", url, resp.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	return store.WriteFile(path, raw, 0o644)
}
