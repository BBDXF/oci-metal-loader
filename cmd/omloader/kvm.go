package main

import (
	"fmt"
	"io"
)

const kvmUsage = `usage: omloader kvm <command>

  doctor                       preflight: /dev/kvm, IOMMU, add-on, firmware (L2)
  addon attach|detach|status   mount/unmount the kvm.sqfs add-on onto /usr (L5)
  ports list|assign|remove|show  USB port table helper (L4/L3, optional)

kvm-vm images boot via 'omloader boot --image NAME' (type: kvm-vm).
`

// kvmSub lists the skeleton subcommands; lanes replace the "not implemented" bodies (see internal/kvm doc index).
var kvmSub = map[string]string{"doctor": "L2", "addon": "L5", "ports": "L3/L4"}

func runKVM(args []string, out, errw io.Writer) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(out, kvmUsage)
		return 0
	}
	if args[0] == "addon" { // L5: cmd/omloader/kvm_addon.go
		return runKVMAddon(args[1:], out, errw)
	}
	lane, ok := kvmSub[args[0]]
	if !ok {
		fmt.Fprintf(errw, "error: unknown kvm command %q\n%s", args[0], kvmUsage)
		return 1
	}
	fmt.Fprintf(errw, "error: omloader kvm %s: not implemented yet (lane %s)\n", args[0], lane)
	return 1
}

func init() { m4Commands["kvm"] = runKVM }
