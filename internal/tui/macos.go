package tui

import (
	"context"
	"fmt"
	"io"
	"strings"
)

// ---- data supplied by the optional MacOSService (cmd/omloader/tui_macos.go runs the `omloader macos` CLI; tests use a fake) ----

// MacOSVersion is one row of `omloader macos list --json`: a macOS release reachable through macrecovery.
type MacOSVersion struct {
	Name        string // short name ("sequoia")
	Number      string // major version ("15")
	Label       string // display label ("macOS 15 Sequoia")
	BoardID     string // macrecovery board-id
	OSType      string // "default" | "latest"
	CPUModel    string // QEMU CPU model for this version
	Recommended bool   // the stable pick for a first install
}

// MacOSService is implemented by services that support macOS guests (stage 1 of docs/macos-on-linux.md):
// the version catalog, the recovery fetch and the image create all run the `omloader macos` CLI of this
// binary. The installer phase is the boot handoff: BootRequest.Install -> `omloader macos install`.
type MacOSService interface {
	MacOSVersions() ([]MacOSVersion, error)
	// MacOSFetch downloads the recovery BaseSystem + chunklist of version into the cache (verified).
	MacOSFetch(ctx context.Context, version string, w io.Writer) error
	// MacOSFetchBytes reports the bytes downloaded so far (the .part files in the cache) for the progress line.
	MacOSFetchBytes(version string) int64
	// MacOSCreate builds the kvm-vm image (raw base disk, image.yaml, OpenCore media, recovery media);
	// opencore is "" | "download" | "pkg" | a path.
	MacOSCreate(ctx context.Context, version, name, size, opencore string, w io.Writer) error
}

// ---- model ----

func (m *Model) macOSSvc() MacOSService { s, _ := m.Svc.(MacOSService); return s }

// openMacOS is `M` on the Images/Detail screens.
func (m *Model) openMacOS() {
	if m.macOSSvc() == nil {
		m.warn(L.MacOS.NoSvc)
		return
	}
	m.loadMacOS()
	m.Screen = ScrMacOS
}

func (m *Model) loadMacOS() {
	vers, err := m.macOSSvc().MacOSVersions()
	if err != nil {
		m.macErr, m.macVersions = err.Error(), nil
		return
	}
	first := len(m.macVersions) == 0
	m.macErr, m.macVersions = "", vers
	sel := 0
	for i, v := range vers {
		if v.Recommended {
			sel = i
			break
		}
	}
	if first || m.msel >= len(vers) {
		m.msel = sel // first load (or a shrink): the recommended version
	}
	if m.msel < 0 {
		m.msel = 0
	}
}

func (m *Model) selVersion() (MacOSVersion, bool) {
	if m.msel < 0 || m.msel >= len(m.macVersions) {
		return MacOSVersion{}, false
	}
	return m.macVersions[m.msel], true
}

// macImages are the installed macOS images (kvm-vm, profile macos).
func (m *Model) macImages() []ImageInfo {
	var out []ImageInfo
	for _, im := range m.images {
		if isKVM(im) && im.Profile == "macos" {
			out = append(out, im)
		}
	}
	return out
}

// macVis is the number of version rows for a body height (the image block and the note line sit below).
func (m *Model) macVis() int {
	vis := m.bh() - 4 - (1 + len(m.macImages()))
	if vis < 1 {
		vis = 1
	}
	return vis
}

func (m *Model) macosKey(k Key, act string) {
	m.msel = moveSel(act, m.msel, len(m.macVersions), m.bodyRows())
	m.mtop = keepVisible(m.msel, m.mtop, m.macVis())
	r := k.Rune
	if k.Name != "" {
		r = 0
	}
	switch {
	case act == "back" || r == 'q' || r == 'h' || k.Name == "left" || k.Name == "bs":
		m.Screen = ScrImages
		m.RefreshImages()
	case r == 'r':
		m.loadMacOS()
		m.say(L.Refreshed)
	case act == "select":
		m.macCreateFlow()
	case r == 'f':
		m.macFetch()
	case r == 'i':
		m.macInstall()
	}
}

// macNameFor suggests an image name for a version, avoiding the images that exist already.
func (m *Model) macNameFor(base string) string {
	name := base
	for i := 2; m.imageExists(name); i++ {
		name = fmt.Sprintf("%s-%d", base, i)
	}
	return name
}

func (m *Model) imageExists(name string) bool {
	for _, im := range m.images {
		if im.Name == name {
			return true
		}
	}
	return false
}

// macCreateFlow asks for name/size/OpenCore media and creates the image (fetching the recovery files when missing).
func (m *Model) macCreateFlow() {
	svc := m.macOSSvc()
	v, ok := m.selVersion()
	if !ok {
		return
	}
	m.form(L.MacOS.CreateTitle, []string{v.Label, L.MacOS.CreateHelp},
		[]string{L.FieldName, L.MacOS.FieldSize, L.MacOS.FieldOpenCore},
		[]string{m.macNameFor("macos-" + v.Name), "64G", "download"}, func(val []string) {
			name, size, oc := strings.TrimSpace(val[0]), strings.TrimSpace(val[1]), strings.TrimSpace(val[2])
			if name == "" {
				m.warn("name required")
				return
			}
			m.confirm(L.MacOS.CreateTitle, false, []string{fmt.Sprintf(L.MacOS.CreateAsk, name, v.Label, size, orDash(oc))}, func() {
				op := m.startOp("macos create "+name, func(ctx context.Context, w io.Writer) error {
					return svc.MacOSCreate(ctx, v.Name, name, size, oc, w)
				}, func(err error) {
					m.RefreshImages()
					if err != nil {
						m.fail(err)
						return
					}
					m.sayf("created %s (installer phase: i on the macOS screen)", name)
				})
				op.Bytes = func() int64 { return svc.MacOSFetchBytes(v.Name) }
			})
		})
}

// macFetch downloads only the recovery files of the selected version into the cache.
func (m *Model) macFetch() {
	svc := m.macOSSvc()
	v, ok := m.selVersion()
	if !ok {
		return
	}
	m.confirm(L.MacOS.FetchTitle, false, []string{fmt.Sprintf(L.MacOS.FetchAsk, v.Label)}, func() {
		op := m.startOp("macos fetch "+v.Name, func(ctx context.Context, w io.Writer) error {
			return svc.MacOSFetch(ctx, v.Name, w)
		}, func(err error) {
			if err != nil {
				m.fail(err)
				return
			}
			m.sayf("fetched the %s recovery files", v.Name)
		})
		op.Bytes = func() int64 { return svc.MacOSFetchBytes(v.Name) }
	})
}

// macInstall runs the installer phase (OpenCore media + recovery disk) of an existing macOS image.
func (m *Model) macInstall() {
	imgs := m.macImages()
	if len(imgs) == 0 {
		m.warn(L.MacOS.NoImages)
		return
	}
	if len(imgs) == 1 {
		m.macInstallConfirm(imgs[0].Name)
		return
	}
	items := make([]string, 0, len(imgs)+1)
	for _, im := range imgs {
		items = append(items, im.Name)
	}
	items = append(items, L.Cancel)
	m.menu(L.MacOS.InstallTitle, items, func(i int) {
		if i < len(imgs) {
			m.macInstallConfirm(imgs[i].Name)
		}
	})
}

func (m *Model) macInstallConfirm(image string) {
	m.confirm(L.MacOS.InstallTitle, false, []string{fmt.Sprintf(L.MacOS.InstallAsk, image)}, func() {
		m.macInstallNow(image)
	})
}

// macInstallNow ends the TUI with an installer-phase boot request (the same gate as a normal boot:
// a not-yet-initialised image confirms its first-boot init first).
func (m *Model) macInstallNow(image string) {
	if m.initGate(image, "", initNotice, func() { m.macInstallNow(image) }) {
		return
	}
	if lb, ok := m.Svc.(LastBooter); ok && m.prefs().RememberLast {
		lb.RememberBoot(image, "current", false)
	}
	m.res, m.done = Result{Kind: ResBoot, Boot: BootRequest{Image: image, Snapshot: "current", Install: true}}, true
}

// ---- drawing ----

func (m *Model) drawMacOS(c *Canvas) {
	w := m.W
	s := L.MacOS
	c.Put(1, 1, trunc(s.Title, w-2), StBold)
	m.putPos(c, 1, m.msel, len(m.macVersions))
	y := 2
	if m.macErr != "" {
		c.Put(1, y, trunc("error: "+m.macErr, w-3), StErr)
		y++
	} else if v, ok := m.selVersion(); ok {
		c.Put(1, y, trunc(fmt.Sprintf("%s   board=%s   cpu=%s   os=%s", v.Label, v.BoardID, v.CPUModel, v.OSType), w-3), StCur)
		y++
	}
	y++
	c.Put(1, y, s.VersionsHdr, StBold)
	y++
	vis := m.macVis()
	for i := 0; i < vis && m.mtop+i < len(m.macVersions); i++ {
		v := m.macVersions[m.mtop+i]
		sel := m.mtop+i == m.msel
		mark := "  "
		if sel {
			mark = "> "
		}
		rec := ""
		if v.Recommended {
			rec = "*"
		}
		m.putSegs(c, 0, y+i, w-1, []seg{
			{mark, StCur}, {pad(v.Name, 10) + " ", StBase}, {pad(v.Number, 4) + " ", StNormal},
			{pad(v.Label, 20) + " ", StNormal}, {pad(v.CPUModel, 16) + " ", StFaint},
			{pad(v.OSType, 8) + " ", StFaint}, {rec, StOK},
		}, sel)
	}
	m.drawScroll(c, w-1, y, vis, len(m.macVersions), m.mtop)
	imgs := m.macImages()
	y += vis
	c.Put(1, y, s.ImagesHdr, StBold)
	y++
	if len(imgs) == 0 {
		c.Put(2, y, s.NoImages, StDim)
	} else {
		for _, im := range imgs {
			m.putSegs(c, 0, y, w-1, []seg{
				{pad(im.Name, 20) + " ", StBase}, {human(im.Size) + "   ", StFaint}, {"profile=macos", StDim},
			}, false)
			y++
		}
	}
	c.Put(1, m.H-3, trunc(s.Note, w-2), StDim)
}
