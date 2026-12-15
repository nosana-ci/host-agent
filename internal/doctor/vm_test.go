package doctor

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nosana-ci/host-agent/internal/api"
)

func TestCheckVM(t *testing.T) {
	ready := []string{"dev/kvm", "sys/kernel/iommu_groups/0"}
	cases := []struct {
		name   string
		kernel string
		files  []string
		status api.CheckStatus
		detail string
	}{
		{"bare host", "6.8.0-45-generic", nil, api.CheckStatusSkip, "kernel 6.8.0-45-generic; missing: KVM, IOMMU, vfio, SEV-SNP"},
		{"no IOMMU", "6.8.0-45-generic", []string{"dev/kvm"}, api.CheckStatusSkip, "kernel 6.8.0-45-generic; missing: IOMMU, vfio, SEV-SNP"},
		{"KVM and IOMMU", "6.8.0-45-generic", ready, api.CheckStatusOk, "kernel 6.8.0-45-generic; missing: vfio, SEV-SNP"},
		{"old kernel", "5.15.0-100-generic", ready, api.CheckStatusSkip, "kernel 5.15.0-100-generic (needs 6.6+); missing: vfio, SEV-SNP"},
		{"Debian 12 kernel", "6.1.0-18-amd64", ready, api.CheckStatusSkip, "kernel 6.1.0-18-amd64 (needs 6.6+); missing: vfio, SEV-SNP"},
		{"everything", "7.0.0", append(ready, "dev/vfio", "sys/module/kvm_amd/parameters/sev_snp"), api.CheckStatusOk, "kernel 7.0.0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			write(t, filepath.Join(root, "proc/sys/kernel/osrelease"), tc.kernel+"\n")
			for _, p := range tc.files {
				write(t, filepath.Join(root, p), "Y\n")
			}
			c := checkVM(root)
			if c.Status != tc.status || *c.Detail != tc.detail {
				t.Fatalf("got %s %q, want %s %q", c.Status, *c.Detail, tc.status, tc.detail)
			}
		})
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
