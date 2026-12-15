package doctor

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/nosana-ci/host-agent/internal/api"
)

// checkVM reports whether the host can run VM jobs, which needs KVM and an IOMMU.
func checkVM(root string) api.Check {
	exists := func(p string) bool { _, err := os.Stat(filepath.Join(root, p)); return err == nil }
	groups, _ := os.ReadDir(filepath.Join(root, "sys/kernel/iommu_groups"))
	snp, _ := os.ReadFile(filepath.Join(root, "sys/module/kvm_amd/parameters/sev_snp"))
	kvm, iommu := exists("dev/kvm"), len(groups) > 0

	var missing []string
	for _, f := range []struct {
		name string
		ok   bool
	}{{"KVM", kvm}, {"IOMMU", iommu}, {"vfio", exists("dev/vfio")}, {"SEV-SNP", strings.TrimSpace(string(snp)) == "Y"}} {
		if !f.ok {
			missing = append(missing, f.name)
		}
	}
	detail := "all present: KVM, IOMMU, vfio, SEV-SNP"
	if len(missing) > 0 {
		detail = "missing: " + strings.Join(missing, ", ")
	}

	status := api.CheckStatusSkip
	if kvm && iommu {
		status = api.CheckStatusOk
	}
	return check("vm", "Ready for VM jobs", status, detail, "")
}
