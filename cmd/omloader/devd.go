package main

import (
	"fmt"
	"io"
)

const devdUsage = `usage: omloader devd [--config devd.json]
       omloader devd status --json
       omloader devd learn

USB hot-plug daemon for kvm-vm (udev + QMP usb-host placeholders). Started by the kvm launcher.
`

func runDevd(args []string, out, errw io.Writer) int {
	if len(args) > 0 && (args[0] == "help" || args[0] == "-h" || args[0] == "--help") {
		fmt.Fprint(out, devdUsage)
		return 0
	}
	fmt.Fprintln(errw, "error: omloader devd: not implemented yet (lane L3)")
	return 1
}

func init() { m4Commands["devd"] = runDevd }
