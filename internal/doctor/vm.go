package doctor

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/nosana-ci/host-agent/internal/api"
)

// checkVM reports whether the host can run VM jobs: KVM, an IOMMU, and kernel 6.6 or newer for
// the iommufd GPU passthrough the node uses.
func checkVM(root string) api.Check {
	exists := func(p string) bool { _, err := os.Stat(filepath.Join(root, p)); return err == nil }
	groups, _ := os.ReadDir(filepath.Join(root, "sys/kernel/iommu_groups"))
	snp, _ := os.ReadFile(filepath.Join(root, "sys/module/kvm_amd/parameters/sev_snp"))
	release, _ := os.ReadFile(filepath.Join(root, "proc/sys/kernel/osrelease"))
	kernel := strings.TrimSpace(string(release))
	kvm, iommu, newKernel := exists("dev/kvm"), len(groups) > 0, kernelAtLeast(kernel, 6, 6)

	var missing []string
	for _, f := range []struct {
		name string
		ok   bool
	}{{"KVM", kvm}, {"IOMMU", iommu}, {"vfio", exists("dev/vfio")}, {"SEV-SNP", strings.TrimSpace(string(snp)) == "Y"}} {
		if !f.ok {
			missing = append(missing, f.name)
		}
	}
	detail := "kernel " + kernel
	if !newKernel {
		detail += " (needs 6.6+)"
	}
	if len(missing) > 0 {
		detail += "; missing: " + strings.Join(missing, ", ")
	}

	status := api.CheckStatusSkip
	if kvm && iommu && newKernel {
		status = api.CheckStatusOk
	}
	return check("vm", "Ready for VM jobs", status, detail, "")
}

func kernelAtLeast(release string, major, minor int) bool {
	var ma, mi int
	if _, err := fmt.Sscanf(release, "%d.%d", &ma, &mi); err != nil {
		return false
	}
	return ma > major || ma == major && mi >= minor
}
