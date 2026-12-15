package doctor

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nosana-ci/host-agent/internal/api"
)

func TestCheckVM(t *testing.T) {
	cases := []struct {
		name   string
		files  []string
		status api.CheckStatus
		detail string
	}{
		{"bare host", nil, api.CheckStatusSkip, "missing: KVM, IOMMU, vfio, SEV-SNP"},
		{"no IOMMU", []string{"dev/kvm"}, api.CheckStatusSkip, "missing: IOMMU, vfio, SEV-SNP"},
		{"KVM and IOMMU", []string{"dev/kvm", "sys/kernel/iommu_groups/0"}, api.CheckStatusOk, "missing: vfio, SEV-SNP"},
		{"everything", []string{"dev/kvm", "sys/kernel/iommu_groups/0", "dev/vfio", "sys/module/kvm_amd/parameters/sev_snp"}, api.CheckStatusOk, "all present: KVM, IOMMU, vfio, SEV-SNP"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			for _, p := range tc.files {
				full := filepath.Join(root, p)
				if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(full, []byte("Y\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			c := checkVM(root)
			if c.Status != tc.status || *c.Detail != tc.detail {
				t.Fatalf("got %s %q, want %s %q", c.Status, *c.Detail, tc.status, tc.detail)
			}
		})
	}
}
