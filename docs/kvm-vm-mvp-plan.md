# kvm-vm MVP 实施计划(基于代码核对)

状态:计划稿(第 2 版,已纳入用户决定),只读调研产物,未改仓库/未建分支/未动远程。
用户已定(2026-12-08):① kvm-vm 为一等类型,改写文档口径;② 自 `origin/main` 在独立 worktree `/tmp/opencode/wt-kvm` 建 `feature/kvm-vm`,只本地提交,本地手测通过前不 push;③ TPM 后置(MVP 无 Win11);④ 接受 GUI 栈进 add-on;⑤ **add-on 合并为单个 `kvm.sqfs`**;⑥ **USB 无端口表时默认转发全部设备(启动盘除外)**,其余按本计划建议。
设计依据:`/tmp/opencode/kvm-vm-design.md`(§1–§13)。本计划把设计落到具体文件、接口、泳道与测试。
代码阅读范围:`origin/main`(= `c8b7eba` Merge PR #9)的完整树(用 `git archive` 解到 `/tmp/opencode/src` 只读阅读),USB 测试脚本 `/tmp/opencode/usbtest-scripts/`。
⚠ = 仍未能在代码里确认、需要实测的点。

---

## 0. 先决发现(会改变前文假设的事实)

1. **分支基点必须是 `origin/main`,不是当前检出。** 本地检出在 `feature/ventoy-dual-boot`(0.4.0 前,**不含** PR #9 的 `internal/boot/sqraw.go`、backports 内核、bundle/F6 布局);本地 `main` 停在 0.3.1。`origin/main`=`c8b7eba`(0.5.0 + PR #9 `raw-squashfs`)。建议:先 `git fetch`,再 `git worktree add /tmp/opencode/wt-kvm -b feature/kvm-vm origin/main`(不动现有检出;本地另有一个未跟踪文件 `test/e2e-storefile-guests.sh`,留在原检出即可)。全程本地提交,测试通过前不 push。
2. **项目文档与 kvm-vm 直接冲突,必须改口径。** `docs/DEVELOPMENT.md` 写着「"VM" means the image format, not virtualisation … QEMU appears only in the tests」「Windows is intentionally out of scope」。kvm-vm 引入真虚拟化并支持 Windows → 需要同步改 README/INSTALL/DEVELOPMENT 的术语段(泳道 L7)。**这是产品方向变化,见开放问题 1。**
3. **`qemu-system-gui` 不是「SDL 比 GTK 轻」。** Debian trixie 里 `ui-sdl` 与 `ui-gtk` 同在 `qemu-system-gui`,其 Depends 同时含 `libgtk-3-0t64`、`libsdl2`、`libgbm1`、pipewire/jack/pulse(见 §2 尺寸测算)。前文 §13.7「默认 SDL 比 GTK 省 ~30 MB」**作废**:toolkit 只是运行期选项,包集合不变。
4. **`mesa-libgallium` 硬依赖 `libllvm19`(+`libz3`)**,单这两个就 ~150 MB 安装体积;宿主 base 里没有 libdrm/wayland/mesa(对本地 ISO 的 `dpkg status` 核对)。因此 **本地显示栈是 add-on 的体积大头**,与 QEMU 本体(~130 MB 安装)是两个量级,应拆层(§1)。
5. **tree.json 不需要改 schema**:节点文件按约定 `<node>.cow`(`snapshot/tree.go:270`),状态侧车用同名约定 `<node>.state/`(§3)。
6. **COW 参数**:dm 表为 `snapshot <origin> <cow> P 8`(`boot/guest.go:buildStackGrow`),即 **persistent、chunk=8 扇区=4 KiB**;`losetup -r -f --show base` 与 `losetup -f --show cow` **均未用 `--direct-io`**。(COW 头里存 chunk_size,`snapmgr/verify.go` 会读;内核对已有头以磁盘值为准,⚠ 以内核日志为准,仅影响新建 COW。)
7. **`verify`**:`BuildPlan` 在 `verify.base_checksum != "skip" && img.SHA256 != ""` 时**每次启动整文件 sha256**(`boot.go:verifySHA`),`sha256` 缺失 = 静默跳过。对 Windows 15–60 GB 的 base 每次启动/预览都全量哈希不可接受 → kvm-vm 需要「已校验戳」(§3)。
8. **启动交接**:TUI 选中 → 退出终端 → `tuiBoot` → `runBoot`(`cmd/omloader/tui.go:124`)。`tuiBoot` 先 `udevadm control --stop-exec-queue`;**kvm-vm 不能停 udev 队列**(devd 要 USB 事件,QEMU 要稳定设备节点);且 `ResBoot` 分支中 `rc==0` 即 `return 0` 退出 TUI(为 kexec/switch-root 设计),kvm-vm 退出后必须**回到 TUI 循环**。命令注册有现成模式:`m4Commands["store"] = ...`(`cmd/omloader/store.go:183`),新子命令可用 `init()` 注册,不必改 `main.go` 的 switch。
9. **载荷机制**(`build/payload-extra.sh`、`build/stage1-init:197-237`、`internal/payload`):载荷是 `omloader-payload.cpio.gz`(现 11.5 MB),由 GRUB 作为额外 initrd 追加,stage 1 `cp -af /omloader-payload/root/. /newroot/`(落在 tmpfs 上层 = **占 RAM**),Debian live 走 `zz-omloader` live-boot 钩子。已有「extra」目录(kexec/qemu-img 等工具,`cp_noclobber`)是同类先例,但只适合小文件。

---

## 1. 决策:KVM add-on 如何交付(**已定:单个 add-on**)

**采用:一个只读 squashfs `kvm.sqfs`(core+gui 合并),放数据分区 `omloader/addons/kvm.sqfs`;`omloader kvm addon attach` 一步 loop 挂载并以 overlayfs 叠加到 `/usr`;一个 `make kvm-addon`。不进 cpio 载荷,不进 mini ISO。** 日后拆层(core/gui/smb)是**非目标**,仅在体积反馈强烈时再评估。

| 方案 | 体积/内存影响 | mini | Debian live 13/testing | 结论 |
|---|---|---|---|---|
| A. 装进 mini ISO | ISO 299 MB → 约 +60%,所有用户付费 | ✓ | ✗ | ✗ |
| B. cpio 载荷(F6 追加 initrd) | stage 1 解包到 tmpfs = **占 RAM**(安装体积 ~465 MB);GRUB 读超大 initrd 慢 | ✓ | ✓ | ✗ |
| **C. 单个 squashfs add-on + 运行期 overlay 叠加 `/usr`** | **0 RAM**(按需读);盘上 **≈140–210 MB**(压缩,估计) | ✓(不改 stage 1/ISO) | ✓(同一机制) | **采用** |
| D. systemd-sysext | 同 C | ✓ | ✓ | 备选(对裸 squashfs 的支持 ⚠) |

**与代码事实相容**
- F6 与 `ventoy_grub.cfg` **不改**(只追加载荷);add-on 在 TUI 选 kvm-vm 时(或 `omloader kvm addon attach`)才挂,无启动期依赖。路径:`/mnt/images/omloader/addons/kvm.sqfs`(数据分区由 `omloader-mounts` 挂到 `/mnt/images`)。
- 复用 `boot.MountSquashBase`(`losetup -r -f --show` + `mount -t squashfs -o ro`)。
- overlay 栈深:mini 的根是 overlay(lower=`omloader.squashfs:live.squashfs`,tmpfs upper),Debian live-boot 亦 overlay;再叠 `mount -t overlay -o lowerdir=/usr:<mnt>/usr /usr` = 深度 2,在 `FILESYSTEM_MAX_STACK_DEPTH=2` 内(⚠ mini 与 Debian live 各实测一次;失败回退 sysext)。**base 文件优先**(左侧在上),冲突不破坏 base。
- 构建为 base 之上的差集:同一 `live` 镜像 `apt-get install` 全部包,取新增/变更包的 `dpkg -L` 文件集 → `mksquashfs -comp zstd`;与 ISO 同一 CI 任务/同一 Containerfile 基础层,保证 ABI 一致。add-on 内附 `usr/lib/omloader/kvm-addon.release`(`DEBIAN_VERSION`、构建时 `libc6` 版本);attach 时要求运行 base 的 `libc6` ≥ 构建值,否则明确报错。testing live 仅 best-effort。
- `/etc` 下少量配置(swtpm、alsa 等)在 add-on 顶层 `etc/`,attach 时 `cp -n`;attach 后 `ldconfig`、`udevadm control --reload`;`modules-load.d/omloader-kvm.conf` 放载荷 rootfs(不改 base)。
- 版本/重复:attach 幂等(已挂则 no-op),`detach` 反向卸载;`status` 打印大小、构建版本、兼容性。

**体积**(Debian trixie `main/binary-amd64/Packages.xz` 依赖闭包,扣除本地 ISO(0.3.1-dev,229 个包)已有包;压缩比参照该 ISO 实测 251/557=0.45,库文件按 0.30–0.45;**±10%,以 `make kvm-addon` 实际输出为准**):

| 内容 | 安装体积 |
|---|---|
| qemu-system-x86(62)+qemu-system-data(18)+ovmf(16)+swtpm+virtiofsd(3.7)+libcapstone/libnss3 等(原 core) | ≈129 MB |
| qemu-system-gui(GTK3+SDL2+音频模块)、qemu-system-modules-opengl、cage(+xwayland)、mesa-libgallium(40)+**libllvm19(123)**+libz3(26)、gtk3 公共数据+adwaita(原 gui) | ≈335 MB(LLVM 为大头) |
| **合并 `kvm.sqfs`** | **≈465 MB 安装 → ≈140–210 MB 压缩** |
| 后续才可能加:samba(+38 MB) | 不在本 add-on |
| 可选 SPICE 服务端(`qemu-system-modules-spice` 模块 + `libspice-server1` 运行库;无 GTK viewer) | ≈ +4–5 MB 压缩 |

---

## 2. MVP 范围(IN / OUT)

目标:**kvm-vm 类型 + QEMU 启动器 + `omloader-devd` 动态 USB(固定物理端口)+ `local`(cage+SDL)显示 + `debug_vnc`**,小而能发布;里程碑(同一个 `kvm.sqfs`):**M1 无头可测**(`debug_vnc`+devd+快照,TCG/KVM 皆可测)→ **M2 本地显示**(cage+SDL)。

| 项 | MVP | 说明 |
|---|---|---|
| `type: kvm-vm`、`image.yaml: kvm:`、`boot.yaml: kvm:` | **IN** | profile:`linux`/`windows`/`bsd`/`legacy`/`custom`;macOS **OUT** |
| base 格式 `raw` 与 `raw-squashfs` | **IN** | 复用 PR #9 的 `sqraw.go`;`import kvm-vm`(转换+可选 `--compress`+复制 `--nvram`) |
| 固件 UEFI(OVMF)/BIOS(SeaBIOS);**NVRAM 每节点** | **IN** | VARS 位于 `<node>.state/`,QEMU 直接读写 |
| TPM(swtpm) | **OUT**(字段保留,校验时报「未实现」) | swtpm 包随单个 add-on 带上(+1 MB),实现留到 MVP 之后;**Windows 11 因此 MVP 不可用,Win10/Linux 可用**(已确认接受) |
| 磁盘:dm-snapshot 设备给 QEMU,virtio-blk/nvme/sata/ide,`cache=none` | **IN** | COW loop 尝试 `--direct-io=on`,失败静默回退;chunk 暂不改 |
| 快照 create/revert/delete(叶子)/flatten/export(离线) | **IN** | 状态侧车随节点(§3) |
| 资源 `plan()`:vCPU=线程−reserve、内存公式、拓扑 host、governor performance(退出还原) | **IN** | 纯函数;大页/pinning/IRQ steer/NUMA/cpuset **OUT**(字段保留,设置则报未实现) |
| 网络 `user`(slirp)+`hostfwd` | **IN** | nat/bridge/vhost/NIC 直通 **OUT** |
| 显示 `local`(cage+SDL,GTK 作 toolkit 选项)、`debug_vnc`、无头 | **IN** | `vfio` **OUT**(需真机);virgl/venus 3D、多显示器 **OUT**;窗口输入默认 `window`+usb-tablet |
| evdev 键鼠抓取(`input-linux`,复合设备每 event 节点一个对象) | **IN** | 方式 B(i),已实测 |
| **omloader-devd:固定物理端口表 + udev(netlink)监听 + QMP `usb-host,hostbus=,hostport=` 占位 + sysfs `peer` 配对 + 默认策略/永久排除 + 例外清单** | **IN** | 以 `omloader devd` 子命令提供(同一静态二进制),非独立二进制 |
| `Assign VM ports` TUI 页(live 端口状态、命名、保存到 boot.yaml 按机器标识) | **IN(最小版,非必需)** | 无映射时 `ports.policy: all`(§4.3):转发全部 USB 设备(启动盘/hub/存储所在设备除外);HID 默认不走 `usb-host`(§4.3);xHCI 默认 `p2=15,p3=15` |
| 宿主盘共享 | **仅 virtiofs「共享文件夹」`<data>/omloader/share/`**,默认关 | 单目录、无磁盘发现/挂载逻辑;Windows 需 viofs+WinFsp(用户自备)→ 实际面向 Linux 客户机。磁盘发现/挂载共享、SMB **OUT** |
| 退出动作 `poweroff/reboot/tui`、电源键→ACPI、宿主热键 force_stop(devd 被动读 evdev) | **IN** | |
| `omloader kvm doctor`、`boot --dry-run` 打印 plan+QEMU 命令行(TUI `BootPreview` 复用) | **IN** | |
| add-on 构建/发布/`kvm addon attach` | **IN** | §1 |
| toram | **OUT** | 大 base 事实上不可行,仅 firmware 小文件无意义 |
| 管理面板(Web)、SPICE usbredir、`hot_xhci`、hub 子端口绑定、qcow2/dm-thin COW | **OUT** | |

---

## 3. 代码核对:前文 ⚠ 项的结论

| 项 | 结论(依据) |
|---|---|
| tree.json 是否能承载 NVRAM/TPM 状态 | **不改 tree.json、不改 Version。** 约定侧车目录 `<snaproot>/<image>/<node>.state/{OVMF_VARS.fd,tpm/}`,与 `<node>.cow` 同级(`Node.File` 去掉 `.cow` 再加 `.state`)。语义:**节点的状态 = 该节点存活期内 QEMU 直接读写的文件**,不另做写回。启动目标节点 T 时:`T.state` 不存在 → 从最近祖先节点的 `.state` 复制(无祖先 → `images/<name>/firmware/OVMF_VARS.base.fd` → 否则 add-on 的 `OVMF_VARS_4M.fd`)。冻结节点不会被直接启动(启动快照=建临时子节点,先复制再用),所以冻结状态天然不变。需要改的点:`snapmgr/store.go` 的 `RemoveLayer`(L158)、`removeLayerID`(L264)、`CreateLayer`(可选预种子)、`Usage`;`boot/dm_ops.go` 的 `FlattenDM`/`ExportDM`(拷贝目标节点解析后的状态);`snapmgr.Verify` 忽略 `.state`。 |
| image.schema.json 按类型分支 | 用 `allOf` + `if(type const)/then`(`schema/image.schema.json`,现有 `lxd-vm` 与 `lxd-container|oci` 两块)。新增:`properties.type.enum` 加 `kvm-vm`;`format` 枚举已含 `raw-squashfs`;新增第三块 `if kvm-vm → format ∈ {raw,raw-squashfs}, snapshots.mode const dm-snapshot`;根级 `additionalProperties:false` ⇒ **必须新增 `kvm` 属性**(image 与 `omloader.schema.json` 各一份)。Go 侧 `dec.KnownFields(true)`(`config/load.go:44,107`)⇒ `Image.KVM`、`Config.KVM` 结构体必须加,否则 image.yaml 含 `kvm:` 会解析失败。`validate.go:196` 的 `enum("image.type", …)` 与 `L203` 的 switch 加 `kvm-vm`。`configs/defaults.yaml` 新增 `kvm:` 默认块。 |
| remember_last 格式 | 纯文本 `<data>/omloader/last-boot`,第 1 行 image,第 2 行 snapshot(`cmd/omloader/tui_oneshot.go`);仅 TUI 写入。kvm-vm 无需改动。 |
| dm loop 的 direct-io | **未使用。** 新增 `boot.AssembleStack(... opts StackOptions{DirectIO bool})`:对 COW 与 base 的 `losetup` 追加 `--direct-io=on`,**失败(EINVAL,如 FUSE/ntfs-3g 或不支持 O_DIRECT 的 fs)则无 direct-io 重试**;只对 kvm-vm 启用(不改 lxd-vm 行为)。⚠ 需在 ext4、exFAT 各实测一次。 |
| COW chunk size | 现 4 KiB(`P 8`)。MVP 不改;`kvm.disk.cow_chunk` 作为后续项(只对新建 COW 生效)。 |
| `verify` 缺 sha256 | `BuildPlan`:缺失 = 静默跳过;存在 = 每次全量哈希。kvm-vm:新增**校验戳** `<snaproot>/<image>/base.verified`(size+mtime+sha),命中则跳过;`import kvm-vm` 写入 sha256(对 `.sqfs` 文件,与 lxd-vm 一致);手工复制未写 sha256 则跳过并在 `kvm doctor` 警告。 |
| 载荷如何构建/交付 | 见 §0.9、§1:`make payload` → `omloader payload --src build/payload/rootfs --add out/payload-extra` → `out/omloader-payload.cpio.gz`;bundle(`build/mk-bundle.sh`)是 Ventoy 数据分区根。add-on **不进载荷**,作为独立 release 资产放 `omloader/addons/`。 |
| 加载器如何装配 | stage 1:busybox initramfs → loop 挂 `live.squashfs`+`omloader.squashfs` → overlay(tmpfs upper) → 应用载荷 → `switch_root`(systemd)。Debian live:live-boot overlay + `zz-omloader` 钩子。 |
| mini 能否直接含 KVM 包 | 能(改 `build/Containerfile` 即可),**但不推荐**(§1 方案 A)。 |
| QEMU `hostport` 语义 | 已在 QEMU master `host-libusb.c` 与用户实测双重确认:**精确字符串匹配**、auto-connect 2 s 轮询、`errcount≥3` 放弃、跳过 hub 类设备。 |
| `peer` 配对 | 内核 `drivers/usb/core/port.c` `link_peers()` 确认存在 `peer` 符号链接与 `location` 属性(按固件 ACPI `_PLD` 匹配);无 `_PLD` 的机器 ⚠ 无 peer → 回退启发式并提示。 |
| QEMU xHCI 端口上限 | `p2`/`p3` 默认 4,超上限被钳制(`hcd-xhci.c`);常量值 ⚠ 以 `-device qemu-xhci,help` 实测。 |
| KVM 内核模块 | Debian 内核(含 backports 7.3)带 `kvm`/`kvm_intel`/`kvm_amd`;CPU modalias 自动加载,载荷里补 `modules-load.d`。 |

---

## 4. 文件级改动清单、接口与泳道

### 4.0 共享契约(L0 先冻结,各泳道只实现自己那侧)
- `internal/kvm/contract.go`(L0 创建,之后只读):
  - `type Spec struct{ Image config.Image; Host config.KVMHost; Layers []boot.Layer; Base string; ... }`(启动器输入)
  - `type Plan struct{ VCPUs, Sockets, Cores, Threads int; MemMiB int; Governor string; Notes []string }`、`func MakePlan(d Detected, c ResourceCfg) Plan`(纯函数,签名冻结)
  - `type XHCI struct{ ID string; P2, P3 int }`;QMP 套接字约定 `/run/omloader/kvm/<name>/qmp.sock`。
  - **devd 配置文件** `/run/omloader/kvm/<name>/devd.json`(L2 写、L3 读;类型在 `internal/kvm/devdcfg`,带 JSON 往返测试):
    ```json
    { "qmp": "/run/omloader/kvm/<name>/qmp.sock",
      "xhci": {"id":"omxhci","p2":15,"p3":15},
      "ports": {"policy":"all|table",
                "table":[{"name":"front-1","hostports":["1-6.1","2-8.1"],"guest_slot":1,"optout":false}]},
      "hid": {"mode":"window|evdev|usb-host"},
      "exclude": {"boot_devs":["sdb"],"store_devs":["nvme0n1p3"],"evdev_keep":[]},
      "exceptions":[{"match":{"vid":"046d","pid":"c52b"},"action":"host|vm"}],
      "hotkeys":{"force_stop":"ctrl+alt+shift+f12"} }
    ```
- **新增字段 `ports.policy: all|table`**(image.yaml `kvm.devices.usb.ports.policy` 与 boot.yaml 同名;L1 定义):`table` = 仅转发端口表(§设计 12.A);`all` = 无端口表时的默认,见 §4.3。**解析规则**:boot.yaml 里有当前机器的端口表条目 ⇒ 视为 `table`(显式配置覆盖);否则取 `policy`(默认 `all`)。
- 子命令注册:L0 提供 `cmd/omloader/kvm.go`/`devd.go` 空壳,经 `m4Commands["kvm"]`、`m4Commands["devd"]` 的 `init()` 注册(沿用 `store.go:183`)。`runBoot` 内 `res.Image.Type == "kvm-vm"` 分派一行(L0):`return kvm.RunBoot(...)`。

### 4.1 泳道、写入范围与验收(互不重叠)

| 泳道 | 内容 | 写入范围(独占) | 验收(完成即满足) |
|---|---|---|---|
| **L0 准备** | `/tmp/opencode/wt-kvm` worktree + 分支 `feature/kvm-vm`(自 `origin/main`,先 `git fetch`);契约包/空壳/分派钩子 | `internal/kvm/contract.go`、`internal/kvm/devdcfg/`、`cmd/omloader/{kvm,devd}.go`(空壳)、`main.go` 分派 3 行 | `go build ./...`、`go vet`、`go test ./...` 全绿;`omloader kvm`/`devd` 空壳可调用;devd.json 往返测试通过 |
| **L1 配置/schema/导入** | `KVMImage`/`KVMHost` 类型与校验、`defaults.yaml: kvm:`、两份 schema、`import kvm-vm`(含 `--compress`、`--nvram`)、`ports.policy`、`hid.mode` 字段 | `internal/config/{kvm_types.go(新),validate.go,load.go(必要处)}`、`configs/defaults.yaml`、`schema/*.json`、`test/validate-schemas.py`、`internal/imgimport/{import.go,kvm.go}`、`cmd/omloader/import_kvm.go` | 含 `kvm:` 的 image.yaml 严格解析与校验通过/拒绝(未实现项 vfio/tpm/hugepages/pinning 给出明确错误);schema 校验脚本通过;`import kvm-vm` 单测(fake Runner)覆盖 raw 与 raw-squashfs |
| **L3 devd** | 见 §4.3 全部:sysfs 拓扑+`peer`、netlink uevent、占位 `usb-host`、策略 all/table、HID 分流、永久排除、hub 子口动态占位、预算与优先级、evdev、被动热键、`omloader devd`(+`devd learn`) | `internal/kvm/devd/*`、`cmd/omloader/devd.go` | 假 sysfs/假 QMP 的单测全绿;**spike 验收**:SS 路径占位设备以 SuperSpeed 连接(§4.3 ⚠);外层 QEMU 模拟设备热插拔 e2e 子集通过 |
| **L5 打包/add-on** | 单个 `kvm.sqfs`:Containerfile 目标 `kvm`、`build/mk-kvm-addon.sh`、`make kvm-addon`、`omloader kvm addon attach/detach/status`(`internal/kvm/addon.go`)、载荷 `modules-load.d`、bundle README、发布资产 | `build/{Containerfile(新目标),mk-kvm-addon.sh,payload/rootfs/etc/modules-load.d/omloader-kvm.conf,mk-bundle.sh(README 行)}`、`Makefile`(`kvm-addon`)、`internal/kvm/addon.go`、`.github/workflows/release.yml` | `make kvm-addon` 产出 `out/omloader-kvm-<ver>.sqfs` 并打印实测大小(记录进文档);mini 上 attach 后 `qemu-system-x86_64 --version`、`ldd` 无缺库;Debian live 13 同样通过;libc6 版本校验有单测 |
| **L2 启动器+快照侧车** | preflight、`MakePlan`、命令行构建(纯函数+golden)、QMP 客户端、`boot.AssembleStack`(direct-io)、state 侧车、校验戳、virtiofs 共享文件夹、退出/还原、`kvm doctor`、`boot --dry-run`、devd 子进程生命周期 | `internal/kvm/{preflight,plan,cmdline,qmp,launch,restore,share}.go`、`internal/kvm/testdata/`、`internal/boot/{boot.go,dm_ops.go,guest.go}`(仅 kvm-vm 接受/导出)、`internal/snapmgr/{store.go,state.go}`、`cmd/omloader/kvm.go`(run/doctor) | 命令行 golden 全绿;state 侧车在 create/revert/delete/ephemeral GC/flatten/export 下行为测试通过;`boot --dry-run` 输出 plan 与 QEMU 命令行;启动器在假 Runner 下完整走通并正确清理 |
| **L4 TUI** | `kvm-vm` 类型标签;启动前预检/plan 面板(复用 `BootPreview`);`Assign VM ports` 页(**可选**,非必需);`tuiBoot` 对 kvm-vm 不停 udev 队列;`ResBoot` 后回到 TUI | `internal/tui/*`、`cmd/omloader/{tui.go,tui_oneshot.go}` | 模型测试(含 fake service)通过;e2e-tui 风格驱动:选择 kvm-vm → 预览 → 启动 → 退出回到 TUI |
| **L6 e2e** | 最小客户机、`test/e2e-kvm.sh`(外层 QEMU 模拟 USB 设备)、harness 变量 | `test/{make-kvm-guest.sh,e2e-kvm.sh,run-kvm.sh(仅新增变量),make-disk.sh(ADDONS=)}`、`Makefile` 的 `e2e-kvm` | §5.2 全部断言通过(TCG 路径必过;KVM 路径在有嵌套时通过) |
| **L7 文档** | 用户向镜像格式标准+制作指南、`docs/kvm-vm.md`、README/INSTALL/DEVELOPMENT 口径改写(kvm-vm 为一等类型;不再声明「VM 只是格式、Windows 不做」)、ventoy.md add-on 小节 | `docs/*`、`README*.md` | 文档与实现一致(§3 的路径/字段/命令);无与新定位冲突的旧表述 |

### 最终排期(依赖顺序)
**L0 → (L1 ∥ L3 ∥ L5) → L2 → L4 → L6 → L7**。L2 可在 L1 类型冻结后以契约桩提前起步;L4 依赖 L2 的 plan/预检结构与 L3 的 `devd learn` 输出;L6 在 L2+L3+L5 合并后;L7 最后。每个泳道合入必须 `gofmt`/`go vet`/`go test ./...` 全绿。

### 4.2 关键接口摘要
- **L2 → L3**:启动器按 `devd.json` 创建 `-device qemu-xhci,id=omxhci,p2=15,p3=15`(**默认提到 15/15,见 §4.3**)与 `-qmp unix:…,server,nowait`,启动 `omloader devd --config <devd.json>`,QEMU 退出时 SIGTERM devd。
- **L3 → L4**:`omloader devd status --json`(端口状态:`Name/HostPorts/State(empty|connected|excluded|optout|overflow)/Product/Speed/GuestSlot/Via(usb-host|evdev|window)`)与 `omloader devd learn`(JSON 行:检测到的 USB2/USB3 路径对);TUI 通过子命令调用,不链接 devd 内部。
- **L2 内部**:`boot.AssembleStack(r, base, sectors, total, layers, StackOptions{DirectIO}) (final, cleanup, err)`;`snapmgr.StateDir`、`snapmgr.SeedState`。

### 4.3 USB 默认策略:`ports.policy: all`(用户已定)
**规则**:没有端口表时,**转发所有 USB 设备(启动盘除外),开机时已插入的与之后插入的都转发。**
- **永久排除**(硬规则,覆盖 all):① omloader **启动盘**所在端口(及其 hub 子树;由 `/mnt/images`、ISO 所在设备、`omloader.data=` 的块设备沿 sysfs 追溯到 USB 路径);② 所有 hub 与 root hub 本身(`usb-host` 本就不转发 hub,精确匹配);③ **挂载了 omloader 存储的设备**(持有 `images/`、`store.img`、OMLOADER 分区、cache 的块设备所在 USB 路径;宿主上任何设备只要有本模块不应卸载的挂载则排除);④ 其余宿主已挂载的 U 盘/磁盘:**默认也排除并提示**(避免脏卸载;用户可用 `exceptions: {action: vm}` 或端口表放行)。
- **实现:为每个物理端口路径创建 `usb-host,hostbus=,hostport=` 占位**,HS 与 SS 成对(经 `peer`;无 `peer` 时回退同控制器同端口号并标注不确定),**跳过启动盘所在端口**。开机时先枚举 sysfs `usbN-portM`(含已存在 hub 的下游口 `N-M.K`)创建占位;**之后新出现的 hub 其下游口由 devd 在 uevent 时动态补占位**(hub 本身仍留宿主,其子口设备才被转发)。
- **预算**:已核对 QEMU `include/hw/usb/xhci.h`:**`XHCI_MAXPORTS_2=15`、`XHCI_MAXPORTS_3=15`、`XHCI_MAXSLOTS=64`**。故 **默认 `p2=15,p3=15`**(此前 8/6 废止;代价仅更大的 MMIO,无可见副作用;macOS/legacy profile 如遇兼容问题可调小 ⚠)。每个配对物理口占 1 个 USB2 + 1 个 USB3 客户机根口;宿主物理口数(含 hub 子口)超出预算时:**优先给「当前有设备」的口创建占位**(开机枚举序),其余口标记 `overflow`;之后插入落在 overflow 口的设备时**按需动态占用空闲客户机根口**(LRU,拔出后去抖 3 s 回收),预算真耗尽才拒绝并记录。
- **⚠ 待 spike(L3 第一个任务)**:`usb-host` 占位在客户机上占哪个根口?SS 路径的占位必须落在 **USB3 根口**,否则 QEMU 会因速度不兼容降速/拒绝。需实测 `port=` 的编号方式(USB2/USB3 在 `omxhci` 总线上的 uport 序号;可用 `qom-list`/`info usb` 或逐个尝试),必要时显式 `port=<n>`。验收:USB3 设备经 SS 占位在客户机 `lsusb -t` 显示 5000M。用户之前的实测(HS 路径、`hostbus=1,hostport=6.1`、未指定 `port=`)已通过。
- **HID(键盘/鼠标/复合 HID 接收器)——诚实说明与默认**:严格「全部转发」意味着**你正在用的宿主键盘鼠标也被转发**:VM 运行期间宿主(TUI/getty)失去它们,且 devd 的宿主热键**读不到**该设备(`usb-host` 独占设备);救援只剩 ① 电源键(ACPI,非 USB 设备,不受影响;短按=客户机关机,长按=硬关机)② 另一把没被转发的键盘 ③ 经网络。若 `vfio` 显示(宿主无屏),就更危险。因此**默认 HID 不走 `usb-host`**,由 `devices.input.hid` 决定:
  | 显示 | `hid: auto` 的默认 | 理由 |
  |---|---|---|
  | `local`(cage+窗口) | **`window`**:HID 由宿主 cage/libinput 读取,经 QEMU 窗口送入客户机(鼠标用 usb-tablet 绝对坐标) | 不丢键鼠、无需抓取/释放;devd 被动热键(force_stop)仍可用;等效于「客户机可用全部输入」 |
  | `vfio` / 无头 | **`evdev`**:`input-linux` 抓取(复合设备每个 event 节点一个对象,`grab_all`;**Ctrl_L+Ctrl_R 切换**,切回宿主后 devd 热键可用) | 无窗口时的唯一输入路径;随时可切回宿主 |
  | 显式 | `usb-host`:真实设备整体转发(游戏键盘宏/LED/厂商软件) | 用户明确要求时才用,并在 TUI/`doctor` 警告「宿主将失去该设备」 |
  「纯 HID 设备」判定:设备所有接口 `bInterfaceClass==03`;**含非 HID 接口的复合设备(如带读卡器的键盘、带存储的 dongle)按 `usb-host` 整体转发**。`hid: usb-host` 或端口表/例外 `action: vm` 可覆盖。此默认**偏离「全部转发」的字面含义**,请确认(见 §6.2)。
- **显式端口表仍覆盖**(`policy` 解析规则见 §4.0);`Assign VM ports` 向导保留但**不再必需**。
- 其它:`optout` 的口不创建占位;启动期间消失的设备由 QEMU 2 秒轮询容错;设备已被宿主驱动绑定时 `usb-host` 自动 detach,卸下后恢复(已实测 usbhid)。

---

## 5. 测试策略

### 5.1 单元测试(随各泳道,`go test ./...` 本地即可,无需 root/远程)
- `kvm.MakePlan`:表驱动 + `testdata/` 假 sysfs/`/proc/cpuinfo`/`meminfo`(4C8T、8C16T Intel P/E 仅 P 核计数、双 CCD、低内存 8 GiB)。
- `cmdline`:golden(`testdata/*.cmdline`):profile × firmware × bus × display(local/debug_vnc/none)× xhci × share。
- 端口表/USB:假 sysfs 构造器(`usbN-portM/peer`、`location`、嵌套 hub)→ 路径配对、默认策略、永久排除(启动盘追溯)、slot 分配稳定性、机器标识匹配;uevent 解析;QMP 客户端对假服务器(`net.Pipe`)。
- 规则/去抖:`remove→add` <3 s 同口事件;hub 出现告警。
- state 侧车:`snapmgr` 测试沿用 `store_test.go` 风格,覆盖 create/revert/delete/ephemeral GC/flatten/export 对 `.state` 的复制与清理。
- config/schema:`config_test.go` 风格 + `test/validate-schemas.py`;`import kvm-vm` 用现有 fake `Runner`(同 `vm_test.go`)。
- TUI:`fake_test.go` 增 kvm-vm 行与端口页的模型测试。

### 5.2 一个远程 QEMU/KVM e2e(2.19 主机,`test/e2e-kvm.sh`,沿用 `run-kvm.sh`/串口标记/`OMLOADER_*`)
- **架构**:外层 QEMU(`run-kvm.sh`,`-cpu host`,UEFI)启动 `omloader.iso`+载荷;数据盘(`make-disk.sh` 扩展 `ADDONS=`)含 `omloader/addons/kvm.sqfs`、`omloader/images/kvmtiny/{image.yaml,base.raw}`;`omloader.image=kvmtiny` 自动启动 → `omloader boot` → kvm 启动器 → **内层 QEMU**。
- **最小客户机**:不依赖发行版镜像。`test/make-kvm-guest.sh` 用 ISO 里的 `/boot/vmlinuz` + 自制 busybox initramfs(init 周期性打印 `/sys/bus/usb/devices` 变化、读 `/dev/vda` 写入标记、打印 `OMLOADER_KVMGUEST_*` 后 poweroff);`base.raw` 为 64 MB 小盘(GPT+ESP)。测试专用 `kvm.debug.{kernel,initrd,append}`(直接内核引导,绕过固件;另有一条 OVMF 路径用例可后补)。内层 `-serial` 重定向到外层串口,标记行直接出现在 harness 的日志里。
- **嵌套虚拟化**:2.19 为物理机、有 `/dev/kvm`,但**外层 guest 里是否有 `vmx`/`svm` 取决于宿主 `kvm_intel|kvm_amd nested`**(⚠ 当前无法检查,e2e 开头打印并记录;`run-kvm.sh` 已是 `-cpu host`)。**接受 TCG 回退**:`kvm.debug.accel: tcg`(`-accel tcg -cpu max`),微型客户机内核启动数十秒级,足够验证流程;有嵌套时跑 KVM 变体并断言 `accel=kvm`。
- **断言(串口标记)**:① 启动器预检与 `plan` 输出;② 内层客户机 `OMLOADER_KVMGUEST_OK` 且 `/dev/vda` 容量=base;③ 客户机写入后 `dmsetup status`/COW 文件非空而 `base.raw` 校验和不变;④ `debug_vnc`:QMP `screendump` 得到非空 PPM(`OMLOADER_KVM_SCREENDUMP bytes=N`),VNC 端口在回环监听、`display-update` 开关(⚠)可用;⑤ **USB 占位**:外层 QEMU 带 `qemu-xhci`+`usb-kbd`/`usb-storage` 等模拟设备,通过外层 QMP `device_add/device_del` 热插拔;内层 devd 经 `hostport` 占位转发,客户机标记 `USB_ADD/USB_DEL`,拔插同口复现;`peer` 在外层模拟设备下通常无 `_PLD`,走回退(peer 分支靠 fixture 单测);hub 下设备不转发的限制用外层 `usb-hub` 验证;⑥ 退出:客户机 poweroff → 启动器还原(dm、loop、governor)→ `exit.action=poweroff` 外层关机/`tui` 回到 TUI(`e2e-tui` 风格驱动 `tui-drive.py`);⑦ 快照:create/revert 后 `.state/OVMF_VARS.fd` 随节点(用 BIOS/UEFI 变量标记可由 OVMF 路径用例后补,MVP 先断言文件复制/清理)。
- **cage/SDL(M2)**:外层 `VGA=virtio`(已支持),内层跑 cage(`WLR_RENDERER=pixman` 软渲染)+SDL,用 `screendump` 断言出画;作为独立可选步骤(同一个 `kvm.sqfs`,耗时长)。
- **USB policy all 的断言**(外层模拟 6–8 个端口含 `qemu-xhci`+`usb-hub`+多设备):开机已插设备全部出现在客户机、之后插入的出现、启动盘(外层 `usb-storage` 作启动数据盘的 case)**不被转发**、hub 本身不转发而其下游设备被转发(动态子口占位)、预算溢出(造 >15 个端口)时优先级=有设备的口并出现 `overflow` 状态、HID 默认不走 `usb-host`(纯 HID 设备在 `local` 下标记 `Via=window`,复合设备走 `usb-host`)。
- 纳入 `test/run-suites.sh` 为可选套件 `kvm`,**不进 `e2e-full` 默认集合**。

### 5.3 只能真机测(暂不做,按你的决定)
vfio 显示/复位;真实主板 `peer/_PLD` 质量与 USB3 双路径;真实设备(复合、手机、摄像头/等时)兼容性与供电;真实显示器 EDID/分辨率跟随与 3D;窗口模式输入抓取/快捷键抑制在 cage 下的行为(⚠ SDL vs GTK);Windows/macOS 客户机整机验证(许可/镜像由用户提供);性能与热管理。

---

## 6. 风险、开放问题与工作量

### 6.1 主要风险
1. add-on 叠加 `/usr` 的 overlay 栈深/兼容性(mini 与 Debian live 各一次实测)——兜底:sysext 或 bind+`LD_LIBRARY_PATH` 包装。
2. 单个 add-on 体积(≈140–210 MB,已接受)与 cage+SDL 在真实 GPU(i915/amdgpu)上的行为;**项目文档已记载 AMD iGPU 在 kexec 后无法重初始化**(`docs/ventoy.md` Display 节),kvm-vm 因不 kexec 反而更容易,但需真机验证。
3. virtiofsd 在最小环境的 sandbox(`namespace`→回退 `chroot`/`none`)。
4. 每次启动全量哈希(已用校验戳缓解)。
5. direct-io 在 exFAT/ntfs-3g 上不可用(已有回退)。

### 6.2 已定与仍需确认
**已定**:① kvm-vm 一等类型,改写文档口径;② 自 `origin/main` 的独立 worktree `/tmp/opencode/wt-kvm`,本地提交不推送;③ TPM 后置(MVP 无 Win11);④ 接受 GUI 栈;⑤ 单个 `kvm.sqfs`;⑥ 无端口表默认转发全部 USB(启动盘除外)。
**仍需你确认(1 项,不阻塞开工)**:
1. **HID 默认**:严格「全部转发」会让正在使用的宿主键鼠被 `usb-host` 转走(宿主失去输入,devd 热键读不到,只剩电源键)。我的默认是:纯 HID 设备 `local` 下走窗口输入(`window`)、`vfio`/无头走 `evdev` 抓取(Ctrl_L+Ctrl_R 切回),复合 HID 与其它设备仍 `usb-host`;可用 `devices.input.hid: usb-host` 恢复字面「全转发」。是否同意此默认?

### 6.3 工作量估计(AI 辅助,单泳道净时间;并行后关键路径约 8–10 个工作日)
| 泳道 | 估计 |
|---|---|
| L0 | 0.5 天 |
| L1 配置/schema/导入 | 1–1.5 天 |
| L2 启动器+侧车+dm+共享文件夹 | 4–5 天(最大块:命令行构建与 golden、QMP、退出还原、state、校验戳) |
| L3 devd | 4–5 天(netlink/sysfs/peer/QMP/evdev;`all` 策略、hub 子口动态占位、预算优先级、HID 分流、spike + 测试) |
| L4 TUI | 2 天 |
| L5 打包/add-on | 2 天(单个 add-on 构建 + overlay 实测;CI 资产) |
| L6 e2e | 2–3 天(最小客户机、harness、嵌套/TCG 两路) |
| L7 文档 | 1–1.5 天 |
| 合计人日(串行) | ≈16–21;并行关键路径 ≈9–10 |

### 6.4 流程约束
- 全部本地提交于 `feature/kvm-vm`;**不推送**,等你本地手动测试通过。
- 每个泳道只写自己的范围(§4.1),跨范围需求通过契约(§4.0)提 issue 给 L0 统一改。
- 合并顺序即依赖顺序;每合入一泳道必须 `gofmt`/`go vet`/`go test ./...` 全绿。
