package kvm

import (
	"fmt"
	"io"
)

// RunBoot launches a kvm-vm image (called from cmd/omloader runBoot when image type is kvm-vm).
// L0 stub; L2 owns this file's replacement (move to launch.go). Returns the process exit code.
func RunBoot(a BootArgs, out, errw io.Writer) int {
	fmt.Fprintf(errw, "error: kvm-vm boot of %q is not implemented yet\n", a.Image)
	return 1
}
