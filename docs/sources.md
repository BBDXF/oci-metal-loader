# Sources and mirrors (`sources.yaml`)

`omloader pull`, `omloader images list` and the TUI *Pull* tab read their catalogs from **sources**. Every source can be reached
through the official server or through one of several **mirrors**. All of it is defined in ONE file, `sources.yaml`; there are
no server URLs in the Go code except the embedded copy of that file (`configs/sources.yaml`).

## Where the file lives (later wins)

1. built in (embedded in the binary, `configs/sources.yaml`)
2. `/etc/omloader/sources.yaml` (installed in the live ISO by `build/mk-iso-inner.sh`)
3. `<ISO host partition>/omloader/sources.yaml` (the partition the ISO file was found on, Ventoy)
4. `/mnt/snap/omloader/sources.yaml` (OMLOADER partition)
5. `/mnt/images/omloader/sources.yaml` (the **data partition** — the place for your own copy)
6. `$OML_SOURCES`, then `sources.yaml` / `omloader/sources.yaml` next to the file given with `-c`
7. finally `sources:` inside `omloader.yaml` / `boot.yaml` (the same keys; this wins over every sources file)

Layers are deep-merged field by field: you only write what changes. A source or mirror cannot be deleted by a later layer, it
is switched off with `enabled: false`. Lists (`rewrite`, `mirrors`) are replaced, not appended. Only the keys `sources` and
`default_source` are allowed in a sources file; anything else is an error naming file and line. Check with
`omloader config validate -c omloader.yaml` (errors such as `sources.lxc-images.servers.nju.url: required`),
`omloader config show --resolved` shows which layer/line every value comes from. JSON schema: `schema/sources.schema.json`.

## Format

```yaml
default_source: lxc-images            # used when neither --source nor a spec prefix is given
sources:
  NAME:                               # [a-z0-9][a-z0-9_.-]*
    title: free text
    type: simplestreams               # simplestreams | cloud-images | http | oci-registry | local
    url: https://images.example.org   # the official server (oci-registry: a registry host)
    enabled: true                     # false = hide/disable (also for a built-in one)
    mirror: official                  # official | auto | a server id below
    mirrors: []                       # extra plain URLs after the official one (legacy, kept for omloader.yaml users)
    proxy: ""                         # per source: http://.. | socks5://.. | direct
    rewrite: []                       # [{from: URL-prefix, to: URL-prefix}] applied to every URL of the source
    servers:                          # named mirrors
      ID:
        title: free text
        url: https://mirror.example/lxc-images   # base URL (oci-registry: host or https://host)
        path: ""                                  # optional path appended to url
        region: cn                                # used by mirror_policy.region_preset
        enabled: true                             # false removes a built-in mirror
        rewrite:                                  # prefix rewrites of the RELATIVE path (index, catalog, blobs), this server only
          - {from: "streams/v1/", to: "meta/simplestreams/v1/"}
```

Selection (`mirror`, `--mirror`):

| value | meaning |
|---|---|
| `official` (default) | the source `url`, then `mirrors:`; with `mirror_policy.region_preset: cn` also the `region: cn` servers as fallbacks |
| `auto` | the official server, `mirrors:` and every enabled server are probed (HEAD of the index); they are tried fastest first, failing ones last. If one fails during a download the next is used |
| `<id>` | that server first, the official server and the rest as fallback (`mirror_policy.strategy: mirror-only` = only that server) |

Mirrors only supply bytes: every image file is sha256-checked against the catalog. The catalog itself is not signature-verified
(a warning says when it came from a mirror).

Requests send `User-Agent: omloader/1` because USTC refuses Go's default one.

## Built-in sources and mirrors

Verified from a real machine (index + catalog downloaded by `omloader images list --mirror X`; HTTP Range request
on an image file; `omloader source test --mirror auto`). Re-curated 2026-12: every built-in mirror re-verified then, the old
new mirrors added and rejected candidates documented in the comments of
`configs/sources.yaml`.

| source | official | mirrors (id) | notes |
|---|---|---|---|
| `lxc-images` (default) | images.linuxcontainers.org | `tuna`, `nju`, `cernet` (CN, kept: one verification run on a TLS-intercepting network saw zero-filled metadata from them — other networks may be fine, and an unusable mirror falls back to the official server), `ca`, `za` (official regional servers), `fra1`, `sgp1`, `nyc3`, `sfo3`, `syd1`, `blr1` (official regional caches), `nyist`, `sdu`, `hernet` (CN, `…/lxc-images`) | debian, ubuntu (+ desktop VM variants), mint (containers), arch, alpine, fedora, ... All serve `streams/v1/` directly (no rewrite). The official server GeoIP-redirects `/images/...` to the nearest cache; the caches 302 the metadata back to the official server and serve the image files. **Removed 2026-12**: `tuna`, `nju`, `cernet` (and `bfsu`/`iscas` never added) — their simplestreams metadata is zero-filled (right content-length, every byte NUL, HEAD passes). **USTC has no lxc-images** (404). |
| `lxd-images` | images.lxd.canonical.com | – | Canonical's LXD server, same layout, subset of the above. **No public mirror exists** (2026-12 hunt: every CN tree, all 36 mirrorz sites, relays — see the comment in `configs/sources.yaml`); the host does not GeoIP-redirect. |
| `ubuntu-releases` | cloud-images.ubuntu.com/releases | `nju`, `sjtu`, `iscas` (`…/ubuntu-cloud-images/releases`) | Ubuntu cloud/server images, no desktop. `sjtu` is the SJTUG/CERNET S3 backend (one entry for all three aliases); its signed-URL redirect answers HEAD with 403, so `source test` reports `sjtu` FAIL even though GET (`images list`, `pull`) works. TUNA/USTC/BFSU/CERNET/HUAWEICLOUD/Tencent carry no `releases/` tree (404); zju's 19 MB catalog never came down intact. |
| `ubuntu-daily` | cloud-images.ubuntu.com/daily | `tuna`, `ustc`, `nju`, `bfsu`, `huaweicloud`, `iscas`, `cernet` (`…/ubuntu-cloud-images/daily`) | `cernet`'s `daily/` redirected to ftp.sjtu.edu.cn (no `daily/`, 404) on the verification network; kept — an unusable mirror falls back to the official server. |
| `cloud-images` | each distributor's own host (Ubuntu: cloud-images.ubuntu.com) | 31 servers: `tuna`, `ustc`, `nju`, `aliyun`, `bfsu`, `cernet`, `fau`, `hernet`, `hit`, `huaweicloud`, `hust`, `init7`, `iscas`, `jlu`, `kernel`, `leaseweb`, `lzu`, `netease`, `nwafu`, `nyist`, `pku`, `rackspace`, `rwth`, `sdu`, `sjtu`, `sjtug`, `sustech`, `tencent`, `volces`, `xjtu`, `xtom` (per-distro rewrite rules; a server without a rule for a distro falls back to its official host) | The distributors' OFFICIAL cloud qcow2 VM images (Ubuntu, Debian, Fedora, Arch, AlmaLinux, Rocky, CentOS Stream, Alpine; FreeBSD resolved but not listed, see below), discovered at runtime from their own catalog/checksum documents. See [Cloud images](#cloud-images-source) below. |
| `dockerhub` (experimental) | registry-1.docker.io | `1ms` docker.1ms.run, `daocloud` docker.m.daocloud.io, `xuanyuan` docker.xuanyuan.me, `vvvv` proxy.vvvv.ee, `jiaxin` docker.jiaxin.site, `hubfast` free.hubfast.cn | `/v2/` answers 401 = alive. Not listed because they failed: docker.nju.edu.cn (403), hub.rat.dev (redirect), docker.mirrors.ustc.edu.cn, mirror.ccs.tencentyun.com, dockerproxy.net / dockerproxy.link / registry.cyou (flaky), 163/baidu/sjtug hosts (unreachable) |

`mirrors.cernet.edu.cn` ([help.mirrors.cernet.edu.cn](https://help.mirrors.cernet.edu.cn/)) is CERNET's unified entry: it redirects to the
nearest university mirror that carries the repository. It is built in for `lxc-images` and `ubuntu-daily`. On one verification network (2026-12) the lxc-images trees it points at (TUNA/NJU) returned zero-filled metadata and its `daily/` redirected to ftp.sjtu.edu.cn, which has no `daily/`; that may be specific to the network, so the entries stay and a mirror whose document does not parse falls back to the official server.

Mirrors can answer `429` when polled hard (NJU did during testing) — `auto`/fallback then moves on.

## CLI

```
omloader source list [NAME]                       sources, servers (* = selected), default
omloader source test [NAME] [--mirror auto]       latency of every server, "fastest:" line (registries: GET /v2/)
omloader images list --source ubuntu-releases --mirror nju [--variant desktop] [--type vm] [keywords]
omloader pull lxc:ubuntu/noble/desktop --vm --mirror nyist       # = --variant desktop; spec prefix lxc = default source
omloader pull ubuntu-releases:ubuntu/noble [--vm] --mirror auto  # prefix = source name
omloader source ref alpine:3 --mirror auto        # Docker Hub reference for a proxy: docker.m.daocloud.io/library/alpine:3
```

TUI: *Pull* tab, `m` cycles the mirror of the selected source (official, auto, ids), `t` tests it (latency per server),
Enter loads the catalog through it; the pull uses the same mirror. See docs/tui.md.

### Variants

`--variant` (or the third part of the spec) selects the variant: `default`, `cloud`, `desktop`, ... Ubuntu cloud images have only
`default`. `omloader images list ubuntu desktop` shows them (VM only: jammy, noble, resolute, stonking when checked).

## Ubuntu cloud images

Catalog items used: `lxd.tar.xz` (metadata) + `squashfs` (container) or `disk1.img` (VM, qcow2). A container pull is the same path
as linuxcontainers (squashfs rootfs). A VM pull imports `disk1.img` like the linuxcontainers `disk-kvm.img`
(kernel/initrd/root partition detection by the same code). The catalog listing and mirror selection for these sources was tested against the
real servers; a full multi-GB pull of an Ubuntu cloud image was NOT run in the tests.

## Cloud images (source)

The `cloud-images` source lists the distributors' **official** cloud VM images (qcow2) — Ubuntu, Debian, Fedora, Arch, AlmaLinux,
Rocky, CentOS Stream, Alpine — discovered at runtime from each distributor's own documents (simplestreams, releases.json, CHECKSUM
files, SHA512SUMS, directory indexes; `omloader/internal/cloudimg`). There is no built-in catalog: every list/pull reads the
documents live (cached with the usual TTL).

```
omloader images list --source cloud-images [--mirror tuna] [keywords]   # e.g. cloud-images:alpine/3.22/cloudinit  vm  3.22.8  175 MiB
omloader pull cloud-images:alpine/3.22/cloud --mirror tuna              # spec: <source>:<distro>/<release>[/<variant>]; default name cloud-<distro>-<release>
```

The catalog documents are always read from the **official host first** (a lagging mirror must not describe files it does not
have); the image files themselves are downloaded from the selected mirror when it has a `rewrite` rule for that distro's URL
prefix, otherwise from the official host — and are checksum-verified (sha256, or sha512 for Debian/Alpine sidecars) wherever
they came from. A pull imports the file as a **raw whole-disk VM image** — the same `qemu-img convert` → `base.raw` + kernel/initrd
probe pipeline as `pull … --vm` — and it boots kexec'd like every other `lxd-vm` (x86_64 images only).

**kexec caveats** (the guest runs on the loader's kernel, there is no virtual hardware for it):

* the guest's own kernel must carry the NIC/storage drivers the loader's `prepareGuest` module check finds — cloud images ship
  generic kernels with virtio/net drivers built in or as modules, so this normally works; a guest whose kernel lacks them fails
  at boot, not at import;
* first-boot settings (hostname, root password, users, …) come from the **existing wizard** on first boot, like any other
  lxd-vm image;
* **FreeBSD** is resolved by the catalog but deliberately not listed/pullable: its image is a UFS disk without a Linux kernel,
  so kexec cannot boot it (it ships `.qcow2.xz`; the resolver stays in `cloudimg` — decompress with `xz -dc` and use
  `omloader import vm-disk`, or run it as a `kvm-vm` guest).

## Deepin, Linux Mint, others

* **Linux Mint**: only as *containers* (`mint/vanessa|vera|victoria|virginia|wilma`, `default`/`cloud`) in `lxc-images`; no VM images.
* **Deepin**: no LXD/simplestreams catalog exists anywhere we could find (linuxcontainers, Canonical): there is nothing to add.
  Build or convert an image yourself and `omloader import lxd-vm PATH --name deepin` (disk.qcow2) or `omloader import lxd ...`.
* Anything with a simplestreams server of its own can be added as a source (below); Debian desktop images do not exist as catalog images.

## Add your own source or mirror

`<data partition>/omloader/sources.yaml`:

```yaml
default_source: lxc-images
sources:
  lxc-images:
    mirror: auto                      # fastest working mirror, fall back to the others
    servers:
      ca: {enabled: false}             # remove a built-in mirror
      sjtu:                           # add one (a different base URL + path, own metadata location)
        title: Company mirror
        url: https://mirror.corp.example
        path: /images/lxc
        rewrite: [{from: "streams/v1/", to: "meta/simplestreams/v1/"}]
  lxd-images: {enabled: false}        # hide a built-in source
  corp-images:                        # a private simplestreams server (index at streams/v1/index.json)
    title: Corp image server
    type: simplestreams
    url: https://images.corp.example
    proxy: direct
  dockerhub:
    mirror: auto
    servers:
      corp-proxy: {url: registry.corp.example}
```

## Docker Hub (experimental)

OCI images are EXPERIMENTAL and on by default (switch off: `experimental.oci_images: false`, `OML_EXPERIMENTAL=off` or `omloader.experimental=off`; `--experimental-oci` is accepted for compatibility). Known limits: needs systemd-or-shell images, no port mapping, proxies uneven. The loader ISO bundles the
static registry client **`crane`** (google/go-containerregistry, Apache-2.0, pinned + sha256-checked in `build/Containerfile`, about 12 MB) and
`omloader pull docker:IMAGE` shells out to it:

```
omloader pull docker:nginx:alpine --mirror auto --experimental-oci --out /mnt/images/omloader/images        # name defaults to nginx-alpine
omloader pull docker:jrei/systemd-debian:12 --mirror official --name debian-systemd --experimental-oci
```

`--mirror auto` probes the servers (`omloader source test dockerhub`) and tries them fastest first; a server that fails (HTTP 403/denied, as some
proxies do for blobs or whole namespaces) is skipped and the next one is used. `--mirror ID|official` starts with that server, then the others.
The archive is cached in `<cache>/oci/` (`--offline` imports from there without the network), then imported like `omloader import oci-archive`.
In the TUI, Enter on the `dockerhub` source in the Pull tab asks for the image reference and runs the same pull. Without `crane` (a dev machine) the command
says how to install it; `omloader source ref IMAGE` still prints the proxy-rewritten reference for skopeo/crane/podman. Checked 2026-11-24 from a CN-less
network: official and xuanyuan served every image; `1ms` answered manifests but blobs with 403; `daocloud` denied `jrei/*`.
skopeo copy docker://$(omloader source ref nginx:1 --mirror auto) oci-archive:nginx.tar:nginx
omloader import oci-archive nginx.tar --name nginx --out IMAGES_ROOT --experimental-oci
```
