package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	"omloader/internal/inject"
)

func runInjectCPIO(args []string, out, errw io.Writer) int {
	fs := flag.NewFlagSet("inject-cpio", flag.ContinueOnError)
	fs.SetOutput(errw)
	o := fs.String("o", "omloader-init.cpio", "output file")
	stage := fs.String("stage", "build/live/rootfs", "rootfs tree providing mounts.sh, autoboot.sh, units, banner, autologin")
	gz := fs.Bool("gzip", false, "gzip the archive (keep off for GRUB/Ventoy)")
	force := fs.Bool("force", false, "overwrite the output file")
	extra := fs.String("extra", "", "directory copied verbatim into the live root (e.g. usr/sbin/kexec for Debian live)")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	fail := func(err error) int { fmt.Fprintln(errw, "error:", err); return 1 }
	if _, err := os.Stat(*o); err == nil && !*force {
		return fail(fmt.Errorf("%s exists (use --force)", *o))
	}
	exe, err := os.Executable()
	if err != nil {
		return fail(err)
	}
	bin, err := os.ReadFile(exe)
	if err != nil {
		return fail(err)
	}
	var xf []inject.File
	if *extra != "" {
		if xf, err = inject.ExtraFiles(*extra); err != nil {
			return fail(err)
		}
	}
	b, err := inject.Build(*stage, bin, *gz, xf...)
	if err != nil {
		return fail(err)
	}
	if err := os.WriteFile(*o, b, 0o644); err != nil {
		return fail(err)
	}
	fmt.Fprintf(out, "wrote %s (%d bytes, gzip=%v)\n", *o, len(b), *gz)
	return 0
}
