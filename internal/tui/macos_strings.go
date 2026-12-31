package tui

// MacOSStrings are the UI strings of the macOS screen (kept apart from strings.go; part of Strings).
type MacOSStrings struct {
	Title, HintMacOS, NoSvc, NoImages, Note                      string
	VersionsHdr, ImagesHdr                                       string
	CreateTitle, CreateHelp, FieldSize, FieldOpenCore, CreateAsk string
	FetchTitle, FetchAsk                                         string
	InstallTitle, InstallAsk                                     string
	MenuMacOS                                                    string
	HelpTitle                                                    string
	HelpLines                                                    []string
}

func englishMacOS() MacOSStrings {
	return MacOSStrings{
		MenuMacOS:   "macOS screen (create / fetch / install)...",
		Title:       "macOS (OpenCore + recovery media, stage 1)",
		HintMacOS:   "Enter:create image  f:fetch recovery files  i:installer phase  r:refresh  Esc:back  ?:help",
		NoSvc:       "This build has no macOS support.",
		NoImages:    "No macOS image yet: select a version and press Enter to create one.",
		Note:        "After the installer finishes, boot the image normally (Enter on the Images screen): OpenCore stays attached and boots the installed system.",
		VersionsHdr: "VERSIONS (macrecovery: BaseSystem.dmg + chunklist, sha256 verified)",
		ImagesHdr:   "IMAGES (profile macos)",
		CreateTitle: "Create macOS image",
		CreateHelp: "Downloads the recovery BaseSystem of the version (macrecovery, verified against the server hashes and the Apple chunklist), " +
			"builds the recovery media (FAT32), the OpenCore media and an empty raw base disk, and registers the kvm-vm image.",
		FieldSize:     "Base disk size (e.g. 64G)",
		FieldOpenCore: "OpenCore media: download (pinned ISO) | pkg (OpenCorePkg + generated config) | path",
		CreateAsk:     "Create %s: %s, %s disk, OpenCore media %s? The first run downloads the recovery files and the OpenCore media into the cache.",
		FetchTitle:    "Fetch recovery files",
		FetchAsk:      "Download the recovery BaseSystem + chunklist of %s into the cache?",
		InstallTitle:  "macOS installer phase",
		InstallAsk:    "Boot %s with the OpenCore media AND the recovery disk attached (the installer phase). Run the macOS installer; afterwards boot the image normally and OpenCore boots the installed system.",
		HelpTitle:     "macOS",
		HelpLines: []string{
			"M (Images)   macOS screen: the version catalog (macrecovery), create / fetch / install a macOS guest",
			"  Enter  create the image of the selected version (name, disk size, OpenCore media source; the recovery files",
			"    are fetched and sha256 + chunklist verified; the OpenCore-ISO is a pinned, sha256-verified download)",
			"  f  fetch only the recovery files into the cache (create reuses them)     i  installer phase of an existing image",
			"  After the installer finishes: boot the image normally (Images screen) -- image.yaml's OpenCore media stays attached.",
			"Stage 1: recovery BaseSystem media (Big Sur .. Tahoe; macOS 27 is Apple-silicon only), unverified on real hardware.",
		},
	}
}
