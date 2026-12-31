package main

// The TUI talks to the macOS support (stage 1 of docs/macos-on-linux.md) through the CLI of this very
// binary (no downloads linked, like the KVM screen):
//
//	omloader macos list --json                       (version catalog: board-id / CPU model per version)
//	omloader macos fetch VERSION                     (recovery BaseSystem + chunklist into the cache)
//	omloader macos create NAME --version V ...       (the kvm-vm image: disk, image.yaml, OpenCore + recovery media)
//
// The installer phase is the boot handoff: BootRequest.Install -> `omloader macos install NAME` (tuiBoot).
// Progress: MacOSFetchBytes sums the .part files of the version's cache dir while a download runs.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"omloader/internal/tui"
)

// macVersionJSON is one element of `omloader macos list --json` (the JSON keys are the Go field names of
// macos.Version: no tags on the producer side).
type macVersionJSON struct {
	Name        string
	Number      string
	Label       string
	BoardID     string
	MLB         string
	OSType      string
	CPUModel    string
	Recommended bool
}

// MacOSVersions implements tui.MacOSService.
func (s *realSvc) MacOSVersions() ([]tui.MacOSVersion, error) {
	out, err := s.runSelf(context.Background(), "macos", "list", "--json")
	if err != nil {
		return nil, fmt.Errorf("macos list: %w", err)
	}
	var vs []macVersionJSON
	if err := json.Unmarshal(out, &vs); err != nil {
		return nil, fmt.Errorf("macos list: %w", err)
	}
	res := make([]tui.MacOSVersion, 0, len(vs))
	for _, v := range vs {
		res = append(res, tui.MacOSVersion{Name: v.Name, Number: v.Number, Label: v.Label, BoardID: v.BoardID, OSType: v.OSType, CPUModel: v.CPUModel, Recommended: v.Recommended})
	}
	return res, nil
}

// macosRoots is the config part of the `omloader macos` command line (fetch has no images/snap roots).
func (s *realSvc) macosRoots() []string {
	if s.cfgPath != "" {
		return []string{"-c", s.cfgPath}
	}
	return nil
}

// macosInstallArgs is the argument list of the installer-phase boot handoff (tuiBoot -> runMacOS install).
func (s *realSvc) macosInstallArgs(req tui.BootRequest) []string {
	a := []string{"--images-root", s.imagesRoot, "--snap-root", s.snapRoot}
	if req.Snapshot != "" && req.Snapshot != "current" {
		a = append(a, "--snapshot", req.Snapshot)
	}
	if req.Suffix != "" {
		a = append(a, "--instance", req.Suffix)
	}
	return append(a, s.macosRoots()...)
}

// streamSelf runs `omloader ARGS...` with stdout+stderr streamed to w (like KVMAddon).
func (s *realSvc) streamSelf(ctx context.Context, w io.Writer, args ...string) error {
	if s.exec != nil { // tests: the fake exec captures stdout only
		out, err := s.exec(ctx, args...)
		w.Write(out)
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Stdout, cmd.Stderr = w, w
	return cmd.Run()
}

// MacOSFetch implements tui.MacOSService.
func (s *realSvc) MacOSFetch(ctx context.Context, version string, w io.Writer) error {
	return s.streamSelf(ctx, w, append([]string{"macos", "fetch", version}, s.macosRoots()...)...)
}

// MacOSFetchBytes implements tui.MacOSService: the bytes of the .part files in the version's cache dir
// (both the recovery downloads and the OpenCore media land there).
func (s *realSvc) MacOSFetchBytes(version string) int64 {
	c, err := s.cfg()
	if err != nil {
		return 0
	}
	ents, err := os.ReadDir(macosCacheDir(c, "", version))
	if err != nil {
		return 0
	}
	var total int64
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".part") {
			continue
		}
		if fi, err := e.Info(); err == nil {
			total += fi.Size()
		}
	}
	return total
}

// MacOSCreate implements tui.MacOSService.
func (s *realSvc) MacOSCreate(ctx context.Context, version, name, size, opencore string, w io.Writer) error {
	args := []string{"macos", "create", name, "--version", version, "--size", size,
		"--images-root", s.imagesRoot, "--snap-root", s.snapRoot}
	if opencore != "" {
		args = append(args, "--opencore", opencore)
	}
	return s.streamSelf(ctx, w, append(args, s.macosRoots()...)...)
}

var _ tui.MacOSService = (*realSvc)(nil)
