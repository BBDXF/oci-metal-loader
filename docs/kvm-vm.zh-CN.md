# kvm-vm — 用 omloader 运行真实虚拟机

kvm-vm 把 omloader 变成一个极简的 **KVM/QEMU 宿主**:它不只是(像以往那样)拼装 LXD/OCI 镜像文件、
通过 `kexec`/`switch-root` 把真机硬件交给镜像内内核,而是在同一台机器上以 KVM 虚拟出一台真实的
Linux / Windows / BSD 客户机。客户机磁盘镜像由你提供,omloader 负责管理资源、显示、USB 转发、
宿主文件夹共享与离线快照。

- 类型:`image.yaml` 里的 `type: kvm-vm`(一等镜像类型,TUI 中以 `[VM]` 标出)。
- 宿主默认:`configs/defaults.yaml` / 你的 `boot.yaml` 里的 `kvm:` 段;每个 `image.yaml` 的 `kvm:`
  块逐字段覆盖宿主默认。
- 英文版:[kvm-vm.md](kvm-vm.md)。开发者/契约说明:[kvm-vm-dev.md](kvm-vm-dev.md)。

> 已定的范围取舍:**没有 macOS** 档案,**没有 OpenGL/Mesa/GTK** 本地显示栈。本地控制台是
> `cage` + pixman + QEMU `-display sdl,gl=off`(软件渲染)。GPU 直通(`display.mode: vfio`)与
> TPM **尚未实现**。

## 什么时候该用 kvm-vm

kvm-vm 的价值在于:客户机**不是加载器能 kexec 的 Linux 内核**,或者你需要 VM 层本身:

- **Windows** —— Edge browser VM、Server eval VHD/VHDX,或自己安装的 Windows。原版镜像不带
  virtio 驱动:设 `disk.bus: sata` 与 `net.model: e1000e`;Win11 全新安装还要 vTPM(后续——
  现成的 Edge VM 不需要)。
- **BSD 等其他非 Linux 内核**(`bsd` 档案)。
- **legacy/BIOS 磁盘** —— MBR、无 ESP:`legacy` 档案(kexec 镜像类型需要 UEFI+GPT)。
- **自己制作或转换的磁盘** —— 任意整盘 raw/qcow2/vmdk/vdi/vhd(x)。
- **VM 层本身**:USB 转发(devd)、安全启动、宿主文件夹共享(virtiofs)、每 VM 一棵快照树、
  `--ephemeral`/`--ro` 试启动。

目录里已发布的 Linux 客户机**不需要** kvm-vm:走 lxd-vm 路线(`omloader images list --type vm`;
`omloader pull lxc:ubuntu/noble --source ubuntu-releases --vm`)——原生 kexec 启动,无扩展包、
无 VM 开销。经验法则:Linux 服务用 **container**,完整 Linux 系统用 **lxd-vm**,其余用
**kvm-vm**;三者对比见 README「最佳实践」。

## 档案 profile

镜像声明一个 `profile`,它选定一组硬件预设(firmware、machine、CPU 型号、磁盘总线、网卡、VGA)。
凡是你没显式设置的字段都回落到该档案预设。

| profile  | firmware | machine | cpu    | 磁盘总线 | 网卡       | vga | hyperv |
|----------|----------|---------|--------|----------|------------|-----|--------|
| `linux`  | uefi     | q35     | host   | virtio   | virtio-net | std | off    |
| `windows`| uefi     | q35     | host   | virtio   | virtio-net | std | **on** |
| `bsd`    | uefi     | q35     | host   | virtio   | virtio-net | std | off    |
| `legacy` | bios     | pc      | qemu64 | ide      | e1000      | std | off    |
| `custom` | = linux 预设;按需覆盖要改的部分 | | | | | |

每张镜像还可设(默认来自档案预设,除非另列):`firmware: uefi|bios`、`machine: q35|pc`、
`cpu.model`、`disk.bus: virtio|virtio-scsi|nvme|sata|ide`、
`net.model: virtio-net|e1000e|e1000|e1000-82545em|rtl8139`、`display.local.vga: virtio|std|qxl`、
`secure_boot`(仅 uefi)、`boot_order: disk|cdrom|net`、`net.mode: user|none`(MVP 拒绝 nat/bridge)、
`memory`(`auto` 或如 `8G`)、`cpu.hyperv: auto|on|off`、`qemu_args`(原样追加到 QEMU 命令行的逃生口)。

MVP 中**未实现**(设置了校验会报错):`display.mode: vfio`、TPM(`tpm: tpm2|tpm1.2`)、`hugepages: true`。

## 制作基础镜像,再导入

kvm-vm **不会**替你下载或构建客户机。你自己用虚拟机工具(QEMU/VirtualBox/Ventoy 安装器等)做好
客户机磁盘,导出成 raw 磁盘,再导入:

    omloader import kvm-vm DISK.raw --name NAME [--profile linux|windows|bsd|legacy|custom]
        [--firmware auto|uefi|bios] [--vars OVMF_VARS.fd]

- `DISK.raw` 是一整块磁盘镜像(分区表 + 操作系统),拷贝为不可变的 `base.raw`。
- `--firmware auto` 探测分区表(GPT+ESP → `uefi`,MBR → `bios`);`--vars` 指向一份 4 MiB 的
  OVMF 变量存储,拷贝为 `firmware/OVMF_VARS.base.fd`(初始 UEFI NVRAM)。
- 导入写出 `<images-root>/<name>/{base.raw,image.yaml}`,并填入档案与 sha256。
- 想省空间可压缩存储:`omloader import kvm-vm --compress` 产出单个 zstd squashfs `base.raw.sqfs`
  (与 lxd-vm 相同的 `raw-squashfs` 格式);QEMU 以其内部的 raw 作为快照 origin。

**现成镜像。**`DISK` 也可以是 qcow2/vmdk/vdi/vhd(x) 文件(或含 `disk.qcow2` 的 LXD 风格目录);
导入器嗅探格式并自动转换(`qemu-img convert`)。Linux 客户机大多根本不需要 kvm-vm 镜像:
lxd-vm 路线已带一份 VM 磁盘目录——`omloader images list --type vm` 浏览,
`omloader pull lxc:ubuntu/noble --source ubuntu-releases --vm` 一步下载 Ubuntu cloud qcow2
(sha256 校验;CN 镜像站见 `sources.yaml`)并导入为 lxd-vm 镜像。它原生启动(kexec 交接):
无 QEMU、无扩展包、无 VM 开销。kvm-vm 留给目录里没有的东西和 VM 层本身——见上文「什么时候该用
kvm-vm」与下文配方 A。

add-on(`kvm.sqfs`,见下)是**构建在 loader 的 Debian trixie live 基础上**的(QEMU、OVMF、virtiofsd、
cage + SDL;无 Mesa/LLVM/GTK)。精简版 "mini" live 基础可能已经缺少其中一些基础库,因此 add-on
只在完整 live ISO 上有保证。

### 配方 A —— 现成 Windows 磁盘

微软发布预装好的 Windows VM 磁盘,无需安装:

- **Edge browser VMs**(<https://developer.microsoft.com/en-us/microsoft-edge/tools/vms/>):
  Windows 10/11,Hyper-V 的 VMDK 或 VirtualBox 的 VDI,浏览器测试用。
- **Windows Server eval**(Microsoft Evaluation Center):VHD/VHDX,180 天评估盘。

    omloader import kvm-vm Win11-Edge.vhdx --name win11 --profile windows --out /mnt/images

这些镜像不带 virtio 驱动,把磁盘和网卡放到仿真硬件上——扩展 `<images>/win11/image.yaml` 的
`kvm:` 块:

    kvm:
      profile: windows
      firmware: uefi
      disk:
        bus: sata
      net:
        model: e1000e

然后 `omloader kvm run win11`。(现成 Edge VM 无 vTPM 也能启动;从 ISO 全新安装的 Windows 11
要 vTPM——MVP 还没有。)

### 配方 B —— 自己安装客户机(Windows、BSD、Linux)

用任意虚拟机工具(QEMU/KVM、VirtualBox、VMware、真机)做好磁盘,再导入整盘:

1. 正常安装。UEFI 客户机用 OVMF 引导 ISO,保留 GPT+ESP 布局——导入时探测分区表决定固件。
2. 导出前先 trim/清零空闲空间,镜像才好压缩:Linux `fstrim -av`,Windows `sdelete -z` 或
   `Optimize-Volume -ReTrim`。
3. 导出**整盘**为 raw——或者直接把工具自己的格式交给导入器,它会自行转换
   qcow2/vmdk/vdi/vhd(x):

       qemu-img convert -O raw disk.qcow2 disk.raw            # QEMU
       VBoxManage clonemedium disk.vdi disk.raw --format RAW  # VirtualBox
       qemu-img convert -O raw disk.vmdk disk.raw             # VMware

4. 导入:

       omloader import kvm-vm disk.raw --name NAME --profile windows --out /mnt/images \
           [--vars /usr/share/OVMF/OVMF_VARS_4M.fd] [--compress]

   `--vars` 可选:带上时镜像自带初始 NVRAM(`firmware/OVMF_VARS.base.fd`);不带时,首次 UEFI
   启动会用 add-on 的模板(`/usr/share/OVMF/OVMF_VARS_4M.fd`,540,672 字节;Debian `ovmf` 包
   里有同名文件)为每个快照播种 NVRAM。`--compress` 把基础盘存为 `base.raw.sqfs`(zstd
   squashfs,即 lxd-vm 的 `raw-squashfs` 格式)——exFAT 没有稀疏文件,值得用。

### 配方 C —— 把现成磁盘变成 kvm-vm 镜像

导入器嗅探文件头并转换(`qemu-img convert -O raw`,带剩余空间预检):

    omloader import kvm-vm noble-server-cloudimg-amd64.img --name noble-vm --profile linux --out /mnt/images

**Linux 云镜像优先走 lxd-vm 路线**(见上):云镜像假设有 cloud-init,而 `kvm run` 没有
NoCloud seed,控制台会在约 2 分钟的数据源超时期间锁住。(实在要用:启动一次,GRUB 按 `e`,
追加 `init=/bin/bash`,设 root 密码——落在 COW 层里。)需要把云盘放到 *kvm-vm 层* 下
(USB 转发、共享、快照)时再用本配方。

### 导入写出什么

    <images-root>/<name>/
    ├── base.raw                  整盘,不可变(--compress 时为 base.raw.sqfs)
    ├── image.yaml                类型 + kvm: 块
    └── firmware/
        └── OVMF_VARS.base.fd     可选,来自 --vars(初始 UEFI NVRAM)

普通导入后的 `image.yaml`:

    name: win11
    type: kvm-vm
    format: raw            # --compress 时为 raw-squashfs(此时 base: base.raw.sqfs、raw_size: N)
    base: base.raw
    snapshots:
      mode: dm-snapshot
    kvm:
      profile: windows     # linux|windows|bsd|legacy|custom
      firmware: uefi       # 探测:GPT+ESP -> uefi,MBR -> bios

这就是导入写入的全部内容。`kvm:` 块其余字段(`memory`、`cpu`、`disk`、`net`、`display`、
`devices`、`shares`、`extra_disks`、`boot_order`、`qemu_args`……)都可选,默认来自档案预设/
宿主默认——手工添加或经 `boot.yaml` 的 `guest_defaults`。快照随后以 dm-snapshot COW 节点挂在
base 上(见下节);base 本身永不修改。

## 不可变镜像 vs 可变的 `.state` 侧车

镜像文件本身(`base.raw` / `base.raw.sqfs`、固件模板)是**不可变**的,被所有快照共享。每次启动的
可变状态放在每个快照节点旁的**状态侧车**里,`<snap-root>/<image>/<node>.state/`:

- `OVMF_VARS.fd` — 每快照一份的 UEFI 变量存储(从祖先继承,否则来自
  `firmware/OVMF_VARS.base.fd` / 发行版模板),使每个快照有各自的启动变量。
- `tpm/` — 为将来每快照一份的 TPM 状态预留(TPM 不在 MVP 中;此目录是计划中的位置)。

侧车在其 `.cow` 被快照删除/revert/临时节点 GC 时一并删除,不被 `verify` 当作孤儿;flatten 会把
终节点的 NVRAM 写成新镜像的 `firmware/OVMF_VARS.base.fd`。

## 快照(离线)

kvm-vm 复用现有的 **dm-snapshot** 树(与 lxd-vm 镜像相同的快照模型):只读的 `base` + 若干带标签的
快照节点 + 一个存活 `current` 节点,各以稀疏 COW 文件承载。**在 VM 启动前**从 loader 管理
(关掉 VM、回到 loader,再 `omloader snapshot ...` 或 TUI)。`snapshot create|revert|delete|gc|prune|
flatten|export` 都适用。MVP 中**没有**对运行中 VM 的热快照。

## 显示

- `display.mode: local`(默认)— omloader 在宿主控制台的 wayland 合成器 `cage` 里跑 QEMU,窗口用
  SDL 绘制(软件渲染,`gl=off`)。这是唯一实现的模式。
- `display.mode: vfio`(GPU 直通)— **MVP 未实现**:校验直接报错。当前没有 `vfio`/无头显示。

额外选项:`display.local.toolkit: sdl`(仅)、`display.local.vga`、`display.local.resolution: native|WxH`、
`display.local.monitors: 1`(MVP 仅 1)、可选的 `display.local.spice` 服务端,以及诊断用 `debug_vnc` VNC 服务器(测试/诊断)。

### SPICE 服务端(`display.local.spice`,可选叠加)

在正常的本地 `cage + SDL` 显示**之外**额外开启 SPICE 服务端(在 `boot.yaml` 的
`kvm.display.spice` 中对所有 VM 生效,或在 `image.yaml` 的 `kvm.display.local.spice` 中对单个 VM 生效):

```yaml
# boot.yaml 中写 kvm.display.spice，或 image.yaml 中写 kvm.display.local.spice：
kvm:
  display:
    spice: {enabled: true, bind: loopback, port: 5930, password: ""}
```

`image.yaml` 的 `kvm.display.local.spice` 逐字段覆盖宿主默认(包括 `enabled: false` 为单个
VM 关闭)。**本地使用完全不变**:VM 仍然通过 `cage + SDL` 全屏显示在宿主控制台,用
`usb-kbd` + `usb-tablet` 提供正常鼠标/键盘(不抢占宿主 evdev);同时 QEMU 附加
`-spice ...` 与 `spicevmc` vdagent 通道,另一台机器可用 `virt-viewer` 连接。若宿主没有
`/dev/dri`,本地控制台退化为无头,此时 SPICE 成为唯一显示后端。

- `bind: loopback`(默认 `127.0.0.1`)或 `all`(`0.0.0.0`,可从局域网连接)。**本版本没有 TLS/x509**,
  `bind: all` 仅密码认证:只限于可信局域网或配合 SSH 隧道(`ssh -L 5930:127.0.0.1:5930 <host>`),
  不要暴露到公网。
- `port`:1024..65535,默认 `5930`;`password`:可留空,此时随机密码写入 `<run>/spice.pw`(`0600`),
  启动时打印路径到 stdout。
- **客户端**:Windows 安装 `virt-viewer`(`remote-viewer.exe`),连接 `spice://<host>:5930`
  (SSH 隧道则用 `spice://localhost:5930`),输入 `<run>/spice.pw` 中的密码。add-on 不内置查看器。
- **客户机**:安装并启用 `spice-vdagent` 以启用 SPICE 剪贴板/自适应分辨率;Linux 客户机若设
  `display.local.vga: qxl` 还需 `qxl` 驱动。`hid: window` 语义依然适用(不抢占宿主 evdev:
  QEMU 的 `usb-kbd` + `usb-tablet` 接收本地与 SPICE 输入),宿主控制台/TUI 不受影响。
- 需要 add-on 中的 `/usr/lib/x86_64-linux-gnu/qemu/ui-spice-core.so` + `libspice-server1`
  (`omloader kvm doctor` 检查 `spice-ui`)。

## 资源(自动探测,少量宿主预留)

`omloader kvm plan IMAGE` 显示该 VM 会拿到什么。规划器探测宿主 CPU 拓扑与内存,给 loader 保留一小份:

- **vCPUs**:默认 `宿主线程数 − 预留`(最少 1)。显式 `resources.vcpus` 超出可给容量时**钳制**
  (带 note)而不是失败。
- **reserve_threads**:默认 `auto` = **一个物理核的 SMT 对**(`Threads/Cores` 个线程)留给 loader。
  混合 CPU 上用 E 核线程当预留,客户机只用 P 核线程(尽力而为)。
- **memory**:默认 `auto` = `MemAvailable` 减去 loader 系统 + 固定 QEMU/页缓存预留,向下取整到 GiB,
  最少 1 GiB。
- **governor**:默认 `performance`;记入 `restore.json`,退出时还原(`keep` 则不触碰)。

`omloader kvm doctor` 是预检:检查 `/dev/kvm`、CPU 标志、add-on、`qemu-system`、cage/SDL 库、OVMF
与 virtiofsd,输出 `ok` / `WARN` / `FAIL`。

## USB 转发

USB 转发**只在 kvm-vm 运行期间生效**。`omloader devd` **不是服务**:无 systemd unit、无 udev 规则、
无自启动、启动时什么都不做。启动器在 QEMU 的 QMP 套接字就绪**之后**,把 `omloader devd run` 作为
VM 会话的子进程拉起;无存活 QMP 套接字时拒绝运行,QEMU 结束后(约 4 s 内)退出并还原其调整。在
QEMU 存在之前不触碰任何 USB/evdev 节点。只读命令(`devd ports`、`devd learn`、`devd plan`、
`devd status`)无需 VM 即可使用。

- **策略 `all`**(默认):把每个 USB 设备转发给客户机,**除外**启动盘、hub、宿主已挂载存储。纯 HID
  设备留在宿主(`window` = cage/libinput 喂给 QEMU 窗口),除非你设 `hid: usb-host`。
- **策略 `table`**:只转发配置的端口表里列出的设备。当前机器(以 DMI 机器标识为键)有端口表时,
  即便策略写着 `all` 也按 `table` 处理。
- **`all` 下的 opt-out**:配置文件 `kvm.ports.excludes.<machine-id>` 按机器列出永不转发的宿主端口路径
  (sysfs USB 路径,如 `1-6`);TUI 分配向导只写端口表,所以 excludes 在配置文件里设。
  (表内条目的 `optout: true` 在端口表生效时排除该端口。)

`omloader devd learn` 列出机器的物理 USB 连接器(HS+SS 对)及其插入的设备;TUI 的 VM 端口屏用它做
分配向导,把表写进 `boot.yaml` 的 `kvm.ports.tables.<machine-id>`。

## 宿主磁盘 / 文件夹共享

- **virtiofs** 是主要的宿主文件夹共享:一个文件夹 `<data>/omloader/share/`,默认关
  (`kvm.shares.folder.enabled: true` 打开;`tag` 默认 `hostshare`,`readonly` 可选)。
- **SMB** 计划后续再做,不在 MVP 中。

## 退出动作

VM 退出后,omloader 按 `kvm.exit.action`(镜像)/ `kvm.exit.action`(宿主)决定动作 — `poweroff`、
`reboot`、或 `tui`(回到 TUI 菜单)。QEMU 意外崩溃时按 `kvm.exit.on_crash`(`tui|poweroff|reboot`)。
清理按逆序进行且必然执行:停 devd + `devd restore`、QEMU 强杀兜底、virtiofsd、dm/loop 拆除、squashfs
卸载、governor 还原 — 然后才执行退出动作。

## 命令

    omloader kvm run IMAGE [--snapshot S] [--ephemeral] [--ro] [--dry-run]
                                 # 启动一个 kvm-vm(等同 'omloader boot --image IMAGE');
                                 # --dry-run 打印资源计划、快照栈、QEMU 命令行与 devd.json,不做改动
    omloader kvm plan IMAGE      # 本机资源计划(vCPUs、拓扑、内存、governor)
    omloader kvm doctor          # 预检:/dev/kvm、CPU 标志、add-on、qemu、cage/SDL 库、OVMF、virtiofsd
    omloader kvm addon attach|detach|status   # 把 kvm.sqfs add-on 挂载/卸载到 /usr

    omloader devd run --config <run>/devd.json --pid QEMU_PID   # VM 运行期间由启动器拉起
    omloader devd restore (--run-dir DIR | --config devd.json | --name VM)   # 幂等清理
    omloader devd status [--json] ...    omloader devd ports [--json] ...    omloader devd learn ...

TUI:`kvm-vm` 类型镜像标 `[VM]`;`K` 打开 **KVM 屏**(add-on 状态、doctor 各条、plan 预览、显示模式)
与 **VM 端口屏**(分配向导、opt-out)。见 [tui.md](tui.md)。

## add-on(`kvm.sqfs`)

KVM/QEMU 二进制与库**没有**打进 loader ISO。它们以单个只读 squashfs `omloader/addons/kvm.sqfs`
(约 25 MiB,无 Mesa/LLVM/GTK)交付,由 `omloader kvm addon attach` loop 挂载并 overlay 到 `/usr`。
`kvm run` / `doctor` 在缺 QEMU 时自动 attach 一次。add-on 针对完整 Debian trixie live 基础构建;
mini 基础可能缺少它依赖的基础库。

release 压缩包按这个路径**内置**交付(与 loader 版本绑定);release 页另有同名单独文件
`omloader-kvm-<版本>.sqfs`,只更新扩展包时可用。

## MVP 之外(计划后续)

- macOS 支持、GPU 直通(`vfio`)、TPM(Windows 11 需要)、hugepages、热快照、SMB 宿主共享、
  超出当前机器的端口表键控、`sources.yaml` 的 `kvm` 段(lxd-vm 目录已覆盖 Linux 云盘;
  这对 Windows/BSD 磁盘目录才有意义)。
