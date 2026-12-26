package main

import (
	"os"
	"path/filepath"

	"omloader/internal/boot"
	"omloader/internal/config"
	"omloader/internal/snapmgr"
	"omloader/internal/tui"
)

// initDir is where an image's (or instance's) confirmed init.json lives: the image's own directory for the default instance
// (the single-instance layout, zero migration), the instance's snap directory otherwise.
func (s *realSvc) initDir(image, suffix string) string {
	if suffix == "" {
		return s.imageDir(image)
	}
	return filepath.Join(s.snapRoot, snapmgr.Key(image, suffix))
}

// initFields loads the config + image and builds the prefilled init rows: the config/hint defaults with the hostname
// resolving to the instance KEY, overlaid with the image's own confirmed init.json when there is one (a new instance's
// wizard is prefilled from the base/default init.json).
func (s *realSvc) initFields(image, suffix string) (*config.Config, []boot.InitField, error) {
	res, err := config.Load(s.cfgPath, filepath.Join(s.imageDir(image), "image.yaml"))
	if err != nil {
		return nil, nil, err
	}
	rows := boot.InitPrefill(&res.Config, boot.InitHints(&res.Config, *res.Image), snapmgr.Key(image, suffix))
	if suffix != "" {
		if st, err := boot.LoadInit(s.imageDir(image)); err == nil && st != nil {
			rows = boot.OverlayInit(rows, *st)
		}
	}
	return &res.Config, rows, nil
}

// InitNeeded implements tui.Initer: the image (or instance) has no confirmed first-boot init of its own (and the policy is
// not skip/accept-defaults). An instance without its own init.json always asks, even when the image is initialised.
func (s *realSvc) InitNeeded(image, suffix string) bool {
	if kernelArg("omloader.init") == "accept" {
		return false
	}
	c, err := s.cfg()
	if err != nil || !fileExists(filepath.Join(s.imageDir(image), "image.yaml")) {
		return false // unknown image: the boot itself reports it
	}
	return !boot.InitReady(c.Guest.InitMode(), s.initDir(image, suffix))
}

func (s *realSvc) InitPrefill(image, suffix string) []tui.InitRow {
	_, f, err := s.initFields(image, suffix)
	if err != nil {
		return nil
	}
	rows := make([]tui.InitRow, len(f))
	for i, x := range f {
		rows[i] = tui.InitRow{Key: x.Key, Value: x.Value, Source: x.Source}
	}
	return rows
}

func (s *realSvc) InitSave(image, suffix string, values []string) error {
	c, f, err := s.initFields(image, suffix)
	if err != nil {
		return err
	}
	ed := make([]boot.InitField, len(f))
	for i, x := range f {
		ed[i] = boot.InitField{Key: x.Key, Value: x.Value, Source: x.Source}
		if i < len(values) {
			ed[i].Value = values[i]
		}
	}
	return boot.SaveInit(s.initDir(image, suffix), boot.MergeInit(f, ed, c.Clock.EffRTC()))
}

// loaderClock makes the loader itself (menu, logs) use guest.timezone and clock.rtc. Best effort: it never blocks the boot.
func loaderClock(c *config.Config) {
	tz := c.Guest.Timezone
	if tz == "" {
		tz = "Asia/Shanghai"
	}
	os.Setenv("TZ", tz)
	if _, err := os.Stat("/run/systemd/system"); err != nil {
		return
	}
	r := &boot.ExecRunner{}
	r.Run("timedatectl", "set-timezone", tz)
	rtc := "0"
	if c.Clock.EffRTC() == "localtime" {
		rtc = "1"
	}
	r.Run("timedatectl", "set-local-rtc", rtc)
}
