# omloader `kvm-vm` 镜像类型统一设计

状态:设计稿(仅设计,不含代码改动)。
依据:README / configs/defaults.yaml / docs/store-file.md / internal/imgimport/vm.go(`qemu-img convert -O raw` → `base.raw`,image.yaml 含 `type/format/base/snapshots.mode`)/ internal/boot(boot.go 仅接受 lxd-vm|oci|lxd-container)/ internal/snapmgr / internal/tui。
**未能在代码中核实的假设**以「⚠假设」标注。

## 决策清单(当前定稿)
1. `kvm-vm` = 真 QEMU/KVM 虚拟化,profile 驱动,支持 UEFI/BIOS、swtpm、OpenCore(用户自备)。
2. 磁盘:仅 raw 整盘 + 既有 dm-snapshot;NVRAM/TPM 随快照节点保存(§2、§6)。
3. **镜像制作:omloader 不提供创建/安装工具**;只定义镜像格式标准(§4.1),并给出 VirtualBox/VMware/Hyper-V/virt-manager/Proxmox 的制作与导出说明(§4.2);`import kvm-vm` 仅为可选转换便利,手工复制同样有效。
4. 资源:默认几乎全部硬件给客户机,auto 探测 + clamp(§10)。
5. 宿主盘:宿主侧挂载 + virtiofs/SMB 共享为默认,块直通仅高级可选(§11)。
6. **磁盘空间优化(1)**:base 可存为 squashfs(zstd)内的 raw,只读挂载后内层 raw 作为 dm-snapshot origin(`format: raw-squashfs`,文件 `base.raw.sqfs`,**与 lxd-vm 实现保持一致**,名称以那边为准);导出前清零/清理(§4.2);一个 OS 一个 base + 快照分支(§4.4);可回收 COW(qcow2 overlay / dm-thin)仅列为未来工作(§8.2 Phase 5)。
7. **设备管理(§12)**:USB 以**固定物理端口**为主策略(VM 端口=物理接口;USB2/USB3 双路径经 sysfs `peer` 配对绑定同一客户机槽位),`vid:pid`/class 仅为例外清单;`omloader-devd`(端口表 + udev watcher + QMP,不重启 VM);TUI「Assign VM ports」按机器标识学习并持久化;启动盘端口/操作 TUI 的键盘默认排除;hub 下游不转发是已知限制;evdev 抓取仍是键鼠主机制。显示 `cage | vfio` 见 §13。
8. **显示(§13)**:主模式 `local | vfio` 均为本地显示;`local` 默认 cage + QEMU 自带 SDL(GTK 备选,viewer/SPICE-VNC unix socket 回退);`remote` 降级为 `debug_vnc`(测试/诊断,默认关)。MVP = kvm-vm + QEMU 启动器 + devd 动态 USB + local 显示;vfio 后置(需真机,暂不做)。
10. **(2026-12-08 追加)add-on**:core+gui 合并为**单个 `kvm.sqfs`**(运行期 overlay 叠加 `/usr`,不进载荷/ISO),估计压缩后 ≈140–210 MB;kvm-vm 为一等类型(文档口径改写);TPM 后置(MVP 无 Win11);分支 `feature/kvm-vm` 自 `origin/main`,本地手测通过前不推送。详见 `kvm-vm-mvp-plan.md`。
11. **(2026-12-08 追加)USB 默认策略**:无端口表时 `ports.policy: all`——转发全部 USB 设备(启动盘、hub、存储所在设备除外),开机已插与之后插入都转发;实现为为每个物理端口路径(HS/SS 配对)创建 `usb-host` 占位,hub 子口动态补占位,预算不足时优先有设备的口;xHCI 默认 `p2=15,p3=15`(QEMU 上限 15/15,已核对源码);HID 默认不走 `usb-host`(local=窗口输入,vfio/无头=evdev 抓取,可显式 `usb-host`);显式端口表仍覆盖。以此取代 §12.A 中「无映射 default-auto 只取一个控制器」的默认。
9. 阶段:MVP = Linux/Windows + 虚拟显示 + 无直通 + Linux virtiofs;SMB(Win/macOS)Phase 2;直通 Phase 3;macOS 文档 Phase 4(§8.2、§11.8)。

---

## 1. 目标 / 非目标 / 兼容矩阵

### 1.1 目标
1. 新增类型 `kvm-vm`:omloader 作为**极简宿主**(无桌面),用 QEMU/KVM 真正虚拟化运行一个任意客户机 OS,全屏接管。
2. 一套 `image.yaml` 描述覆盖 Linux / Windows / macOS(OpenCore)/ BSD / 其他;固件 UEFI(OVMF,含 Secure Boot、swtpm)与 BIOS(SeaBIOS)。
3. 复用现有镜像模型:`omloader/images/<name>/{image.yaml, base.raw}` + dm-snapshot COW 栈(store.img / OMLOADER 分区),snapshot create/revert/flatten/export 语义不变(仅离线)。
4. 显示后端可插拔:GPU 直通(VFIO)/ 虚拟显示全屏 / 无头(VNC/SPICE);保留未来接入 vGPU 类后端的抽象(reims-vgpu 已否决,不做默认)。
5. USB:逐设备 `usb-host` 直通,守护进程热插拔、不重启 VM;大流量设备挂 xHCI 根口,低速才挂 hub(见 §12;已废止整控制器直通)。
6. 所有 base 可 toram,使启动盘可拔。
7. 不分发 Windows/macOS;用户自制 base。

### 1.2 非目标
- 热快照 / 内存快照(与现有「运行中不能快照」一致)。
- 多 VM 同时运行、桥接网络管理、实时迁移、非 x86_64 客户机。
- 不做 vGPU(SR-IOV/GVT-g 作为后续 backend)。
- 不在 omloader 里做 Hackintosh 自动化破解(只提供 OpenCore 镜像的挂载与导入接口)。

### 1.3 兼容矩阵

| 客户机 | 固件 | 盘总线 | 网卡 | 显示(无直通) | 显示(直通) | 备注 |
|---|---|---|---|---|---|---|
| Linux(通用) | OVMF 或 SeaBIOS | virtio-blk(scsi 可选) | virtio-net | virtio-gpu / std | 任意 GPU | 无特殊要求 |
| Windows 10/11 | OVMF(+SB,+swtpm 对 Win11) | 安装期 nvme/sata,装好 virtio-win 后 virtio | e1000e → virtio-net | std VGA / QXL 驱动;virtio-gpu(viogpudo)性能差 | 任意 GPU(NVIDIA 代码43 需 `kvm=off,hv_vendor_id`,可配) | Hyper-V enlightenments 默认开 |
| macOS | OVMF + OpenCore 镜像 | sata / nvme | vmxnet3 / e1000-82545em | std/vmware-svga 无加速 | 仅 AMD Polaris/Vega/RDNA1/2 | 需 AVX2、`-cpu Penryn/Haswell` + 特殊 args,`machine q35`;仅 Intel/AMD 部分 CPU OK |
| FreeBSD/OpenBSD/NetBSD | OVMF/SeaBIOS | virtio(FreeBSD/OpenBSD 内置) / 否则 ahci | virtio-net / e1000 | std VGA | 同上 | OpenBSD 偏好 BIOS 简单 |
| 其它(Haiku、ReactOS、DOS、老 Windows) | SeaBIOS | ide/ahci | rtl8139/e1000 | std/cirrus | — | 用 `profile: legacy` |

用 **profile**(预设一组 machine/cpu/bus/nic/vga 参数)降低配置面:`linux | windows | macos | bsd | legacy | custom`,用户字段可覆盖 profile。

---

## 2. 磁盘布局与存放位置

### 2.1 目录(数据分区,VTOYDATA/OMLOADER 数据区,即 `omloader/images/<name>/`)
只放**不可变 / 用户制作的素材**(与现有类型一致,exFAT 友好,整体 fully allocated):

```
omloader/images/<name>/
  image.yaml            # type: kvm-vm
  base.raw              # 客户机系统盘(只读,sha256 校验)——与 lxd-vm 相同
  firmware/
    OVMF_VARS.base.fd   # 可选:预置 VARS 模板(如已注册 SB 密钥/boot entry);缺省用宿主 OVMF_VARS 模板
  opencore.img          # macOS:OpenCore ESP 小镜像(~200–300 MB),只读
  extra/                # 可选:附加只读/可写盘(ISO、virtio-win.iso、驱动盘、数据盘模板)
    virtio-win.iso
```

全局共享固件(宿主 payload 内,不在镜像目录):`/usr/share/OVMF/OVMF_CODE_4M{,.ms}.fd`、`OVMF_VARS_4M{,.ms}.fd`、`/usr/share/seabios/`、`/usr/share/qemu/`。

### 2.2 可变状态(store.img / OMLOADER 分区 `/snapshots/<name>/`)
沿用现有 `tree.json` + dm-snapshot COW 文件;每个**节点**(base 之后的 current / 各 snapshot 层)额外挂一个小的「侧车」目录:

```
/snapshots/<name>/
  tree.json                      # 现有
  <node>.cow                     # 现有:磁盘 COW
  <node>.state/
    OVMF_VARS.fd                 # 该节点冻结/当前的 NVRAM(540 KB 左右,4M 版 528 KiB)
    tpm/                         # swtpm state(tpm2-00.permall 等,<1 MB)
    opencore-vars.fd?            # 不需要,macOS 的 NVRAM 同在 OVMF_VARS
    extra-<id>.cow               # 可写附加盘的 COW(若 extra 盘声明 writable)
```
⚠假设:snapmgr 的 tree.json 节点能容纳额外文件目录;若不能,新增 `state/` 目录并由 `snapshot create/revert/delete/flatten/export` 对其做复制(见 §6)。

### 2.3 为什么 NVRAM/TPM 要「每快照节点」而非「每镜像一份」
Windows BitLocker/TPM 绑定、Linux boot entry、macOS 启动盘选择都存在 VARS/TPM 中。若只保留一份,revert 磁盘后 VARS/TPM 与磁盘不一致(BitLocker 恢复密钥、启动项丢失)。体积极小,**随节点复制**成本可忽略。

### 2.4 与既有类型共存
- `type` 字段区分;TUI/CLI 通过 type 分派到不同 launcher:`lxd-vm`/`oci`/`lxd-container` → 现有 kexec 路径;`kvm-vm` → 新 `internal/kvm`(见 §7)。
- dm-snapshot 栈创建逻辑(internal/boot/dm_ops.go,目前断言 `type == lxd-vm`,L50)需放宽为 `lxd-vm | kvm-vm`,把最终 dm 设备路径返回给 launcher 而非 kexec。
- **不**对 kvm-vm 做 vmprov(ProvisionVMGuest 的账户注入/fstab 修补/initrd 扩展)——客户机是黑盒。`vm_fix_esp_fstab` 不适用。
- 现有 `lxd-vm` 的 `base.raw` 可手工复制为新目录并改 image.yaml 的 `type: kvm-vm`(无需专门命令)。

### 2.5 是否直接支持 qcow2 base:**不支持,保持 raw**
- 未压缩的 `base.raw` 在 exFAT 上是全分配(无稀疏文件);要省空间用 squashfs 压缩变体(§4.1),而不是 qcow2:qcow2 反而叠加 qcow2 与 dm-snapshot 两层 COW,不能直接做 dm 设备。
- 现有 import 已统一 `qemu-img convert -O raw`;保持一致,快照只有一套机制(dm-snapshot)。
- 代价:导入时需展开(thin 盘变厚)。缓解:导入前提示 `qemu-img info` 的 virtual size;可选 `--shrink`(先在宿主 `fstrim`/zerofree 后 `qemu-img convert -S` 压零——但在 exFAT 上仍占满;仅在 store 为 ext4 的 `store` 中受益)。
- 例外(仅作为 extra 盘):用户可挂 qcow2 ISO/数据盘直接给 QEMU(不进快照栈)。

---

## 3. image.yaml schema(kvm-vm)

```yaml
name: win11
type: kvm-vm
format: raw
base: base.raw
snapshots: {mode: dm-snapshot}

kvm:
  profile: windows            # linux|windows|macos|bsd|legacy|custom   (默认 linux)
  firmware: uefi              # uefi|bios                              (默认 uefi)
  secure_boot: true           # uefi 下选用 OVMF_CODE.ms + 含 MS 密钥的 VARS (默认 false;windows 11 profile 默认 true)
  tpm: tpm2                   # none|tpm2|tpm1.2 (swtpm)               (默认 none;win11 profile 默认 tpm2)
  machine: q35                # q35|pc(i440fx)                         (默认 q35;legacy→pc)
  cpu:
    model: host               # host|Haswell|Penryn|...               (macos 默认 Haswell-noTSX 类)
    sockets: 1
    cores: auto               # auto = 宿主物理核数-1 (至少 1)
    threads: auto
    flags: []                 # 例: ["+invtsc","kvm=off"]
    hyperv: auto              # auto(windows profile 开 enlightenments)|on|off
  memory: auto                # auto = 宿主可用内存 min(50%, 16G);或 "8G"
  hugepages: false
  disk:
    bus: virtio               # virtio|virtio-scsi|nvme|sata|ide      (windows 安装前可设 nvme;macos 默认 sata)
    cache: none
    aio: native|io_uring
    discard: unmap
    serial: omloader-root
    boot_index: 1
  extra_disks:                # 可选
    - {file: extra/virtio-win.iso, media: cdrom, readonly: true, bus: sata}
    - {file: opencore.img, bus: sata, readonly: true, boot_index: 0}   # macOS
    - {file: data/data1.raw, writable: true, snapshot: true, bus: virtio}
  boot_order: auto            # auto|[disk, cdrom, net]
  net:
    mode: user                # user(slirp)|nat(bridge+dnsmasq, 宿主 nft)|bridge|passthrough-nic|none
    model: virtio-net         # virtio-net|e1000e|e1000-82545em|vmxnet3|rtl8139
    mac: auto                 # 按镜像名确定性生成,存在 state
    hostfwd: ["tcp::2222-:22"]
    bridge: ""                # mode=bridge 时的宿主网桥
  display:
    backend: auto             # auto|vfio-gpu|window|vnc|spice|none
    window:                   # backend=window:kiosk(cage)+ QEMU gtk/sdl,fullscreen
      vga: virtio             # virtio|std|qxl|vmware
      resolution: native
      grab_hotkey: "ctrl-alt-g"
    vnc: {listen: 127.0.0.1:5900, password_env: ""}
    spice: {listen: 127.0.0.1:5930}
  gpu:                        # backend=vfio-gpu
    devices: ["auto"]         # auto=boot_vga + 同组音频;或 ["0000:01:00.0","0000:01:00.1"]
    rom: ""                   # 可选 vbios 路径(images/<name>/firmware/gpu.rom)
    reset_quirk: none         # none|vendor-reset|sbr-bounce|reboot-required   (AMD reset bug)
    x_vga: auto               # 单显卡 boot_vga 所需
    nvidia_hide: auto         # 对 NVIDIA 默认加 kvm=off+hv_vendor_id
  usb:                        # [已被 §12.6 `kvm.devices.usb` 取代]
    mode: devices
    devices:                  # mode=devices;空=按 policy 的 auto 规则
      - {vid: "046d", pid: "c52b"}
      - {class: hid}          # 过滤规则
    exclude_boot_media: true
    controller: ""            # mode=controller: PCI BDF 或 "auto"
    hotplug: true             # udev + QMP device_add/device_del
  input:
    evdev: auto               # auto|none;列出 /dev/input/by-id/*-kbd|*-mouse
    grab_toggle: "lctrl+rctrl"
  audio: {backend: none}      # none|pipewire-less: alsa|pulse;无桌面默认 alsa 或直通 GPU HDMI 音频
  qemu_args: []               # 逃生口,原样追加(macOS 用)
  exit: {action: inherit}     # inherit|poweroff|reboot|tui;覆盖 boot.yaml
  stop_timeout_sec: 30        # ACPI system_powerdown 后等待,超时 quit
  toram: inherit              # inherit|auto|true|false
```
校验:新增 `schema/image.schema.json` 的 `kvm` 分支(⚠假设该 schema 用 oneOf/if-then by type;需按实际格式扩展),`additionalProperties:false`,`qemu_args` 例外。

### 3.1 示例

Linux(最小):
```yaml
name: debian-kvm
type: kvm-vm
format: raw
base: base.raw
snapshots: {mode: dm-snapshot}
kvm: {profile: linux}
```

Windows 11:
```yaml
name: win11
type: kvm-vm
format: raw
base: base.raw
snapshots: {mode: dm-snapshot}
kvm:
  profile: windows
  secure_boot: true
  tpm: tpm2
  memory: 8G
  cpu: {cores: 6, threads: 2}
  disk: {bus: virtio}
  display: {backend: vfio-gpu}
  gpu: {devices: [auto], reset_quirk: vendor-reset}
  usb: {mode: devices, devices: [{class: hid}]}
```

macOS(OpenCore):
```yaml
name: macos-sonoma
type: kvm-vm
format: raw
base: base.raw
snapshots: {mode: dm-snapshot}
kvm:
  profile: macos
  firmware: uefi
  machine: q35
  cpu: {model: Haswell-noTSX, flags: ["+invtsc","+avx2","+aes"]}
  memory: 8G
  disk: {bus: sata}
  extra_disks: [{file: opencore.img, bus: sata, readonly: true, boot_index: 0}]
  net: {model: vmxnet3}
  display: {backend: vfio-gpu}   # 需 Polaris/Vega/RDNA1/2;否则 window(无加速)
  qemu_args: ["-device","isa-applesmc,osk=<用户自行提供>","-smbios","type=2"]
```

### 3.2 boot.yaml 增补(宿主级,`omloader/boot.yaml`,与 defaults.yaml 同结构)
```yaml
kvm:
  enabled: true
  exit_action: poweroff        # poweroff|reboot|tui
  on_crash: tui                # QEMU 异常退出
  toram: auto                  # auto(镜像<可用内存*0.6 则 toram) | true | false
  toram_what: [base, opencore, firmware]   # 拷到 tmpfs(/run/omloader-ram),不含 COW(COW 落 store;若 store 也在启动盘则 COW 先落 tmpfs 警告)
  passthrough:
    policy: allow              # allow|ask|deny
    iommu: require_on_use      # 仅使用直通时要求 IOMMU
    single_gpu: true           # 允许卸载宿主 console/fb 绑 vfio
    restore_on_exit: true      # 失败/退出后 rebind 到原驱动或直接重启
    allow_acs_override: false  # 危险,默认禁
  usb:                        # [已被 §12.6 取代]
    default_mode: devices
    always_exclude: ["boot-media"]  # 自动识别启动盘的 usb 控制器/设备
  hotkeys:
    force_stop: "ctrl-alt-shift-F12"   # 宿主级(evdev 读取),强制 quit
    release_input: "lctrl+rctrl"
    power_button_action: acpi          # acpi|stop|ignore  宿主物理电源键
  display:
    kiosk: cage                # cage|sdl-kms|none
  net:
    default_mode: user
  paths:
    ovmf_dir: /usr/share/OVMF
    work_dir: /run/omloader/kvm
```
环境:内核参数 `omloader.kvm=off` 禁用;`omloader.kvm.exit=reboot` 覆盖。

---

## 4. 镜像格式与标准 / 用常见虚拟机软件制作镜像

> 原则:omloader **不提供任何创建/安装/固化工具**(无 `kvm new`、`kvm seal`、`kvm opencore-init`、installer 模式)。我们只定义「镜像格式与标准」,用户用任何现成虚拟机软件做好系统,按标准放入 `omloader/images/<name>/` 即可。
> **`omloader import kvm-vm` 保留为可选便利命令**(仅做:`qemu-img convert -O raw` + 写 image.yaml + 计算 sha256 + 复制用户给定的 VARS/TPM/opencore);**手工复制同样有效**——格式本身是标准,import 不是必经之路。

### 4.1 镜像格式与标准

**目录**(§2.1 的精简版):
```
omloader/images/<name>/
  image.yaml            # 必需
  base.raw              # 必需:整盘 raw
  firmware/OVMF_VARS.base.fd   # 可选:UEFI 变量(540KiB 级,4M 版)——保留启动项/SB 密钥
  firmware/tpm.base/           # 可选:swtpm 状态目录(tpm2-00.permall 等),Win11 BitLocker/激活绑定时需要
  opencore.img          # 可选:macOS 的 OpenCore 引导盘(整盘 raw,GPT+ESP,~200–300MB)
  extra/*.iso|*.raw     # 可选:附加盘(virtio-win.iso 等),在 image.yaml extra_disks 引用
```

**base.raw 要求**
| 项 | 要求 |
|---|---|
| 格式 | **整盘** raw(含分区表与引导区),不是单个分区。两种存放形式:**(a) `base.raw`**:文件大小 = 虚拟盘大小(exFAT 全分配);**(b) 压缩 `base.raw.sqfs`**(推荐,见下) |
| 分区表 | UEFI → **GPT** + ESP(FAT32,≥100MB);BIOS → **MBR** + 活动分区(或 GPT + BIOS boot 分区,SeaBIOS 可引导) |
| 固件 | `firmware: uefi` 或 `bios` 必须与制作时一致(UEFI 装的盘不能用 BIOS 启动,反之亦然) |
| 大小建议 | Linux 8–30G;Windows 10/11 64–128G(系统装好后 25–40G 已用,raw 即标称大小);macOS 64–128G;太大浪费数据分区,可小而后在客户机内扩 |
| 逻辑扇区 | 512(默认);4Kn 盘不支持 |
| 加密 | 不要启用 BitLocker/LUKS 全盘加密(或确保 TPM 状态一并提供);MVP 不做解锁 |
| 空间 | 数据分区需空闲 ≥ 虚拟大小 + COW(store)预留;FAT32/vfat 单文件 4G 限制 → 拒绝 |

**压缩变体(与 lxd-vm 实现保持一致;`format`/文件名为暂定,以 lxd-vm 那条线最终命名为准)**
- 文件:`base.raw.sqfs` = squashfs(zstd,块大小 1M),**内含唯一文件 `base.raw`**(整盘 raw,规则同上);image.yaml:`format: raw-squashfs`、`base: base.raw.sqfs`。
- 运行时:只读 loop 挂载 squashfs → 内层 `base.raw` 作为 dm-snapshot origin → COW 写入 store(与 §2.2 不变)。随机读需解压(zstd 快,顺序/随机读略慢于未压缩,CPU 开销可接受;大块 1M 对随机 4K 读有读放大,⚠需实测,必要时改 256K)。
- **空间**:存储占用 ≈ 已用数据压缩后的大小,而不是虚拟盘大小。估计(⚠需实测):Windows 64G 盘、已用 ~25G、导出前清零 → 约 **12–18G**;Linux 20G 盘已用 4G → 1.5–2G;macOS 同 Windows 量级。**此变体不再有「exFAT 全分配 base.raw」问题**(squashfs 文件本身只占压缩后大小),数据分区空闲只需 ≥ 压缩大小 + COW。
- 制作:`mksquashfs <dir 含 base.raw> base.raw.sqfs -comp zstd -Xcompression-level 15 -b 1M -noappend`(level 19 更小但慢;zstd 在 mksquashfs 需 ≥ 4.4)。**前提是 raw 内空闲块已清零(§4.2)**,否则压缩率差。
- 校验:`sha256` 针对 `.sqfs` 文件(与 lxd-vm 一致)。
- 例外:未压缩 `base.raw` 依旧受 §10.5/§9 的空间约束(全分配);两种形式都被接受。

**image.yaml 必需字段**:`name`、`type: kvm-vm`、`format: raw`(或 `raw-squashfs`)、`base: base.raw`(或 `base.raw.sqfs`)、`snapshots.mode: dm-snapshot`、`kvm.profile`、`kvm.firmware`。其余全部走 profile 默认(§3、§10)。`sha256` 可选:由 import 写入;手工复制未写则跳过校验并警告(沿用现有 `verify.base_checksum` 语义 ⚠需核对缺失 sha256 时 verify.go 的行为)。

最小示例:
```yaml
# Linux
name: debian-kvm
type: kvm-vm
format: raw
base: base.raw
snapshots: {mode: dm-snapshot}
kvm: {profile: linux, firmware: uefi}
```
```yaml
# Windows 11(需 TPM2 + Secure Boot)
name: win11
type: kvm-vm
format: raw
base: base.raw
snapshots: {mode: dm-snapshot}
kvm: {profile: windows, firmware: uefi, secure_boot: true, tpm: tpm2}
```
```yaml
# macOS(用户自备 OpenCore)
name: macos
type: kvm-vm
format: raw
base: base.raw
snapshots: {mode: dm-snapshot}
kvm:
  profile: macos
  firmware: uefi
  extra_disks: [{file: opencore.img, bus: sata, readonly: true, boot_index: 0}]
```
(BSD/老系统:`profile: bsd|legacy`,`firmware: bios`。)

**可选文件格式**
- `OVMF_VARS.base.fd`:Debian `ovmf` 包 `OVMF_VARS_4M.fd`/`.ms.fd` 的变体(大小须与宿主 `OVMF_CODE_4M` 配套,**4M 版本**);来自 QEMU/libvirt 的 `*_VARS.fd`(libvirt 路径:`/var/lib/libvirt/qemu/nvram/<vm>_VARS.fd`)、Proxmox 的 `efidisk0`(raw,128K–4M ⚠Proxmox 默认 efidisk 为 528K,与 4M 版匹配,64K 旧格式不兼容)。VirtualBox/VMware/Hyper-V 的 NVRAM **不兼容**,不要拷贝——缺省则启动时用空模板,UEFI 启动项会由固件自动按 ESP 的 `\EFI\BOOT\BOOTX64.EFI` 回退发现(Windows/Linux 均带该回退路径或 `\EFI\Microsoft\Boot\bootmgfw.efi`/`shim`;需在制作时确认,见 4.3 检查表)。
- `tpm.base/`:swtpm 状态目录;只有从 QEMU+swtpm/libvirt/Proxmox(`tpmstate0`)制作且客户机已把 BitLocker/激活绑定到该 TPM 时才需要;其它情况留空,启动时新建 TPM(Win11 会视为「新机器」,BitLocker 需恢复密钥)。
- `opencore.img`:GPT + 一个 FAT32 ESP,内含 `EFI/OC/…`、`EFI/BOOT/BOOTx64.efi`,整盘 raw。

**客户机要求(所有 OS)**
1. **能响应 ACPI 关机**(`system_powerdown`),否则 VM 退出动作只能强杀:Windows 默认支持;Linux 需 `acpid`/systemd-logind(默认 `HandlePowerKey=poweroff`);macOS 需「关机」对话框可被电源键触发(通常可);BSD 需 `acpi` 启用。
2. **关闭休眠与快速启动**(Windows:`powercfg /h off`,关闭「快速启动」);否则脏 NTFS 影响 §11 共享并破坏回滚一致性。
3. **驱动匹配 profile 的总线**:
   - linux/bsd:virtio-blk/net 内核自带;
   - windows:装 virtio-win(viostor/vioscsi、NetKVM,可选 viofs、balloon、qemu-ga)**后再**用 `disk.bus: virtio`;否则 image.yaml 写 `disk: {bus: nvme}` 或 `sata`(无需驱动);
   - macos:sata/nvme + vmxnet3/e1000-82545em(OpenCore 已处理);
   - legacy:ide/ahci + rtl8139/e1000。
4. 不依赖具体硬件的激活/许可:Windows 激活随 SMBIOS/UUID/TPM 变化,建议数字许可绑定账户;image.yaml 固定 `smbios.uuid`(可选字段 `kvm.smbios: {uuid: ..., serial: ...}`,首次启动生成并写入 state,后续保持不变)。
5. 自动登录(可选):不需要(没有桌面宿主),用户自己在客户机内设置。
6. 客户机引导器必须在**盘内**(ESP / MBR),不得依赖其它盘(多盘制作的系统须合并)。
7. 网络:DHCP(slirp/nat 均提供);固定 IP 不建议。

### 4.2 用常见虚拟机软件制作镜像

**通用步骤**:① 新建 VM(选对固件、单块系统盘);② 装系统 + 驱动 + 4.1 第 2/3 点;③ **导出前清理与清零(见下)**;④ 关机(完全关机,不是休眠/挂起,**删除快照**或先合并);⑤ 导出磁盘并转换为 raw(再可选压缩为 `.sqfs`);⑤ 复制到 `omloader/images/<name>/` 并写 image.yaml(或 `omloader import kvm-vm`)。
转换命令(在任何有 `qemu-utils` 的 Linux/Windows/macOS 上;omloader 内也可以):
```
qemu-img convert -p -f <vdi|vmdk|vhdx|qcow2|raw> -O raw 源盘 base.raw
qemu-img info base.raw    # 核对 virtual size、格式
```
**导出前清理与清零**(目的:删掉垃圾 + 把空闲块写成 0,这样 squashfs/zstd 压缩率高,稀疏转换 `qemu-img convert -S` 也能跳过零块;不清零则已删除文件的残留数据仍占空间):
| OS | 步骤 |
|---|---|
| Windows | `DISM /Online /Cleanup-Image /StartComponentCleanup /ResetBase`;`powercfg -h off`(删 hiberfil.sys);固定页面文件(或先设为无再设固定小值,如 2G,避免 pagefile 随机内容);`cleanmgr /sageset:1`+`/sagerun:1`(含 Windows Update 清理、临时文件);清空回收站、`%TEMP%`;最后 `sdelete64 -z C:`(Sysinternals,清零空闲块;SSD/精简盘上用 `-z` 而非 `-c`)。完成后立即关机(不要再开机产生写入) |
| Linux | `apt clean`(`dnf clean all`、`pacman -Scc`);`journalctl --vacuum-size=50M`;清理 `/var/tmp`、`~/.cache`;`fstrim -av`(若虚拟盘/来源 VM 支持 discard,则被 trim 的块在宿主侧稀疏化/清零),否则 `zerofree -v /dev/<root>`(需只读挂载/救援模式)或 `dd if=/dev/zero of=/zerofile bs=1M; sync; rm /zerofile`(**保留少量空间,别写满导致服务异常**) |
| macOS ⚠ | 最小:清缓存(`sudo purge`、删 `~/Library/Caches`、`/Library/Caches`、Time Machine 本地快照 `tmutil deletelocalsnapshots /`)、清空废纸篓。**APFS 无可靠「空闲块清零」手段**(写 `dd` 填满会被写时复制与稀疏机制/snapshot 影响;`fstrim` 类命令无对应),且空间回收依赖宿主对 TRIM 的处理——压缩收益有限,⚠需实测;如制作时用 QEMU,可对 raw 做 `qemu-img convert -S`/`fallocate -d` 在宿主侧去零 |
| BSD | `dd if=/dev/zero of=/zerofile bs=1M; sync; rm /zerofile`;FreeBSD 另 `pkg clean -ay`、`freebsd-update` 缓存清理;ZFS 根可用 `zpool trim` / 压缩属性,UFS 用 `dd` 方式 |
清零后 → 立即关机 → 转换。若来源盘是 VDI/VMDK/qcow2 的动态盘,可在 `qemu-img convert -S 4k` 时把全零块转成稀疏(仅对**中间文件**/ext4 宿主有益;最终 `.sqfs` 本身会把零块压到近乎 0)。

| 来源 | 磁盘文件与注意 |
|---|---|
| VirtualBox | `.vdi`/`.vmdk`;先「虚拟介质管理器」删除所有快照或「克隆为完整」;`-f vdi` |
| VMware Workstation/Fusion | `.vmdk`;**必须先合并快照**(「快照管理器」全删除)并选「单个文件」非「拆分为 2GB 文件」,否则只转换到基盘/需用 `vmware-vdiskmanager -r` 或指向 `-flat.vmdk` 的描述文件;`-f vmdk` 指向描述 `.vmdk` |
| Hyper-V | `.vhdx`;删除检查点(合并 `.avhdx`);**Gen2 = UEFI(→ firmware: uefi)、Gen1 = BIOS**;Gen2 须关闭 Secure Boot 模板差异:要 Win11+SB 则 omloader 侧 `secure_boot: true`;`-f vhdx` |
| virt-manager / libvirt / QEMU | `.qcow2` 或 raw;最直接,可同时取 `OVMF_VARS`/swtpm 状态(§4.1)。创建时选「Customize before install」→ Firmware: UEFI(`OVMF_CODE_4M`),Chipset **Q35**,磁盘 bus 先 SATA/NVMe 装 Windows 再换 virtio |
| Proxmox | 磁盘在存储后端(LVM-thin/ZFS zvol/qcow2/raw):`qemu-img convert -f raw -O raw /dev/pve/vm-100-disk-0 base.raw`(或 `qm` 导出 `vzdump` 后 `vma extract`);`BIOS: OVMF` → uefi,`SeaBIOS` → bios;efidisk0 与 tpmstate0 可一并取出作为 VARS/TPM |
| 物理盘克隆 | 不推荐(驱动/硬件差异);Windows 需 `sysprep /generalize` |

#### Linux(任意发行版)
- VM 设置:UEFI(推荐)或 BIOS;单盘;网卡/磁盘任意(virtio 最佳);显卡任意。
- 安装:标准安装即可;装 `qemu-guest-agent`(可选)。UEFI 下建议执行 `grub-install --removable`(或确保 `/boot/efi/EFI/BOOT/BOOTX64.EFI` 存在),使空 NVRAM 也能启动。`/etc/fstab` 用 UUID/LABEL 而非 `/dev/sdX`。
- 导出转换 → 放入目录,profile: linux。

#### Windows 10/11
- VM 设置:UEFI + Secure Boot(Win11 必需)+ **TPM 2.0**(VirtualBox 7 的 TPM 选项、VMware 17 的 vTPM 加密需用户口令 → **VMware vTPM 要求加密 VM,导出后 BitLocker/TPM 不可迁移,建议关 BitLocker**;Hyper-V Gen2 + vTPM;virt-manager 添加 swtpm TPM 2.0 设备);Win11 无 TPM 环境可用 `LabConfig`/`BypassTPMCheck` 注册表(用户自负)。内存 ≥ 4G、CPU ≥ 2、盘 ≥ 64G。
- 装系统:VirtualBox/VMware/Hyper-V 默认提供的 SATA/NVMe/LSI 总线可装;**装 virtio-win**(`virtio-win-guest-tools.exe` 一键装全部驱动)→ 关机 → 再决定 `disk.bus: virtio`;如懒得装驱动用 `nvme`/`sata`(性能略低)。
- 收尾:`powercfg /h off`;关闭快速启动;系统保护/还原点可保持;激活用数字许可;卸载来源虚拟化的 Guest Additions/Tools(VirtualBox GA、VMware Tools、Hyper-V 集成服务)避免与 QEMU 冲突(非必须但减少蓝屏/卡顿);BCD 无需改动。
- 导出转换;如来自 QEMU+swtpm 一并复制 `OVMF_VARS`/`tpm`。

#### macOS
- **omloader 不提供任何 macOS 或 OpenCore 内容,也不提供制作工具。** 用户自行在 QEMU 中用 **OSX-KVM + OpenCore** 制作(Apple 许可、SMBIOS 序列号等由用户自负),得到 `base.raw`(macOS 盘)+ `opencore.img`(OpenCore 盘),按 4.1 放入目录,profile: macos。VirtualBox/VMware Unlocker 制作的 macOS 盘无 OpenCore,**不保证能启动**。
- 宿主要求见 §1.3(AVX2、CPU 型号;直通显卡需 AMD Polaris/Vega/RDNA1/2)。

#### BSD(FreeBSD / OpenBSD / NetBSD)与其它
- VM 设置:UEFI 或 BIOS 皆可(OpenBSD 偏 BIOS);virtio 磁盘/网卡(FreeBSD/OpenBSD 内置);ACPI 保持启用。
- 导出转换;profile: bsd(其它老系统 profile: legacy,ide/ahci + rtl8139/e1000)。

### 4.3 放置与导入检查表
1. 复制:`base.raw` → `omloader/images/<name>/`(数据分区 `VTOYDATA`/`OMLOADER` 目录,exFAT/NTFS/ext4 均可;FAT32 因 4G 限制不行);同时放 image.yaml 与可选的 firmware/opencore。
2. (可选)`omloader import kvm-vm DISK --name N --firmware uefi|bios --profile ... [--nvram F] [--tpm-state DIR] [--opencore F]`:转换 + sha256 + 生成 image.yaml,不做深度探测(固件类型由 `--firmware` 指定;缺省时仅读 GPT/ESP 判断 uefi/bios,不挂载客户机文件系统)。
3. 自检(`omloader kvm run NAME --dry-run`):打印 plan + QEMU 命令行,检查固件/文件/空间;首次启动前按 4.1「客户机要求」核对一遍。

### 4.4 最佳实践:一个 OS 一个 base,用快照分支做变体
- **不要为同一 OS 导入多份重复镜像**(例如 Windows-office、Windows-games 各一份 base,浪费 12–18G ×N)。做**一个干净的 base**(装好驱动、更新、清理),再用 omloader 的快照分支表示不同用途:`win11 → snapshot office`(装 Office)、`win11 → snapshot games`(装游戏/显卡驱动),各自保留 current 层,切换用 `snapshot revert <label>`(§6),变体只多占 COW。
- 提醒:这些分支共享同一 NVRAM/TPM 基线,并随各自节点保存状态(§2.2);共享盘(§11)不随分支回滚。
- 例外:不同固件/profile(UEFI vs BIOS)、不同 OS 版本大换代(Win10 vs Win11)才导入新 base。
- 与 `base:` 引用其它镜像目录(开放问题 8)配合,可复用同一个 `.sqfs` 的多个 image.yaml(各自不同 `kvm.*` 配置),但快照树仍独立。

---

## 5. 运行时流程

```
TUI/CLI 选中 kvm-vm 镜像 (+snapshot)
 1 预检 preflight(internal/kvm/preflight.go)
    - /dev/kvm 存在;CPU flags: vmx|svm;AVX2(profile macos);
    - 若请求直通:IOMMU 启用(/sys/kernel/iommu_groups 非空;cmdline 缺 intel_iommu=on/amd_iommu 时给出 hint——内核 7.x 默认 AMD on,Intel 需 `intel_iommu=on` ⚠验证)
    - GPU 所在 IOMMU 组是否干净(同组其它设备列出,拒绝 ACS override 除非 allow_acs_override)
    - 内存(memory + toram 需求 ≤ MemAvailable)、store 空间(沿用 snapmgr space.go)、base 校验(沿用 verify.go sha256,可 `--no-verify` 跳过 80G 校验的长耗时!建议:首次校验结果缓存于 store,按 mtime/size 失效)
 2 快照栈:沿用 dm_ops 创建 base → … → current 的 dm-snapshot 设备 /dev/mapper/omloader-<name>;`--snapshot X`/`--ephemeral` 同现有语义
 3 状态准备:work_dir=/run/omloader/kvm/<name>;复制 node.state/OVMF_VARS.fd(缺失则从 base 模板);启动 swtpm(unix socket, --tpmstate dir=...,--ctrl type=unixio,path=...);toram 拷贝
 4 设备准备(按 display/usb/input)
    a) vfio-gpu:modprobe vfio-pci;systemd stop 本机 getty/ omloader TUI(tty1),`echo 0 > /sys/class/vtconsole/vtcon*/bind`,`echo efi-framebuffer.0 > /sys/bus/platform/drivers/efi-framebuffer/unbind`(或 simpledrm/ drm fb 解绑),`driver_override=vfio-pci` + unbind/bind;记录原驱动于 state 以便还原。AMD reset bug:reset_quirk=vendor-reset(⚠需 DKMS,payload 内不含,放 addon)/ reboot-required(退出时直接 reboot 而非 rebind)。
    b) window:启动 cage(wlroots kiosk,独占 DRM)运行 `qemu -display gtk,full-screen=on` 或 `sdl`(⚠见 §8.3 选型)
    c) [已被 §12 取代] usb devices:udev 规则+ `omloader-kvmd` 监听,经 QMP `device_add usb-host,hostbus=,hostaddr=`/`device_del` 热插拔;排除启动盘(通过 /sys/block/*/device 追溯到 USB 路径,及 loader 的 data 分区所属设备)
    d) [已废止 §12] usb controller:仅当 `toram` 生效且 store/镜像不在该控制器下时,vfio 绑定该 PCI 控制器;启动盘位于该组 → 拒绝
    e) evdev:`-object input-linux,id=kbd,evdev=/dev/input/by-id/...,grab_all=on,repeat=on,grab-toggle=ctrl-ctrl`
 5 启动 QEMU:由 omloader 生成命令行(`internal/kvm/cmdline.go`,纯函数,单测可对比 golden);`-qmp unix:...,server,nowait`、`-no-reboot`(客户机重启由 QMP 事件处理?默认允许客户机内部重启:不加)、`-name omloader-<name>,process=...`、`-serial`/`-monitor` 重定向到 /run;日志到 /var/log/omloader-kvm.log
 6 监控:omloader-kvmd 通过 QMP 订阅 SHUTDOWN/RESET/POWERDOWN/STOP/DEVICE_DELETED 事件;宿主电源键(logind/acpid 或 evdev)→ `system_powerdown`,`stop_timeout_sec` 后 `quit`;紧急热键 force_stop → `quit` + kill -9
 7 退出处理:
    - QEMU 退出后:停 swtpm;sync;保存 VARS/TPM 回 current.state(原子 rename);
    - vfio 还原(rebind 原驱动 / 重新 bind vtcon / fb),失败则 reboot;
    - 拆除 dm 设备(沿用 dm_ops cleanup);
    - 按 `exit.action`:poweroff | reboot | tui(重启 TUI 于 tty1)
```
崩溃保护:`omloader-kvm.service` 的 `ExecStopPost=` 执行还原脚本,保证即使 kvmd 崩溃也能还原 vfio/console;单 GPU 场景黑屏风险高 → 失败回退策略:30 秒内客户机没有 QMP `RESUME` 或 GPU 无输出 → 无法知晓;文档提供「通过 SSH/串口」救援与「物理电源键 4 秒」兜底,并默认 `kvm.net=user + ssh hostfwd` 不涉及宿主 ssh;宿主 sshd 可选。

### 5.1 单 GPU 直通注意
- 宿主无桌面,「卸载」只涉及 VT console + efifb/simpledrm + (如装了)amdgpu/nouveau/i915 驱动(payload 内核按需使用 `modprobe.blacklist` 或 initcall_blacklist,或干脆**宿主默认只用 efifb/simpledrm**,不加载 GPU DRM 驱动 → 直通无需 unbind 驱动,仅 fb);但 `window` 后端需要 DRM 驱动(i915/amdgpu/virtio)→ 两种模式在 preflight 里互斥地加载/不加载。
- NVIDIA:GPU 复位通常 OK;AMD 旧卡(Polaris 到 Vega)与 Navi 部分有 reset bug。
- Intel iGPU:不做(GVT-d legacy mode 太脆弱);列为非目标。
- 多 GPU(核显 + 独显)是最稳场景:核显给宿主 TUI,独显直通。

---

## 6. 快照集成

| 操作 | 磁盘 | NVRAM / TPM |
|---|---|---|
| create `<label>` | 沿用:冻结 current 的 COW,新开空 COW | 把 `current.state/` 复制到 `<label>.state/`(冻结),current 继续使用 |
| revert `<label>\|base` | 沿用 | 丢弃 current.state,从目标节点 `.state/` 复制(base → `images/<name>/firmware/OVMF_VARS.base.fd` + `tpm.base/`);`--keep NAME` 先 create |
| `--snapshot X` / `--ephemeral` | 沿用:一次性层 | 一次性复制到 /run,退出不回写 |
| delete(中间节点) | dm-snapshot VM 类拒绝(同 lxd-vm),提示 flatten | 对应 `.state/` 随节点删除 |
| flatten | 沿用:合并为新 base 或新 current | 取最终节点 `.state/` 作为新 base.state |
| export | 沿用:导出 base.raw+tree 的合成 raw | 一并导出 `OVMF_VARS.fd`、`tpm/`、`opencore.img`、`image.yaml` → 可被 `omloader import kvm-vm` 再导入 |
| 在线 | 不支持 | 不支持;运行中 CLI 拒绝(与现有一致) |

要点:state 目录小,复制用 `cp --reflink=auto`;所有对 `.state/` 的写使用 tmp + rename;`tree.json` 增加 `state: true` 标志并保证旧版本 tree 无该字段时仍可用(向后兼容)。

---

## 7. CLI / TUI / 导入变更

### 7.1 CLI(`cmd/omloader`)
```
omloader import kvm-vm DISK [--name N] [--firmware uefi|bios|auto] [--profile linux|windows|macos|bsd|legacy]
                          [--secure-boot] [--tpm none|tpm2] [--nvram FILE] [--tpm-state DIR]
                          [--opencore FILE] [--bus virtio|nvme|sata|ide] [--memory 8G] [--cpus N]
                          [--extra-disk FILE[:opts]] [--no-probe]
omloader kvm run  NAME [--snapshot X|--ephemeral] [--display vfio-gpu|window|vnc|none] [--exit poweroff|reboot|tui]
                       [--usb vid:pid ...] [--no-usb] [--toram] [--dry-run(打印 QEMU 命令行)]
omloader kvm doctor                                                               # 预检:kvm/iommu/gpu 组/usb 控制器组/cpu flags/OVMF 存在
omloader kvm devices                                                              # 列 GPU、USB 设备与控制器及 IOMMU 组,并标注启动盘
omloader boot --image NAME   # 对 kvm-vm 等价于 kvm run(boot.go L98 放宽类型;L104 isVM 判断需区分 lxd-vm / kvm-vm)
```
`omloader snapshot ...` 与 `store` 不变(按 type 处理 state 侧车)。

### 7.2 imgimport
- `Options.Kind` 增加 `kvm-vm`;import.go L141 的 switch 新分支 `importKVM`,复用 vm.go 的 `qemu-img convert -O raw` 与 `convertError`;不运行 kernel Probe;仅读分区表判断 uefi/bios(GPT+ESP → uefi,MBR → bios),不挂载客户机文件系统。
- `--profile` 缺省为 `linux`(不做 OS 探测;Windows/macOS 须显式指定)。
- `lxd-vm` 类型的 `--lxd` metadata 参数在 kvm-vm 下忽略并警告。

### 7.3 TUI(internal/tui)
- 列表 Type 列显示 `kvm-vm`(现 service.go 注释「type: lxd-vm | lxd-container | oci」需更新);Enter 启动 → 弹出「启动方式」小面板(预检结果:KVM ✓ IOMMU ✗ GPU 组 …;display 选择;USB 摘要;exit 动作),可记住默认(写回 image.yaml `kvm.*`,或 last-boot 同机制 ⚠需确认 `remember_last` 的存储)。
- 新增键位:`D` 设备页(kvm devices),`E` 编辑 kvm 配置(几个常用字段,而非完整 yaml)。
- 全屏接管:启动 QEMU 前 TUI 释放 tty;退出后由 omloader-kvm.service 按 exit.action 决定回到 TUI。

---

## 8. 打包、体积、阶段计划、测试

### 8.1 包与体积(估计,⚠需在 trixie 上 `apt-get -s install` 实测)
| 组件 | 包 | 估计增量(压缩后 cpio/squashfs) |
|---|---|---|
| QEMU 核心 | qemu-system-x86(含 qemu-system-common、seabios、ipxe-qemu 可去) | 40–60 MB(去掉不需要的 qemu-system-modules/ui-spice/block-rbd 等可再减 10–20 MB) |
| UEFI | ovmf | ≈ 6–8 MB |
| TPM | swtpm, swtpm-tools, libtpms0 | ≈ 3 MB |
| kiosk 显示 | cage + wlroots + libinput + mesa(DRI:i915/radeonsi/virgl) + qemu-system-gui(GTK/SDL) | 60–120 MB(mesa 与 GTK 最大;⚠见 §8.3) |
| VFIO 工具 | 无需额外包(sysfs 操作);`driverctl` 可选;`pciutils`、`usbutils` 已有? | <2 MB |
| 其它 | dnsmasq-base(nat 模式)、nftables | ≈ 5 MB |
| vendor-reset | DKMS 内核模块(需对 backports 内核编译) | 放 addon |

**建议:拆为两层。**
- 基础 payload(mini base 不变):不含 kvm。
- 新 add-on payload `omloader-kvm.cpio`/`kvm-addon.squashfs`(≈ 60 MB 无 GUI:仅 QEMU+OVMF+swtpm 用于 vnc/vfio;≈ 150–200 MB 带 cage/mesa),由 Ventoy 的 F6 menu 里新增 `omloader-kvm` 条目(同 initrd 追加)或在 `build-iso.sh` 增加 `--with-kvm` 开关,产出 `omloader-kvm.iso` 变体。理由:非 KVM 用户不承担 +100 MB 体积;Ventoy 启动盘也要容纳多 ISO。Debian live 13 / testing live bases:同样提供 add-on(overlay 层挂载 /usr 的 squashfs),避免动 live 镜像本体。(⚠需核对 `build/payload-extra.sh` 现有的扩展机制是否已可复用,优先复用。)
- 内核:backports 7.3 默认已含 kvm、vfio-pci、vhost-net、nvme、xhci;需确认 `CONFIG_VFIO_PCI`、`CONFIG_KVM_INTEL/AMD`、`CONFIG_INPUT_EVDEV`、`CONFIG_VFIO_PCI_VGA`、`CONFIG_VFIO_IOMMU_TYPE1` 为 m/y(Debian 内核均已为 m)。

### 8.2 分阶段
- **Phase 0**(1 周):schema + image.yaml 解析 + `kvm run --dry-run`(纯命令行生成 + golden 单测),preflight。
- **Phase 1 MVP**:Linux/Windows 客户机,`display=vnc|window(最简)`,virtio/nvme/sata,uefi+bios,swtpm,dm-snapshot 栈复用,state 侧车(NVRAM/TPM)+ snapshot 集成,exit action,可选 `import kvm-vm`,TUI 入口+预检面板,toram 拷贝。无直通。
- **Phase 2**:cage 后端定型;`omloader-devd`(udev + QMP 规则、xHCI 根口/hub 分层、端口映射、重连去抖)+ evdev + 紧急热键 + 还原兜底(§12)。
- **Phase 3**:`vfio` 显示模式(多 GPU → 单 GPU)+ 管理面板 + 宿主热键兜底,reset quirk,AMD vendor-reset add-on(§12)。(USB 控制器直通已取消。)
- **Phase 4**:macOS profile 与文档(无任何制作工具),BSD/legacy profile 校验。
- **Phase 5(可选)**:vGPU backend 抽象实现(reims-vgpu / SR-IOV / virgl venus),GPU 热点优化。
- **未来工作:可回收 COW(磁盘优化第 4 项,当前不做)**:dm-snapshot 的 COW 只增不减(discard 不回收,§10.5)。两条路线:
  - *qcow2 overlay*(backing = 内层 raw,由 QEMU 直接读写,放 store 的 ext4 上):支持 discard/`qemu-img` 压缩与 `commit`/`rebase`、在线快照(内部快照甚至可含内存状态),**但**与 omloader 现有 dm-snapshot 的快照树/flatten/export 是两套机制,tree.json 需扩展,且仅适用 kvm-vm(lxd-vm 不适用);性能略低于直接块设备,qcow2 元数据在崩溃后需 check;
  - *dm-thin*(thin pool + 快照):原生支持 discard 回收、O(1) 快照/克隆,最接近现有 dm 栈;**但**需 thin-provisioning-tools、pool 元数据管理/满池风险、对 store 文件(ext4 内 loop)上的 pool 复杂度和崩溃恢复要求高。
  - 结论:先以「清零 + 压缩 base + flatten」控制空间,待实际用户反馈 COW 膨胀再评估;评估前提是 lxd-vm 的压缩 base 实现稳定。

### 8.3 显示栈选型(待验证)
候选(无桌面全屏):
1. **QEMU `-display sdl` / `gtk` 在 `cage`(wlroots kiosk)内**:Wayland 单应用,支持 virtio-gpu/virgl 与 GTK 全屏;依赖多(mesa+wayland+libinput+seatd)但稳定。⚠推荐首选。
2. **QEMU `-display egl-headless` + 自有 KMS 呈现**:无成熟方案,否决。
3. **SDL2 kmsdrm 后端**(`SDL_VIDEODRIVER=kmsdrm`)直接在 DRM/KMS 上全屏,不需要 compositor,依赖更少(只需 libSDL2 + mesa/libdrm);qemu 的 sdl 前端能否在 kmsdrm 上正常 grab 输入/全屏需实测(⚠未验证,若可用体积更小,应作为 `kiosk: sdl-kms` 选项)。
4. VNC 本地 + 宿主 `vncviewer`(FB 直出):慢、体验差,仅作 fallback。
MVP 建议:先做 `vnc` + `window(cage)` 两种,sdl-kms 作为体积优化实验。

### 8.4 测试策略
- **单元**:命令行生成 golden(各 profile × firmware × display × usb 组合);schema 校验;state 侧车复制/rename 原子性;snapshot tree 兼容(旧 tree.json);import 固件探测(假 Runner,沿用 vm_test.go 的 Runner 模式);preflight 解析 sysfs 的 fixture(IOMMU group 树、usb 设备树、启动盘识别)。
- **集成(远程测试机,嵌套)**:远程测试主机若启用嵌套虚拟化(⚠需确认 `kvm_intel nested=1` / `kvm_amd nested=1`)则在其上 QEMU 起 omloader ISO,再在 omloader 里跑 kvm-vm:验证 Linux(Debian cloud image → raw)、Windows(无授权评估版 ISO,仅安装 + virtio 驱动检查,手动)、swtpm+OVMF SB、snapshot/revert/NVRAM 回滚、USB 热插拔(用 nested QEMU 的 `usb-host` 或 `usb-storage` 虚拟设备)、vnc/window(cage 在 `-device virtio-gpu` 下可测)、exit action。无 KVM 嵌套则回退 `-accel tcg`,仅验证流程,速度极慢。
- **手工(真机,用户执行)**:VFIO 单/双 GPU、AMD reset、USB 控制器直通、evdev 热键、macOS + OpenCore;提供 `docs/kvm-vm-hardware-checklist.md` 与 `omloader kvm doctor --report` 输出供提交。
- **CI**:`go test ./...` 覆盖纯逻辑;QEMU 集成测试放 `test/` 下 opt-in(`OMLOADER_KVM_E2E=1`)。

---

## 9. 风险与开放问题

### 风险
1. **体积**:cage+mesa 带来 100 MB+;Ventoy 盘容量/ISO 下载体验受影响 → add-on 拆分。
2. **单 GPU 直通失败导致黑屏**:AMD reset bug、efifb 解绑差异、BIOS 对 CSM/Above-4G/ReBAR 设置。缓解:默认走窗口模式,直通为 opt-in,提供 doctor、救援(串口/SSH)、电源键兜底。
3. **启动盘占 USB 控制器**:整控制器直通可能让宿主失联(键鼠/启动盘)→ 强制 toram 并拒绝同 IOMMU 组含启动盘。
4. **toram 与大 base**:Windows 80G 的 base 不可能 toram;toram 实际仅对小镜像/只拷贝 firmware + OpenCore + 引导器可行;对大 base 的「拔盘」需把镜像放在内置盘(store/images 在内部盘)。需在 UI 里明确(toram_what)。
5. **exFAT 上 `base.raw` 的 dm 设备**:沿用 lxd-vm 的 loop + dm-snapshot;80G 文件 loop 性能与 exFAT 碎片(extents.go 已有 extents 处理,⚠需确认对超大文件的行为);COW 写放大与 USB 盘寿命(Windows 写入量大)——建议数据分区/ store 在内置 SSD。
6. **Windows 激活/BitLocker**:硬件指纹变化(SMBIOS/UUID/TPM)导致重新激活 → 固定 `smbios uuid`、MAC、TPM 状态写入 image.yaml/state;快照回滚 TPM 状态一致性(已在 §2.3 处理)。
7. **macOS**:法律(Apple EULA 仅限 Apple 硬件)、版本波动、CPU 兼容(AMD 需补丁)、OpenCore 维护负担。仅文档说明,不提供工具,不承诺。
8. **安全**:裸机 root 下执行客户机,VFIO 设备 DMA 隔离依赖 IOMMU;`allow_acs_override` 默认禁并警示。
9. **QEMU 版本**:trixie qemu 10.x;macOS/Windows 11 的某些行为随版本变化,CI 固定版本。
10. **与 lxd-vm 概念混淆**:`lxd-vm`「VM 仅指格式,不虚拟化」vs `kvm-vm` 真虚拟化 → 文档与 TUI 列表加明确标签(如 `kvm-vm (QEMU)`)。

### 开放问题(需决策)
1. add-on 机制:Ventoy 多 initrd 追加 vs 独立 ISO 变体 vs live 的 squashfs overlay?(需看 `build/payload-extra.sh`、`build/ventoy_grub.cfg` 现有做法,我未逐行核实。)
2. `window` 后端选型:cage+GTK vs SDL-kmsdrm 实测结果。
3. 是否接受 `--ephemeral`/`--snapshot` 下 NVRAM/TPM 也丢弃(默认建议:丢弃)。
4. 手工复制的镜像缺 sha256 时:跳过并警告,还是首次启动时计算并写回(80G 耗时长)?建议前者。
5. 默认网络:user(slirp,无需宿主配置,性能一般)vs nat(桥 + dnsmasq + nft,需 payload 增加包)?MVP 取 user。
6. 默认 `exit.action`:建议 `tui`(安全)还是 `poweroff`(“电脑式体验”)?建议默认 `tui`,可在 boot.yaml 调整。
7. (已决)不分发 OpenCore/virtio-win/macOS,也不提供下载或打包助手;文档仅指路。
8. 在 `lxd-vm` 保留「kexec 原生」的前提下,是否允许同一 `base.raw` 被两个镜像目录共享?建议:允许 `base:` 引用其他镜像目录的文件(hardlink/reflink 在 exFAT 不可用 → 复制或 `base: ../<other>/base.raw` 引用),优先实现 `base` 路径可引用其他镜像。
9. ⚠需确认的代码点:`tree.json` 节点结构能否承载 state 侧车;`image.schema.json` 的类型分派写法;`remember_last` 存储格式;`store` 在 exFAT 上 COW 文件的预分配策略对 `.state/` 小文件是否适用。

---

## 10. 资源分配与性能(资源分配与性能)

> 说明:本节为新增章节;§3 中 `kvm.cpu/memory/disk/net` 的 `auto` 值均按本节算法解析。编号放在文末以免改动前文引用。

### 10.1 原则
1. VM 是宿主上**唯一的工作负载** → 默认「几乎全部硬件给客户机」,宿主只留最小保留量(reserve)。
2. 全部默认 `auto`,启动时探测并算出**具体数值**,打印/在 TUI 展示;用户可在 image.yaml(每镜像)或 boot.yaml(宿主级默认)覆盖。
3. **只钳制不超卖**:CPU/内存请求超过可用时 clamp 并警告(或 `--strict` 拒绝);不做内存超卖/balloon(默认)。
4. 所有对宿主的调优(governor、THP、hugepages、IRQ 亲和)记录原值到 `/run/omloader/kvm/<name>/restore.json`,退出/崩溃后由 `ExecStopPost` 还原(§5)。

### 10.2 新增配置字段
image.yaml(镜像级,`kvm.resources`;`cpu.*`/`memory` 等旧字段保留为别名):
```yaml
kvm:
  resources:
    cpu:
      vcpus: auto               # auto|N|"max"  auto = 宿主逻辑线程数 − reserve
      reserve_threads: auto     # auto = 2(≥8 线程) / 1(4–7) / 0 且警告(≤3 线程)
      topology: host            # host|flat   host = 照搬 sockets/cores/threads,SMT 对保持成对
      pinning: auto             # auto|none|[{vcpu: 0, host: 2}, ...]
      emulator_pin: reserve     # QEMU 主线程/iothread 放在 reserve 线程上
      model: auto               # auto = profile 决定(host / macOS 指定型号)
      hybrid: p_only            # Intel 混合核: p_only|all|pcores_first
      governor: performance     # performance|keep|powersave
      cstate_limit: none        # none|c1(写 /dev/cpu_dma_latency=0,低延迟)
      sched: {rt: false}        # vCPU 实时优先级(默认关,避免饿死宿主 IRQ)
    memory:
      size: auto                # auto|"24G"|"90%"
      reserve: auto             # 见 10.4 公式
      hugepages: auto           # auto|1G|2M|thp|off
      prealloc: auto            # auto = hugepages 或 size ≤ 可用*0.8 时 on
      lock: auto                # mlock:直通(VFIO)时必须;auto 跟随 gpu/usb.controller
      numa: auto                # auto|none|node:N|interleave
      balloon: false
    io:
      iothreads: auto           # auto = min(4, 磁盘数×2) ,放 reserve 线程
      queues: auto              # = min(vcpus, 8)
      limits: {iops: 0, bps: 0} # 0 = 不限(用户可选限速,QEMU throttle-group)
    net: {vhost: auto, queues: auto}
    limits:                     # 用户硬上限(可选,均为 clamp)
      max_vcpus: 0
      max_memory: 0
```
boot.yaml 宿主级默认(同名,优先级:CLI 参数 > image.yaml > boot.yaml > 内置默认):
```yaml
kvm:
  resources:
    cpu: {reserve_threads: auto, governor: performance, restore_governor: true}
    memory: {reserve: auto, hugepages: auto}
    strict: false               # true: 无法满足 → 拒绝启动而不是 clamp
```

### 10.3 CPU
- **默认 vCPU** = `host_threads − reserve_threads`。reserve 取最后一个物理核的整对 SMT 线程(即线程 `N-2,N-1`;而非随机线程),保证 SMT 对完整;宿主 TUI/kvmd/QEMU I/O 线程跑在其上。
- **拓扑**:读取 `/sys/devices/system/cpu/cpu*/topology/{physical_package_id,die_id,core_id,thread_siblings_list}` 与 cache `shared_cpu_list`;`-smp sockets=,dies=,cores=,threads=` 与宿主一致(Windows 对非常规拓扑敏感,`topology: host` 默认;奇数线程数时 `threads=1` 回退)。单 socket 宿主一律 `sockets=1`。
- **CPU 型号**:`-cpu host,migratable=off`(+`kvm-pv-*`);例外由 profile 决定:macOS 用 `Haswell-noTSX`/`Penryn` + 显式 flags(§3.1),且 AMD 宿主有额外限制;Windows 11 加 Hyper-V enlightenments(见 10.8)。
- **pinning(auto)**:vCPU i ↔ 宿主线程 i,SMT sibling 作为客户机 sibling(vcpu 2k,2k+1 ↔ 同一物理核);通过 QMP `query-cpus-fast` 取 vCPU 线程 TID 后 `sched_setaffinity`(无需 libvirt)。`pinning: none` 让宿主调度器自由处理(vCPU>物理线程或用户想保留灵活性时)。
- **AMD**:按 L3 共享域(CCD/CCX)分组;vCPU 数 ≤ 单 CCD 时优先落在**同一 L3 域**,多 CCD 时按 CCD 对齐并把拓扑 `dies`/cores 对应暴露;内存按 NUMA(NPS 设置)就近。
- **Intel 混合核(P/E)**:读 `cpu_capacity`/`/sys/devices/cpu_core|cpu_atom/cpus` 区分。默认 `hybrid: p_only`:vCPU 仅 P 核线程(游戏/Windows 调度行为更可预期,客户机不具备 Thread Director 感知);E 核留给宿主与 QEMU 线程(reserve 优先取 E 核,更省)。`all` = 全给,但提醒客户机看到对称核而实际性能不一。`pcores_first` = P 核 + 剩余 E 核。
- **isolcpus / nohz_full / rcu_nocbs**:运行时无法设置 → 属于内核命令行。提供两种途径:(a) 文档 + `omloader kvm doctor` 输出建议值(`isolcpus=managed_irq,domain,2-15 nohz_full=2-15 rcu_nocbs=2-15 irqaffinity=0-1`);(b) Ventoy F6 菜单与 `ventoy_grub.cfg` 增加一条「omloader KVM 性能模式」条目,自动按探测追加(⚠探测需在启动前,故 grub 里只能提供固定模板,不如在 boot.yaml 中记录 `kernel_cmdline_extra`,现有字段 defaults.yaml `boot.kernel_cmdline_extra` 可复用)。**运行时替代**:cpuset cgroup(`/sys/fs/cgroup`)把宿主所有进程/IRQ 迁到 reserve 线程(`irqbalance` 不装;`/proc/irq/*/smp_affinity_list` 写 reserve)——效果接近 isolcpus 的 domain 隔离,无需重启,默认开(`cpu.irq_steer: true`)。
- **governor**:`performance`(intel_pstate/amd-pstate 下为 `performance` + EPP `performance`),保存并在退出恢复;`cstate_limit: c1` 可选(降低唤醒延迟,代价是功耗/发热,笔记本默认 none)。
- **SMT**:不关闭宿主 SMT(`nosmt` 会丢吞吐),只关心拓扑一致。
- vCPU 数 > 宿主线程:拒绝(clamp);= 全部线程且 `reserve=0`:允许但警告(宿主 I/O 与 vCPU 争用)。

### 10.4 内存
- **公式**(单位 MiB):
  `reserve = base_os + toram + qemu_overhead + page_cache`
  - `base_os` = 600(无 GUI)/ 1100(cage/window 后端:cage+mesa);
  - `toram` = 实际拷到 tmpfs 的大小(live root + 被 toram 的 firmware/opencore 等;**大 base 不会 toram**,见 §9 风险4);
  - `qemu_overhead` = 300 + 8·(客户机 GiB)(页表、设备模型、vhost、iothread;VFIO 另 +64);
  - `page_cache` = 128(宿主 I/O 用 `cache=none` 绕过缓存,所以只留少量)。
  `size = MemAvailable_at_start − reserve`,向下取整到 1 GiB(hugepages 1G 时取整数 GiB;2M 时 2 MiB)。并 `min(size, limits.max_memory)`;下限 1 GiB,否则拒绝。
  经验值:16 GiB 宿主约给客户机 14 GiB 左右;8 GiB 宿主 + toram 400MB → ≈6 GiB。
- **hugepages**:
  - 1G:必须启动时在内核命令行预留(`hugepagesz=1G hugepages=N default_hugepagesz=...`),或运行时尽早 `echo N > /sys/kernel/mm/hugepages/hugepages-1048576kB/nr_hugepages`(碎片化时可能分配不足;在 omloader 启动后立刻申请成功率高,因为宿主内存几乎空闲,**这是本场景的优势**:启动早期、无桌面)。
  - `auto`:宿主 `pdpe1gb` 且客户机 ≥ 8 GiB → 先试 1G(运行时),成功率 <100% 则**回退到 2M**(compaction `echo 1 > /proc/sys/vm/compact_memory` 后再试)→ 仍不足则 `thp`(`transparent_hugepage=madvise` + `-mem-prealloc` 时 `madvise`)。回退结果显示在 TUI。
  - 直通(VFIO)场景强制 `prealloc + lock`(IOMMU 需固定页)。
  - 非直通、非大页:默认 `prealloc: off`(启动更快),`on` 可避免客户机内运行期换页延迟。
- **NUMA**:读 `/sys/devices/system/node`;多节点宿主:vCPU 与内存按节点绑定(`-object memory-backend-ram/file,policy=bind,host-nodes=`,`-numa node,cpus=...`),客户机跨节点才暴露 NUMA 拓扑;单节点跳过。GPU/NVMe 直通优先选与设备同 NUMA 节点的核与内存(`/sys/bus/pci/devices/*/numa_node`)。
- **balloon**:默认 off(直通下本不可用,且我们独占机器)。
- **macOS**:对大页不敏感;内存需 ≥ 4 GiB;`-m` 勿超 CPU 型号 SMBIOS 允许(OpenCore 通用 SMBIOS 一般 ≤ 128 GiB,OK)。
- **Windows**:`Hyper-V enlightenments` 下 `hv-vapic/hv-tlbflush` 等降低内存虚拟化开销;大页 + 预分配可显著降低游戏掉帧。

### 10.5 磁盘 I/O
- 链路:`virtio-blk/scsi` → QEMU → dm-snapshot 设备(`/dev/mapper/omloader-<name>`)→ loop(base.raw 与 COW)→ 宿主 fs(exFAT/ext4)→ USB/SSD。**性能瓶颈通常在底层介质与 dm-snapshot COW 的写放大,而非 QEMU。**
- 默认参数:`-blockdev driver=host_device,cache.direct=on,aio=io_uring(宿主内核 ≥5.6,默认;失败回退 native),discard=unmap` + `-device virtio-blk-pci,iothread=io1,num-queues=<vcpus,≤8>,packed=on`(Linux/Windows 装好 virtio)。每块盘一个 `iothread`,**亲和到 reserve 线程**。`cache=none`(O_DIRECT);dm 设备本身不被 page cache 双缓存,loop 设备则需 `losetup --direct-io=on`(⚠需确认现有 dm_ops 创建 loop 时是否开启 direct-io,未核实;若未开启,会与宿主页缓存叠加并占用保留内存)。
- 不支持 virtio 的客户机(macOS、Windows 安装期):`nvme`(也能 iothread)或 `ahci` + `ide` 回退;性能较低,docs 说明。
- **discard**:dm-snapshot(COW 的 persistent 类型)对 discard 的支持有限——trim 会被忽略或仅标记异常;默认 `discard=unmap` 传给 dm 设备,**不假定回收空间**(⚠行为需实测)。后果:COW 文件只增不减;`snapshot flatten` / 新建 current 层才能回收。对 exFAT 全分配 COW 更无意义。默认 `discard: ignore` 更安全,提供开关。
- **COW 容量/chunk**:性能敏感项:chunk size 越大(256K–1M)顺序写越好;Windows 大量小写时 4K–16K。默认沿用 dm_ops 的值,新增可选 `kvm.resources.io.cow_chunk`(⚠需核对 dm_ops 参数)。
- **限速**:`io.limits` 默认 0;用户可设 iops/bps 防止把 USB 盘打爆(throttle group)。
- **NVMe/整盘直通(可选)**:`kvm.disk.passthrough: {device: /dev/nvme1n1 | pci: 0000:03:00.0}`:
  - 块设备直给(`host_device`,不经 dm)仅用于**数据盘**,或系统盘「裸盘模式」(失去快照);
  - PCI 直通整个 NVMe 控制器(VFIO)→ 接近原生性能,客户机可装 Windows 到整盘并与 omloader 无关;
  - **警告**:禁止选择含 omloader 启动盘/store/images 所在设备;preflight 校验(用 `lsblk`+mount 表)并拒绝;需二次确认(TUI 键入设备名)。
  - 该模式下不能快照(image.yaml `snapshots.mode: none`,新增值需在 schema/snapmgr 处理 ⚠)。

### 10.6 网络
- 默认 **user(slirp)**:零配置,宿主不需 bridge/nft,适合 MVP;性能 ~1–3 Gbps 级且无入站,仅 `hostfwd`。
- **性能默认(Phase 2+)**:`nat`:宿主 `br-omloader` + dnsmasq(DHCP/DNS)+ nftables masquerade,`virtio-net` + **vhost-net**(`/dev/vhost-net`,内核态数据路径)+ `mq=on,queues=vcpus` + `packed=on`;可达近线速。客户机对局域网不可见(NAT)。
- **bridge**:把宿主物理网卡 enslave 到 bridge,客户机同局域网(最像真机)。宿主 IP 配置在 bridge 上(无桌面,仅 TUI/下载用)。Wi-Fi 无法桥接 → 回退 nat。
- **macvtap**(`mode=bridge`):无需 bridge,性能接近;缺点宿主与客户机互不可达(无需时可忽略)。
- **VFIO 网卡直通**:`net.mode: passthrough-nic` + `net.device: 0000:..`;原生性能 / SR-IOV VF 最佳;宿主失去该网卡(需另一网卡/或仅此 VM 用网)。preflight:不得是宿主当前唯一的上联网卡,除非 `--force`。
- 默认选择规则:`auto` → 有有线网卡 → `nat`(装了 dnsmasq 时,否则 `user`);MVP 固定 `user`。
- 模型:Linux `virtio-net`;Windows 装驱动后 `virtio-net`(安装期 `e1000e`);macOS `vmxnet3`;`mtu: auto`。

### 10.7 GPU / USB / 中断
- **GPU 直通**:`-device vfio-pci,host=...,x-vga=on|off,multifunction=on`,音频函数同组一起;启用 **Resizable BAR**(宿主 BIOS 开启时客户机自动利用;`x-pci-...`无需改动),QEMU `-machine q35,kernel-irqchip=on`(MSI/MSI-X 在内核 irqchip 中处理,性能与低延迟);`vfio-pci` `disable_idle_d3=1` 仅在需要时。NVIDIA 在 Windows 需 `kvm=off` 隐藏(旧驱动)与 `hv_vendor_id`;macOS 直通走 §1.3 限制。
- **USB 性能**(见 §12.2):逐设备 `usb-host` 经 `qemu-xhci`;大带宽设备挂根口,`usb-hub` 仅全速;不做整控制器直通。evdev 键鼠输入延迟低于 USB 重定向。
- **中断**:vCPU pinning 后,将宿主中断(网卡、NVMe、USB)`smp_affinity` 移至 reserve 线程;直通设备的 MSI 由 VFIO 绕过宿主,不需要特别处理;可选 `posted interrupts`(Intel PI / AMD AVIC)—`kvm_amd avic=1`/`kvm_intel enable_apicv` 默认已启或可 modprobe 参数配置(`doctor` 报告状态)。
- **时钟**:`-cpu host,+invtsc`(宿主 TSC 稳定时;需 `-machine ...,kernel-irqchip`),Linux 客户机 `kvm-clock`(默认),Windows 使用 `hv-time`/`hv-stimer`+`hv-reenlightenment`;`-rtc base=localtime`(Windows,可配 `rtc: utc|localtime`,profile 决定)。
- **Hyper-V enlightenments(windows profile 默认)**:`hv-relaxed,hv-vapic,hv-spinlocks=0x1fff,hv-vpindex,hv-runtime,hv-synic,hv-stimer,hv-time,hv-tlbflush,hv-ipi,hv-frequencies,hv-reenlightenment,hv-crash,hv-avic`(精确集合随 QEMU 版本 ⚠;golden 测试固定);`hv-passthrough` 作为 `hyperv: passthrough` 选项。

### 10.8 自动探测算法与校验
```
detect():
  cpu   = parse sysfs topology (packages, dies, cores, threads, L3 sharing, P/E)
  mem   = /proc/meminfo MemAvailable (启动时,toram 完成后)、hugepages 状态、NUMA 节点
  devs  = lsblk/PCI/USB 枚举(用于 passthrough/io 校验)
plan(image, boot.yaml, cli):
  1. 解析优先级 CLI > image.yaml > boot.yaml > profile 默认 > 内置 auto
  2. reserve_threads / memory.reserve 按 10.3 / 10.4
  3. vcpus = clamp(vcpus, 1, host_usable_threads); hybrid 过滤;topology 对齐
  4. memory = clamp(size, 1GiB, MemAvailable − reserve) ∧ ≤ limits.max_memory
  5. hugepages 尝试 → 回退链;失败项记录 notes
  6. 校验:profile 约束(macOS: AVX2、vcpus 为 2 的幂/或 cores 整除、≤ 64)、Windows 家庭版 ≤ 64 vcpu 提示、VFIO ⇒ lock+prealloc 内存可用、
        pinning 冲突(同一线程被两个 vCPU 使用)、直通设备/启动盘冲突
  7. 输出 Plan{vcpus, topology, pins, memory, hugepage_kind, numa, iothreads, net, notes[], clamped[]}
     - 超出 → clamp + 警告;strict → 拒绝并给出能运行的最大值
     - Plan 写入 /run/omloader/kvm/<name>/plan.json 供 TUI/日志/`kvm run --dry-run` 展示
```
纯函数 `plan(Detected, Config) Plan`,以 sysfs fixture 单测(含:4C8T、8C16T Intel 混合 P/E、双 CCD Ryzen、双路 NUMA、8GiB 低内存、toram)。

### 10.9 用户可设的限制与默认
| 项 | 默认 | 用户可设 | 说明 |
|---|---|---|---|
| vCPU | 线程 − reserve | `vcpus`/`max_vcpus`/`%` | 钳制 |
| 内存 | MemAvailable − reserve | `size`/`max_memory`/`%` | 钳制,最低 1G |
| 大页 | auto 回退链 | 1G/2M/thp/off | |
| 磁盘 I/O | 不限 | `io.limits.iops/bps` | throttle group |
| 网络 | user→nat | `net.mode`、带宽限制可选(`tc`/QEMU rate) | |
| CPU 时间 | 不限(独占) | 仅 `sched.rt`/`governor` | 不做 CPU quota |
| 磁盘大小 | 镜像标称 | 制作时决定 | 之后需在其它机器 `qemu-img resize` + 客户机扩分区 |

**TUI 展示**:启动面板列出(`Plan` 摘要):`vCPU 14/16(P 核 8C16T,保留 线程 14-15,已 pin)· 内存 26.0/32 GiB(1G 大页 ✓)· 盘 virtio-blk×1 iothread · 网络 nat+vhost · governor performance`;clamp/回退以黄色提示;可按 `R` 临时修改(CPU/内存滑杆,写回 image.yaml 或仅本次)。

### 10.10 温控 / 电源
- 启动前:governor→`performance`(intel_pstate `no_turbo` 保持开启即允许 turbo;笔记本可选 `balanced` 并写入 boot.yaml);EPP→`performance`;如 `cstate_limit: c1` 则持有 `/dev/cpu_dma_latency`。
- 监控:kvmd 读取 `/sys/class/thermal`/`hwmon`,超阈值(默认 95 °C 持续 30 s)仅**警告到日志/TUI(无 TUI 时无处显示 → 写 `omloader-kvm.log`)**,不自动关机(用户可 `thermal.action: warn|powerdown`)。
- 退出/崩溃还原:governor/EPP/`no_turbo`、`cpu_dma_latency` fd 关闭、IRQ affinity、cpuset 归并、THP/hugepages(释放 `nr_hugepages=原值`)、`transparent_hugepage` 原值、vfio→原驱动(§5)。restore.json 保证幂等;`exit.action = poweroff|reboot` 时多数还原无意义但仍执行(尤其 `tui`)。
- 电池(笔记本):`power.on_battery: warn`(默认只提示)。

### 10.11 对前文的影响
- §3 schema:`kvm.cpu/memory/disk/net` 作为 `kvm.resources.*` 的别名保持兼容;`snapshots.mode: none` 新值用于整盘直通。
- §5 preflight 增加 `plan()`;设备准备前先做资源整备(hugepages/cpuset/governor),退出时逆序还原。
- §8.2 阶段:Phase 1 仅 `vcpus/memory auto + topology host + virtio iothread + user net + governor`;Phase 2 pinning/IRQ steer/nat+vhost/P-E 核;Phase 3 hugepages 1G/NUMA/NVMe & NIC 直通;`doctor` 输出内核命令行建议贯穿各阶段。
- §9 新增风险:① hugepage 运行时分配失败 → 已有回退链;② reserve 取太小导致宿主(TUI/kvmd)卡顿 → 默认保留 1 物理核;③ 整盘直通误选宿主盘 → 严格校验+确认;④ governor 未还原导致宿主 `tui` 下耗电 → ExecStopPost;⑤ dm-snapshot discard 行为未验证;⑥ loop direct-io 状态未核实。

---

## 11. 宿主磁盘共享(宿主磁盘共享)

> 决策:宿主上的其它磁盘/分区**在宿主侧挂载,再以「共享」方式给客户机**(virtiofs 默认,SMB 兜底),**不**默认做块设备直通。块/NVMe 整盘直通保留为高级可选项(§10.5 末尾,`kvm.disk.passthrough`),默认关闭、需二次确认,且与共享互斥(同一块盘不能既直通又共享)。

### 11.1 目标与非目标
- 目标:客户机可读写宿主机上现有的数据盘(Windows NTFS 数据盘、exFAT 移动盘、Linux ext4/xfs/btrfs 数据盘),无需克隆、无需整盘直通,宿主仍保持对盘的控制(可安全卸载、可快照 VM 而不影响共享数据)。
- 非目标:共享 omloader 自身存储(boot stick、`images/`、`store.img`、OMLOADER 分区、cache)的可写访问;客户机直接对宿主 fs 做块级操作(chkdsk/格式化/BitLocker 解锁);APFS 可写、BitLocker 盘自动解锁。

### 11.2 发现与过滤(`internal/kvm/hostdisks.go`;可复用 `internal/boot/hostdisks.go`⚠我未读其内容,仅见文件名存在,优先复用其枚举逻辑)
```
discover():
  1. lsblk -J -b -o NAME,KNAME,PATH,TYPE,FSTYPE,LABEL,UUID,PARTUUID,SIZE,RO,RM,MOUNTPOINTS,PKNAME
  2. 排除(硬规则,不可被 include 覆盖):
     - omloader 启动盘(同一 PKNAME 的所有分区):识别依据 loader 的 data 分区 / ISO 所在设备 / /mnt/images、/mnt/snap 的挂载源
     - 持有 base.raw、store.img 的设备(包含 images 目录所在 fs 与 store 文件所在 fs)、OMLOADER 标签分区、cache 路径所在设备
     - 已被使用:已有 mountpoint(非本模块挂的)、dm/loop/swap 成员、被 vfio-pci 绑定的控制器下的盘、被设置为 `disk.passthrough` 的设备、其它 kvm-vm 正在运行/持有的共享
     - 类型:swap、LVM/RAID/LUKS 成员(未打开的 crypto_LUKS 仅列出并标注「已加密,需先解锁」,MVP 不处理)、EFI ESP(`vfat` + PARTTYPE=ESP,默认隐藏,可 include)
     - 只读媒体(光盘)可共享为 ro
  3. 其余:按 fstype 选择挂载器(见 11.3),挂载点 `/run/omloader/share/<label>`;label 为空用 UUID 前 8 位;重名追加 `-2`;名称 sanitize 为 `[A-Za-z0-9._-]{1,31}`(SMB 共享名与 virtiofs tag 同样适用)
```
- 发现时机:`kvm run` 的 preflight;TUI 启动面板展示「将共享的磁盘」清单(可逐项勾选);USB 磁盘热插拔(udev)在运行中是否自动加入共享:默认**不**,只提示(避免未经确认暴露)。`kvm devices` 同时列出可共享盘及被排除原因。

### 11.3 宿主挂载(按文件系统)
| fs | 驱动(trixie) | 默认模式 | 说明 |
|---|---|---|---|
| ntfs | 内核 `ntfs3`(内核 7.x 已稳定,首选)或 `ntfs-3g`(FUSE,兼容性更好、慢) | rw(干净)/ ro(脏、休眠、快速启动) | 挂载前 `ntfsfix -n`/ntfs3 的 dirty 位检测;`hiberfil.sys` 存在且卷处于休眠 → ro + hint「在 Windows 里完全关机(关闭快速启动)」。**绝不使用 `ntfsfix -d`/`force` 清脏位**(默认)。 |
| exfat | 内核 `exfat` | rw | dirty 位置位 → ro 并提示;exfat 无 unix 权限 |
| vfat | 内核 `vfat` | rw | 4G 文件限制;ESP 默认隐藏 |
| ext4/xfs/btrfs | 内核 | rw | 有 journal 的 fs 若需 recovery 且卷是外部 → 先 `ro,norecovery`?默认直接 rw 让内核重放日志;`btrfs` 子卷:挂默认子卷,可选 `subvol=` |
| HFS+ | 内核 `hfsplus`(无日志时 rw;带 journal 的 macOS 盘强制 ro) | ro | ⚠ 内核行为需实测 |
| APFS | trixie 官方仓库无稳定内核/FUSE 驱动(`apfs-fuse`/`linux-apfs-rw` 为第三方,⚠需核实 trixie 有无) | **跳过** | 仅列出并提示「请用 macOS 客户机直接访问,或用直通」 |
| bitlocker/LUKS | 未解锁 | 跳过 | 后续:`cryptsetup open` 交互式解锁(非 MVP) |
| 其它 | — | 跳过 | |
- 挂载选项:`nodev,nosuid,noexec(可配 exec: true),noatime`;NTFS(ntfs3):`windows_names,uid=,gid=,umask=`(见 11.7 的权限映射);exfat:`uid,gid,fmask,dmask`;只读 `ro`。
- 挂载动作在宿主、`/run/omloader/share/...`(tmpfs 下的空目录),VM 退出后按相反顺序卸载;失败重试 `umount -l` 前先 `sync` 并告警。

### 11.4 传输方式
| 客户机 | 默认 | 备选 |
|---|---|---|
| Linux | **virtiofs** | SMB(跨虚拟化兼容性用) |
| Windows 10/11 | virtiofs(装 virtio-win 的 `viofs` 服务 + **WinFsp**,均由用户提供)→ 盘符 | **SMB**(无需客户机软件;默认回退) |
| macOS | **SMB**(Finder `smb://`) | — (macOS 无 virtiofs 驱动) |
| BSD/其它 | SMB(FreeBSD 有 virtiofs,但生态不稳)/ 否则不提供 | — |
| 9p | **不使用**(性能、语义缺陷多,Windows/macOS 无支持) |

`transport: auto` 的选择规则:profile=linux→virtiofs;windows→若 image 声明 `guest.viofs: true`(用户已装驱动)则 virtiofs,否则 smb;macos/bsd/legacy→smb。

#### 11.4.1 virtiofs
- 守护进程:`virtiofsd`(Debian trixie 有 `virtiofsd` 包,Rust 实现;⚠版本、是否 `--sandbox namespace` 在无 systemd/cgroup 的最小系统下可用需实测;在 initramfs 环境里 `--sandbox none` + 以非 root 运行不现实,默认 `namespace`,失败回退 `chroot`,再回退 `none` 并警告)。
- **每个 VM 一个 virtiofsd 进程 per share**(virtiofsd 一个实例导出一个根目录),N 个共享 = N 个 `vhost-user-fs-pci` 设备,每个带 `tag=<share>`。备选方案「一个根目录下聚合所有挂载点」(`/run/omloader/share/` 作为单一 share,子目录为各盘)更省进程且客户机只挂一次;但 virtiofsd 不跨挂载点(默认,`--announce-submounts` 可暴露子挂载,⚠需实测各子 fs 的 fsid/inode 行为)。**决策:默认「聚合」(1 个 share,tag=`omloader`,子目录=各盘 label);`shares.layout: per-disk` 可切换为每盘一个 tag**(Windows viofs 对单 tag 映射一个盘符,per-disk 在 Windows 下更直观,所以 windows profile 默认 per-disk)。
- QEMU:`-object memory-backend-memfd,id=mem,size=<mem>,share=on -numa node,memdev=mem`(virtiofs 要求共享内存;与 §10.4 hugepages 的 `memory-backend-file` 合并:有大页时使用 hugetlbfs 后端并 `share=on`)+ `-chardev socket,id=vfs0,path=/run/omloader/kvm/<name>/vfs0.sock -device vhost-user-fs-pci,chardev=vfs0,tag=omloader`。
- 缓存:`--cache=auto`(默认)/`never`(见 11.6)。`--allow-mmap`(Windows 需要)。`--posix-acl`/xattr 选项不启用(NTFS/exFAT 不支持)。
- 影响:virtiofs 要求 `kernel-irqchip`/共享内存后端,**与 `-mem-prealloc`、NUMA 绑定共用同一个后端**,需在 cmdline 生成中统一处理(Plan.memory.backend)。

#### 11.4.2 SMB(Samba)
- 宿主 `smbd`:**专属实例**,`-s /run/omloader/kvm/<name>/smb.conf`,不依赖 `nmbd/winbind`,不启 systemd 服务;配置要点:
  ```
  [global]
    interfaces = 127.0.0.1   # user 模式:仅回环;nat 模式:仅 br-omloader 的网关 IP(10.9.0.1)
    bind interfaces only = yes
    smb ports = 445
    server min protocol = SMB2_10       # 禁 SMB1;macOS/Win10+ 均支持 SMB2/3
    map to guest = never
    security = user
    passdb backend = tdbsam:/run/omloader/kvm/<name>/passdb.tdb
    load printers = no
    disable netbios = yes
    smb encrypt = desired               # 本地回环上可关
    log level = 1
  [<share>]
    path = /run/omloader/share/<label>
    read only = yes|no
    force user = root? 见 11.7 (默认以特定 uid 运行,而不是 root)
    valid users = omloader
  ```
- **user(slirp)模式**:QEMU `-netdev user,...,guestfwd=tcp:10.0.2.4:445-tcp:127.0.0.1:445` 把客户机访问 `\\10.0.2.4\<share>` 转发到宿主回环上的专属 smbd(⚠`guestfwd` 的 `tcp:` 形式需实测;内置 `-netdev user,smb=DIR` 只能导出**单个目录**且只读/读写二选一、固定共享名 `qemu`,不能满足多盘,故仅作备用——用户若只共享一个目录可直接用)。 Windows 访问 `\\10.0.2.4\<share>`;macOS Finder `smb://10.0.2.4/<share>`。
- **nat/bridge 模式**:smbd 只监听 `br-omloader` 网关 IP(例如 `10.9.0.1`),nftables 限制 445 仅来源于该桥;`bridge`(客户机在 LAN)模式下 **不开放 SMB**(避免暴露到局域网),此时改用 virtiofs 或要求用户切到 nat(preflight 报错并提示)。
- 认证:随机一次性密码,每次启动生成,写入 `smb.passwd`,在 TUI 面板与 `kvm run` 输出一次性展示(或可选 `shares.smb.password: fixed|random|guest`);客户机若需自动连接可通过 `qemu-guest-agent`/用户自行保存凭据。`guest` 仅限回环/桥 + ro,作为易用选项,默认关。
- 包:`samba`(smbd + 依赖)体积较大(见 11.8),只装 `samba-libs`+`smbd`;避免全套 `samba` 的 AD 组件。

### 11.5 配置
boot.yaml(宿主级,在 `kvm.*` 下新增):
```yaml
kvm:
  shares:
    mode: auto                 # auto | list | off
    layout: auto               # auto(按 profile) | merged | per-disk
    default_access: rw         # rw | ro   (脏/休眠/未知 fs 自动降为 ro)
    include: []                # 例: [{label: DATA}, {uuid: 1A2B-3C4D}, {fs: ntfs}, {path: /dev/sdb1}]
    exclude: []                # 例: [{label: BACKUP}, {fs: vfat}]   (硬排除规则仍然先生效)
    list:                      # mode=list 时:显式条目
      - {match: {label: DATA}, name: data, access: rw}
    mount_root: /run/omloader/share
    ntfs_driver: ntfs3         # ntfs3 | ntfs-3g
    exec: false                # 挂载是否允许执行
    hotplug: prompt            # prompt | ignore  (运行中新插入磁盘)
    smb: {password: random, protocol_min: SMB2_10}
    virtiofs: {sandbox: namespace, cache: auto, daemon_threads: 2}
```
image.yaml(每 VM 覆盖,`kvm.shares`):
```yaml
kvm:
  shares:
    mode: inherit              # inherit | auto | list | off
    transport: auto            # auto | virtiofs | smb | none
    layout: inherit            # merged | per-disk
    tag: omloader              # virtiofs tag(merged 模式);per-disk 下为各盘 name
    default_access: inherit    # 覆盖 ro/rw
    only: []                   # 仅这些共享(按 name/label/uuid);空=按宿主策略
    except: []
    access: {data: ro}         # 按共享 name 指定访问
    guest:
      viofs: false             # Windows 是否已装 viofs+WinFsp(决定 auto 传输)
      mount: auto              # 仅 Linux:通过 qemu-ga/cloud-init 风格自动挂载? 默认 none,见 11.6
```
默认值(按 profile):
| profile | mode | transport(auto) | layout | access |
|---|---|---|---|---|
| linux | auto | virtiofs | merged | rw |
| windows | auto | smb(`guest.viofs` 为真则 virtiofs) | per-disk | rw |
| macos | auto | smb | per-disk | ro(默认保守,可改 rw) |
| bsd/legacy | off | smb | — | ro |
**安全默认**:首次对某磁盘启用 rw 共享需 TUI/CLI 确认一次(记住决定到 `store` 下 `shares-consent.json`,按 fs UUID);无交互(`--yes`)时降为 ro。

### 11.6 客户机侧
- **Linux**:
  ```
  mount -t virtiofs omloader /mnt/host              # merged 模式:/mnt/host/<label>/...
  # /etc/fstab
  omloader  /mnt/host  virtiofs  defaults,nofail  0 0
  # per-disk
  data  /mnt/data  virtiofs  defaults,nofail  0 0
  ```
  内核需 `CONFIG_VIRTIO_FS`(主流发行版均含)。`nofail` 避免没有共享时启动卡死。
- **Windows(virtiofs)**:装 virtio-win 的 `viofs` 驱动 + WinFsp,`sc config VirtioFsSvc start=auto`;每个 tag 自动映射为盘符(默认 `Z:` 递减,可用 `VirtioFsSvc` 的注册表 `MountPoint`)。限制:路径大小写不敏感与 NTFS 一致;rename/symlink 有限制。
- **Windows(SMB)**:资源管理器 `\\10.0.2.4\data` 或 `net use Z: \\10.0.2.4\data /user:omloader <pw> /persistent:yes`;提示:Win11 需允许来宾/不安全访问时才用 guest;默认走用户名密码。
- **macOS**:Finder「连接服务器」`smb://10.0.2.4/data`;可加入登录项自动挂载。macOS 对 SMB 目录下 `.DS_Store` 写入可能很多:在 smb.conf 对 macOS profile 加 `vfs objects = fruit streams_xattr` 与 `fruit:metadata = netatalk`/`veto files = /.DS_Store/`(⚠`vfs_fruit` 是否随 trixie `samba` 包提供:是;但需测试时间机器/元数据行为)。
- 共享名/tag 在 TUI 与 `kvm run` 输出中打印一份「客户机内怎么挂载」提示(针对当前 profile)。

### 11.7 安全与一致性
1. **一致性(宿主缓存 vs 客户机)**:数据只由「宿主内核 fs」独占写入,客户机通过 virtiofs/SMB 经宿主 VFS 访问,不会像块直通那样出现「双方各缓存同一块设备」。因此**不存在宿主与客户机同时挂载同一块设备**的破坏风险——这是选择共享而非直通的核心原因。virtiofs `cache=auto` 对单一客户机足够;若同一目录同时被宿主另一进程(如两个 VM 共享同一盘)修改,选 `cache=never`(每次访问回宿主,较慢)。两个并发 VM(未来)共享同一盘:rw 只允许一个,其余自动 ro(锁文件 `/run/omloader/share/.locks/<uuid>`)。
2. **权限映射**:NTFS/exFAT/vfat 无 unix 权限 → 挂载时 `uid=<shareuid>,gid=<sharegid>,umask=0002`;virtiofsd 以 root 在 `namespace` sandbox 里运行(需要 CAP_DAC_OVERRIDE/mknod 等);为避免客户机以 root 在 ext4 盘上写出 root 文件,提供 `shares.map_uid: 1000`(`--translate-uid`/`--translate-gid`,virtiofsd 支持 uid/gid 映射;⚠版本需 ≥1.7)。ext4/xfs/btrfs 默认保持原 uid/gid(Linux 客户机常用),可选 squash。SMB:`force user/group` 到 `omloader` 用户,`create mask`/`directory mask` 设置。
3. **安全等级**:共享等于给客户机读(写)宿主盘的能力。宿主上除了 `/run/omloader/share/*` 以外的任何路径**不暴露**(virtiofsd/ smbd 的根就是该目录;`..` 逃逸由 sandbox 防护)。`nodev,nosuid`;挂载点内的符号链接指向宿主其它位置:virtiofsd 默认 `--sandbox namespace` 解析在 chroot 内,安全;smbd `wide links = no`(默认)。
4. **omloader 自身存储**:`images/`、`store.img`、OMLOADER 分区、cache 路径、boot stick **永不**以 rw 共享;即使用户 include 也被硬排除(只读查看 `images/` 里的素材如 virtio-win.iso 另作 extra 盘,不走共享)。
5. **并发与其它类型**:`lxd-vm`/`lxd-container`/`oci` 的 kexec 启动会替换整个宿主系统,与 kvm-vm 不并行;但它们的 `devices.policy: isolate` / `windows_ntfs: ro_or_hide` / `hibernated_fs: refuse`(defaults.yaml `devices:`)是**客户系统**对宿主盘的现有策略,kvm-vm 共享**复用同一语义**:`windows_ntfs: ro_or_hide` → 脏/休眠 NTFS 降 ro 或隐藏;`hibernated_fs: refuse` → 拒绝共享并提示;`policy: isolate` → 共享须显式启用(`shares.mode: auto` 只处理满足硬规则的盘,仍记录并展示)。⚠我只见 defaults.yaml 中的这些键,未核对其具体实现是否可直接复用 `internal/boot/hostdisks.go`。
6. **卸载顺序(退出/崩溃)**:先停客户机 → 停 virtiofsd/smbd(socket/端口关闭)→ `sync` → 逐个 `umount`(忙则 `fuser`/`lsof` 列出,10s 后 `umount -l` 并告警)→ 删除空挂载点 → 还原 ntfs dirty 位不需处理(ntfs3 干净卸载自带)。`ExecStopPost` 兜底同 §5;`exit.action=poweroff|reboot` 前必须完成卸载(否则 NTFS/exFAT 标 dirty)。强制 `force_stop`(quit)后也走同一流程。
7. **热键 `force_stop`**:SMB 连接/virtiofs 中的写入可能丢失;文档提示。
8. **块直通互斥**:`disk.passthrough` 指定的设备在 discover 中被排除;反之被共享的盘不得直通(preflight)。
9. **日志**:每次共享启动记录(盘、fs、模式、驱动、降级原因)到 `omloader-kvm.log`,TUI 面板 `S` 键可看。

### 11.8 打包影响与阶段
体积(估计,⚠需 `apt-get -s install` 实测,压缩后):
| 组件 | 包 | 增量 |
|---|---|---|
| virtiofs | `virtiofsd`(单个 Rust 静态化二进制,依赖少) | ≈ 3–6 MB |
| NTFS | 内核 `ntfs3`(内核自带,模块);`ntfs-3g`(可选,备用 FUSE) | ≈ 0(模块)/ 1–2 MB(ntfs-3g) |
| exfat / hfsplus | 内核模块;`exfatprogs`/`hfsprogs`(检查工具,可选) | <1 MB |
| SMB | `samba`(`smbd` + `samba-libs` + `libwbclient` + `python3-samba`/`ldb` 等依赖;全套含 AD 组件 > 50 MB) | 精简 ≈ 25–40 MB(必须只装 `smbd` 所需,并裁剪 AD/Python 依赖——需实测能否避开 `python3-samba`;若不能,考虑 `ksmbd`) |
| 备选轻量 SMB | 内核 `ksmbd`(`ksmbd-tools`,Debian 有 `ksmbd-tools`;内核需 `CONFIG_SMB_SERVER`,⚠Debian 内核是否启用需核实) | ≈ 1–2 MB(显著小)但不支持 vfs_fruit(macOS 体验差),且需内核模块;作为 Windows-only 轻量 SMB 选项 |
| 工具 | `util-linux`、`lsblk`、`ntfs-3g` 的 `ntfsfix`(用于脏位检测,可用 `ntfsinfo`)| 已有/可忽略 |
**建议**:payload add-on 拆成子层:`kvm-core`(QEMU+OVMF+swtpm)、`kvm-share-virtiofs`(virtiofsd,几 MB,与 core 合并即可)、`kvm-share-smb`(samba,按需下载/安装)。因此:MVP(Linux)只含 virtiofsd(+ 内核 ntfs3/exfat 模块);带 Windows/macOS 的版本再加 samba 子层。整体 add-on 估计 §8.1 基础上 +5 MB(virtiofsd)或 +30–45 MB(含 samba)。

阶段位置(调整 §8.2):
- **Phase 1(MVP)**:宿主磁盘发现/过滤 + 挂载(ntfs3/exfat/ext4/xfs/btrfs,脏/休眠降 ro)+ **virtiofs(Linux 客户机,merged 布局)**;`kvm devices` 列出共享候选及排除原因;boot.yaml `kvm.shares` 与 image.yaml `kvm.shares` 解析;卸载还原流程;TUI 面板勾选。
- **Phase 2**:**SMB**(user 模式 guestfwd + 专属 smbd)用于 Windows 的默认与 macOS;nat 模式下 smbd 绑桥;per-disk 布局;uid 映射;一次性密码展示;热插拔提示。
- **Phase 3**:Windows virtiofs(viofs+WinFsp 文档/助手)、`cache=never` 多 VM 并发 rw 锁、HFS+ ro、解锁 LUKS/BitLocker(交互)。
- 块/NVMe 整盘直通保持 §10.5 描述(高级、默认关,Phase 3)。

### 11.9 对前文的修订(决策清单更新)
- §1.2 非目标补充:**默认不做宿主盘块直通**,改为宿主挂载 + 共享;整盘直通只作高级选项。
- §2 目录:`omloader/images/<name>/` 不变;新增运行期目录 `/run/omloader/share/<label>`(tmpfs,宿主挂载点)、`/run/omloader/kvm/<name>/{vfs*.sock,smb.conf,passdb.tdb}`;store 下 `shares-consent.json`(按 fs UUID 记录 rw 授权)。
- §3 schema:`kvm.shares` 同时出现在 image.yaml 与 boot.yaml(见 11.5);`extra_disks`(镜像目录内附加盘)与 `shares`(宿主其它盘)职责区分:前者是 VM 的私有磁盘并随快照,后者是宿主文件共享,不进快照。
- §5 运行流程:preflight 新增 `discover_shares()`;「设备准备」步骤加入 `mount shares → start virtiofsd/smbd`;「退出处理」加入 11.7(6) 的卸载顺序,晚于 QEMU 退出、早于 vfio/hugepages 还原与 `exit.action`。
- §6 快照:共享数据**不属于快照**(revert 不会回滚共享盘内容),TUI 在 revert 前提示此点。
- §7 CLI 增补:`omloader kvm shares list|enable|disable [--rw|--ro] <label|uuid>`、`omloader kvm run --share LABEL[:ro|rw] / --no-share / --share-transport virtiofs|smb`;`kvm devices` 显示可共享盘。
- §8.1 体积:见 11.8。§8.4 测试:共享逻辑用 lsblk JSON fixture 做发现/过滤单测;挂载/virtiofsd/smbd 用 loop 设备镜像(ntfs/exfat/ext4,含脏位与 hiberfil 构造)在远程测试主机做集成;Linux 客户机嵌套 virtiofs 挂载读写校验;Windows SMB 手测。
- §9 风险追加:① NTFS 脏位/休眠误判导致数据损坏(默认只在 ntfs3 判定干净时 rw);② virtiofsd 在最小环境的 sandbox 兼容性;③ samba 体积与依赖;④ SMB 暴露面(仅回环/桥 + 随机密码);⑤ merged 布局下 `--announce-submounts` 的 inode 稳定性;⑥ 共享盘与快照 revert 的语义差异(用户可能误以为数据已回滚);⑦ `guestfwd=tcp:` 在 slirp 下对 445 的可用性(Windows 对非常规 SMB 目标可能拒绝,需实测)。
- §9 开放问题追加:
  1. virtiofsd 在 trixie 的版本/sandbox 能力、是否需要 `--sandbox none` 回退;
  2. ntfs3 在 7.x 内核的脏位/休眠处理细节,是否仍需 ntfs-3g 做兜底;
  3. SMB 实现选 samba(功能全、体积大)还是 ksmbd(小、需内核支持、无 fruit);
  4. merged vs per-disk 布局的默认(目前:linux merged,windows/macos per-disk);
  5. rw 授权确认的持久化位置(store 的 `shares-consent.json`)与跨机器行为(U 盘换机后是否仍有效);
  6. 运行中热插拔磁盘的默认行为(目前:提示不自动加入);
  7. 是否支持把 omloader 数据分区上用户自己放的文件夹(如 `omloader/share/` 目录)作为「安全共享区」(rw,免确认)——建议提供,作为最简单的客户机与宿主文件交换方式。

---

## 12. 设备管理(USB 与显示;取代前文的 USB / display 相关描述;其中显示部分又被 §13 更新)

> 决策:USB 一律用 QEMU `usb-host` 逐设备直通,由守护进程 `omloader-devd`(随 kvm add-on payload 发布;取代 §5 中的 `omloader-kvmd` 的设备部分)用 **udev + QMP** 按规则热插拔和做端口映射,**全程不重启 VM**。大流量设备挂 xHCI 根端口,低速设备才挂 `usb-hub`。显示在 `cage` 与 `vfio` 显卡直通之间切换;**切换显示模式或改控制器规格需要重启 VM**。
> 已废止:整控制器 USB 直通(`usb.mode: controller`,§3 / §5d / §10.7 / Phase 3)、`usb.mode: devices|redirect`、`omloader-kvmd` 的 USB 部分。evdev 键鼠仍独立于 `usb-host`(§12.5)。

### 12.1 omloader-devd:职责与规则引擎(规则部分降级为例外层,见 §12.A)
```
udev monitor(subsystem=usb, ACTION=add|remove|change)  ┐
QMP 事件(DEVICE_DELETED、RESET)                        ├→ 规则引擎 → 动作
CLI/TUI/Web 面板请求(attach/detach/pin)                 ┘      attach → QMP device_add usb-host,...
                                                              detach → QMP device_del
```
- 不重启 VM、不修改 QEMU 命令行;仅用 QMP(`device_add`/`device_del`/`query-usb`⚠命令名以实测为准,`qom-list`/`info usbhost` 可兜底)。
- **规则**(boot.yaml 全局 `kvm.devices.rules` + image.yaml `kvm.devices.rules`,按「image 覆盖 boot,先匹配先生效」):
  ```yaml
  kvm:
    devices:
      usb:
        default_action: ask          # auto | host | ask  (无规则命中时)
        rules:
          - {match: {vid: "046d", pid: "c52b"}, action: auto, slot: lowspeed}
          - {match: {class: storage},           action: auto, slot: root}
          - {match: {class: hid},               action: host}     # 留给宿主(如无 evdev 时的备用键鼠)
          - {match: {port: "1-4.2"},            action: auto, guest_port: 3}   # 按宿主物理端口
        exclude: []                        # 追加用户排除;下面的永久排除不可覆盖
  ```
  匹配键:`vid:pid`、`class`(USB 接口类:storage/hid/audio/video/wireless/serial/hub/other)、`port`(宿主 bus-port 路径)、`serial`、`speed`(low/full/high/super)、`label` 正则于 product 字符串。动作:`auto`(自动直通给 VM)、`host`(留给宿主,不转发)、`ask`(提示后决定,可「记住」写回 image.yaml)。
- **永久排除(硬规则,不可被 auto 覆盖)**:① omloader 启动盘及其所在 USB 设备/集线器子树(同 §11.2:由 `/sys/block/*` 追溯到 USB 路径);② 持有 `images/`、`store.img`、OMLOADER 分区、cache 的磁盘(任一 USB 存储设备所在块设备);③ 被 evdev 抓取的键盘/鼠标(§12.5);④ USB hub 本身(class 9;不转发 hub,由 QEMU 虚拟 hub/根口承载);⑤ 宿主以太网/蓝牙适配器若被宿主网络栈使用(可选,默认排除 `class: wireless` 里已被 `ip link`/`bluetoothd` 占用者)。
- **宿主驱动与权限**:`usb-host` 通过 libusb 使用 `/dev/bus/usb/BBB/DDD` 并自动 detach 内核驱动(libusb `detach_kernel_driver`);devd 以 root 运行于最小系统,无需 udev 组规则;设备被直通后宿主端不可用,`device_del` 后需重新 attach 内核驱动(libusb release 时由 QEMU 触发 `libusb_attach_kernel_driver`⚠需实测各类驱动,必要时 devd 显式 `echo > bind`/`usbreset`)。
- **识别设备用宿主 bus + port 路径,而非 bus/addr**(addr 每次重插都变)。devd 为每个设备生成稳定键:`<bus>-<port.path>`(如 `1-4.2`)+ `vid:pid[:serial]`。

### 12.2 拓扑:xHCI 控制器与端口映射
- VM 启动时创建**一个** `qemu-xhci`:`-device qemu-xhci,id=xhci,p2=<N2>,p3=<N3>`(`p2` = USB2 端口数,`p3` = USB3 端口数,二者在 QEMU 中互相独立的根口;默认各 4;上限由 `XHCI_MAXPORTS_2/3` 钳制,当前 QEMU 约为各 15⚠需用 `-device qemu-xhci,help` 与源码核对;超出被静默钳制,devd 须读回实际值)。**端口数在 VM 生命周期内固定,改规格需重启**(`-device` 在 PCIe 设备层面不可动态调整端口)。
- 默认规格:`p2=8,p3=6`(profile 可调;macos 的 USB 初始化对端口数多敏感⚠需测;windows 无碍);`kvm.devices.usb.xhci: {p2: 8, p3: 6, hub: auto}`。
- **端口映射表**(稳定):`/run/omloader/kvm/<name>/usb-map.json` + 持久化于 store `devices/<image>.usb-map.json`:宿主端口路径 → 客户机 xHCI 根口号(或 hub 号.口号)。首次出现的宿主端口按分配策略(高速→p3 根口,其余→p2 根口,从低到高)占用一个客户机端口并**持久**,以后同一宿主物理口总映射到同一客户机口 → 客户机内设备位置稳定(Windows 驱动/盘符关联稳定,避免每次插入被当作新设备)。命令:`device_add usb-host,bus=xhci.0,port=<n>,hostbus=<b>,hostport=<p>,id=u-<key>`(`bus=xhci.0,port=n` 指定客户机口;经 hub 时 `port=<hub>.<n>`)。
- **分层规则(为什么)**:`usb-hub` 在 QEMU 中**只支持低速/全速**(源码 `speedmask = USB_SPEED_MASK_LOW|FULL`,即 USB 1.1,12 Mbit/s,且最多 8 口)——挂在其后的任何设备都被降速,HS/SS 设备会被降为全速或拒绝。故:
  | 设备 | 位置 |
  |---|---|
  | 大流量/高速/SuperSpeed、等时(存储、摄像头、音频接口、采集卡、网卡) | **xHCI 根口**(USB3 设备→p3,USB2 高速→p2) |
  | 低速/全速 HID、串口、加密狗、读卡器(慢) | 根口优先;根口耗尽时挂 `usb-hub`(创建于 VM 启动,占一个 p2 根口,`-device usb-hub,bus=xhci.0,port=<k>,ports=8,id=hub0`) |
  | 在 hub 下的设备必须是 LS/FS(devd 读 `speed`,HS/SS 不允许挂 hub,拒绝并提示「根口已满」) |
  devd 的分配顺序:class/speed 分类 → 根口空闲优先 → 低速且根口满才用 hub → 否则 `ask`/拒绝并告警。
- **控制器规格变更**:改 `xhci.p2/p3/hub` = 改命令行,必须重启 VM(TUI 提示「此项需重启」)。缓解:默认给足(8/6),并预留一个 `pcie-root-port`(`-device pcie-root-port,id=rp1,slot=…`)以便**不重启时再热插第二个 xHCI**(`device_add qemu-xhci,bus=rp1,id=xhci2,p2=…,p3=…`;q35 + 虚拟 pcie root port 支持 ACPI/native PCIe 热插拔,Windows/Linux 均可识别⚠需实测;此为可选增强,默认关)。
- **USB 3 / 等时稳定性**:`usb-host` 等时传输(`isobufs=4,isobsize=32`)对摄像头/音频接口有已知限制,⚠需实测;默认参数:`guest-reset=off`(减少复位导致宿主设备重新枚举)、`suppress-remote-wake=on`⚠(视版本存在)。
- **U 盘等存储**:直通给客户机,宿主侧在直通期间不能挂载(与 §11 共享互斥,同一设备不可同时共享与直通)。

### 12.3 重连与 QEMU 自带 auto-attach 的取舍
`usb-host` 带 `hostbus+hostport`(或 `vendorid+productid`)过滤条件创建后,QEMU 自身(`usb_host_auto_check`,2 秒轮询,**仅在 VM 运行时**,`errcount≥3` 放弃该设备直到拔掉再插)会自动 attach/detach 匹配的设备。两种用法:
| 模式 | 做法 | 优点 | 缺点 |
|---|---|---|---|
| **A 动态**(默认) | 设备出现时 devd `device_add`(带稳定 id 与客户机口),消失时 `device_del` | 精确控制、规则/询问/永久排除生效、不占占位 | 每次插拔都发 QMP;设备瞬间重枚举(手机、Arduino)可能短暂 `device_del`/`add` 竞争 |
| **B 占位** | 为 port-map 中已知端口**启动时预创建**带 `hostport` 过滤的 `usb-host`,之后由 QEMU 自己 attach/detach | 对重枚举设备最稳(客户机口位置不变,无 QMP 往返) | 启动时需预知规则;规则变更需 `device_add/del` 占位对象;且无 `ask` 能力 |
策略:默认 A;对映射表中标记 `sticky: true` 的端口(手机/调试器)使用 B。**重连处理**:devd 对 `remove→add` 间隔 < 3 s 的同端口事件做去抖,保持客户机口不变;`device_add` 失败(设备忙/驱动未释放)指数退避重试 3 次后转 `ask` 通知。QMP 事件 `DEVICE_DELETED` 用于确认拆除后再复用该客户机口。

### 12.A 固定物理端口策略(**主策略**;取代 12.1 中以 vid:pid/class 为主的规则、12.2 的「按设备分类分配」与 12.3 的模式 A/B 取舍)

> 决策:USB 转发以**固定物理端口**为主、默认策略——我们无法预知用户插什么设备,因此「插在哪个口」决定「给谁」。`vid:pid`/class 匹配降级为**可选例外清单**(如「某设备永远留给宿主」「某设备强制给客户机」)。
> 实测依据(2.19 测试主机,非 libvirt 的裸 QEMU):`-device qemu-xhci,p2=8,p3=6` + `usb-host,hostbus=1,hostport=6.1` 对复合 HID 键盘(InduKey 2225:3206)——连接成功、3 个接口全部转发、detach/reattach 干净(usbhid 回到宿主)、按端口的 auto-reconnect 有效;libvirt 下静默失败(libvirt 给 QEMU 私有 mount namespace,无 `/dev/bus/usb`)——omloader 直接启动 QEMU,无此问题。evdev 抓取(`input-linux`,复合设备每个 event 节点一个对象,`grab_all` 联动)与 QMP `input-send-event` 也已验证。

#### 12.A.1 端口模型
- **VM 端口 = 一个物理接口(connector)**,而不是某条 sysfs 路径。一个 USB3 接口在宿主上表现为**两条路径**:HS 根 hub 下的 USB2 路径(如 `1-6.1`)和 SS 根 hub 下的 USB3 路径(如 `2-8.1`);插入的设备按其速度出现在其中一条上。
- **配对**:通过 sysfs `peer` 链接(内核 `drivers/usb/core/port.c` 的 `link_peers`,按固件 ACPI `_PLD` 的 `location` 匹配;`/sys/bus/usb/devices/usbN/N-0:1.0/usbN-portM/peer`)把 USB2/USB3 端口配成一对。已在源码确认 `peer` 与 `location` 属性存在;**配对依赖固件提供 `_PLD`,部分主板/内部 hub 没有**(⚠需在目标机验证 `readlink`;无 `peer` 时回退到「同控制器同端口号」启发式并在 TUI 提示不确定,允许用户手工确认配对)。
- 一个 VM 端口 → 绑定**两个 `hostport`**(USB2 路径、USB3 路径)到**同一个客户机槽位**:分别创建两个 `usb-host`(`hostbus=1,hostport=6.1` 与 `hostbus=2,hostport=8.1`),两者在 QEMU 侧互斥地只会有一个有设备(同一物理接口同一时刻只出现在一条路径上)。
- **客户机根口消耗**:每个 VM 端口占 1 个客户机 USB2 根口 + (若有 USB3 peer)1 个 USB3 根口。因此 `p2 ≥ #VM端口`,`p3 ≥ #有 USB3 的 VM 端口`;默认 `p2=8,p3=6` → 最多 8 个 VM 端口,其中 6 个含 USB3(`hot_xhci` 扩容见 12.2)。客户机根口号按 VM 端口固定(下)。
- **复合设备**:`usb-host` 按设备整体转发,复合设备所有接口一起(已实测 3 接口键盘);不能只转发其中一个接口。
- **hub 行为**:QEMU `usb-host` 的 `hostport` 做**精确字符串匹配**(`host-libusb.c` 中 `strcmp(f->port, port)`,已确认),且自动匹配时**跳过 hub 类设备**(`bDeviceClass == LIBUSB_CLASS_HUB`)。结果:接到 VM 端口 `6.1` 的 hub **本身不会被转发,其下游设备(路径 `6.1.x`)也不会匹配**。选项:(a) **文档限制**:VM 端口应直接插设备,不插 hub;(b) 对已知 hub 型号可在 boot.yaml 里按**子端口**逐个绑定(`6.1.1`、`6.1.2`…,每个子口一个 VM 端口,需要更多客户机根口);(c) 拒绝把 hub 设备本身绑定为目标。devd 检测到 VM 端口上出现 hub → TUI/日志提示「hub 下游设备不会转发,请直连或将子端口分别分配」。

#### 12.A.2 端口表与分配(TUI「分配 VM 端口」)
```yaml
# boot.yaml —— 宿主级,按机器标识存放
kvm:
  devices:
    usb:
      machines:
        - id: {dmi_product: "ThinkPad X1", board_serial_hash: "ab12…", topology_hash: "c3d4…"}   # 任一匹配即可,见下
          ports:
            - {name: front-1, hostports: ["1-6.1", "2-8.1"], guest_slot: 1}   # [USB2 路径, USB3 路径]
            - {name: front-2, hostports: ["1-6.2", "2-8.2"], guest_slot: 2}
            - {name: rear-1,  hostports: ["1-3"],            guest_slot: 3}   # 无 USB3 peer
          policy: assigned       # assigned | default-auto
      exceptions:                # 可选例外(vid:pid/class),不是主机制
        - {match: {vid: "046d", pid: "c52b"}, action: host}     # 此设备永远留给宿主
        - {match: {class: storage},           action: vm}       # 强制给客户机(即使在未分配口)
      per_port: {front-2: {optout: true}}    # 单端口 opt-out
```
image.yaml 可覆盖:`kvm.devices.usb.ports: [front-1, front-2]`(此 VM 使用哪些已命名端口,缺省=该机器全部已分配端口)。
- **机器标识**:路径(`1-6.1`)在不同机器上不同,所以映射按「机器身份」存:DMI `product_name` + `board_serial`(或 `product_uuid`)的哈希,或**根 hub 拓扑哈希**(各 root hub 的端口数 + 控制器 PCI 路径 + vid:pid)。匹配不到任何 machine 条目 → 进入**默认策略**(下)。U 盘换机后不会误用别机的路径。
- **TUI「Assign VM ports」流程**:列出各控制器/根 hub 与端口(live 状态:空 / 已连接设备名与速度,udev 监听实时刷新);用户把设备插到想要的口,TUI 高亮检测到的**路径对**(USB2 + 若有 peer 的 USB3),用户命名(`front-1`)→ 保存到 boot.yaml(`machines[].ports`);可重复。同界面可 opt-out、删除、改客户机槽位。CLI 对应:`omloader kvm ports list|assign NAME|remove NAME|show`。
- **无映射时的默认策略(`policy: default-auto`)**:自动选「一个控制器(默认最后一个 xHCI,或用户选的一个根 hub)下的所有端口」作为 VM 端口;始终排除:启动盘所在端口、当前被宿主用作操作 TUI 的 HID 键盘/鼠标所在端口(见下)。展示给用户确认,首次保存为 `assigned`。

#### 12.A.3 保持宿主可用的默认
1. **启动盘所在端口永远排除**(及其 hub 子树);与启动盘在同一控制器/同一 hub 下的端口默认也**不**自动纳入(提示原因),用户可显式确认放入(风险:拔插时影响启动盘供电/总线复位⚠)。
2. **TUI 键盘在 VM 启动前留在宿主**(启动前端口上的 HID 键盘不被转发直到 VM 运行且用户确认;默认策略下含宿主 HID 键盘的端口排除)。VM 启动后,按 `assigned` 端口规则转发。
3. **`vfio` 模式(宿主无显示)**:默认只把用户**已分配**的端口给 VM(不使用 default-auto);同时保留 evdev 抓取的键鼠兜底 + 宿主热键(`force_stop`,§12.4),并要求至少一个 evdev 输入设备不在 VM 端口上。
4. 例外清单里 `action: host` 的设备即使插在 VM 端口也不转发(用于「留给宿主的设备」)。

#### 12.A.4 稳定的客户机拓扑
VM 端口 → **固定的客户机根口号**(`guest_slot`,即 `usb-host,bus=xhci.0,port=<slot>`;USB2/USB3 各自根口,编号规则:USB2 根口 `slot`,USB3 根口 `slot`,对应 QEMU xHCI 的 p2/p3 端口索引⚠需在 QEMU 中确认 `port=` 在 USB2/USB3 混合时的编号方式——xHCI 的 `port=` 参数需实测是按 `usb-bus 端口号`还是按 p2/p3 分组)。slot 持久化在 boot.yaml,对同一 VM 不变 → Windows/macOS 的「每端口驱动关联」(同一设备在同一口不重复安装/重新授权)得以保持。端口表变化时(新增/删除)只影响对应 slot,不重排其它槽位。

#### 12.A.5 边缘情况
- **设备已被宿主驱动绑定**:`usb-host` 自动 detach 内核驱动,`device_del`/拔出后恢复(已实测 usbhid 恢复);存储类设备在转发前若已被挂载 → 先卸载/拒绝并提示(与 §11 共享互斥)。
- **重枚举/速度变化**:同一物理口上设备可能在 HS/SS 之间切换(线缆/口退化、手机模式切换)→ 因 USB2/USB3 两条路径都绑定在同一 slot,设备切换路径时由另一个 `usb-host` 接管(去抖 3 s,期间客户机视为短暂拔插)。
- **启动期间消失的设备**:`usb-host` 的 auto-connect(2 s 轮询,运行态时有效,`errcount≥3` 后放弃直到设备拔出)对「预先创建的端口占位」天然容错;启动时 devd 先创建全部占位,再让 QEMU 自己连接已插的设备,避免「枚举时有、启动时无」的竞态。
- **per-port opt-out**:`per_port.<name>.optout: true` 临时留给宿主(TUI 可切换,运行时生效:`device_del` 占位或不创建)。
- **端口占位与 QMP**:每个 VM 端口在 VM 启动时(或设备首次出现时)用 `device_add usb-host,bus=xhci.0,port=<slot>,hostbus=<b>,hostport=<path>,id=u-<name>-{2,3}` 创建;之后插拔由 QEMU auto-connect 处理,devd 只负责:创建/删除占位、读状态(`query-usb`/`info usbhost`⚠命令名以实测为准)、事件日志、TUI 状态、例外规则、opt-out。**端口数固定**问题同 12.2(扩容靠 `hot_xhci` 预留 pcie-root-port,可选)。
- **键盘/鼠标**:仍用 evdev(B(i))为主机制:复合设备每个 event 节点创建一个 `input-linux` 对象,`grab_all` 联动抓取/释放(已验证);evdev 设备**不进入** `usb-host` 转发(其所在口若被分配,需先从 evdev 候选移除,或接受「该口设备转发给 VM」)。QMP `input-send-event`(B(ii))用于注入合成输入,不涉及物理设备。

#### 12.A.6 测试能力(MVP)
- **可测(无需真机,远程嵌套 QEMU)**:
  - 路径/配对解析纯逻辑(用 sysfs fixture:`usbN-portM/peer`、`location`、嵌套 hub 路径、无 peer 的回退);端口表/机器标识匹配/默认策略/排除规则(启动盘端口、HID 键盘端口);slot 分配与持久化;命令行 golden(`p2/p3`、占位 `usb-host` 参数)。
  - 外层 QEMU 提供模拟 USB 设备(`usb-storage`、`usb-kbd`、`usb-mouse`、`usb-tablet`,可挂在外层 `qemu-xhci` 或 `usb-hub` 下)→ 内层 omloader 看到**真实的 sysfs 路径/peer**(外层 `qemu-xhci` 的 p2/p3 端口会表现为 USB2/USB3 根 hub 下的口,是否带 `peer`/`location` 取决于外层 QEMU 的 ACPI 表⚠,通常**不带 `_PLD`**,故配对逻辑的 peer 分支只能用 fixture 测);`usb-host` 的路径匹配、auto-reconnect、占位创建、opt-out、hub 精确匹配限制都可在内层验证。
- **不可测/需真机(暂不做)**:真实主板的 `peer`/`_PLD` 质量、物理口的 USB3 双路径行为、速度协商切换、复合/怪设备兼容、供电/总线复位、启动盘同控制器的相互影响。

#### 12.A.7 对前文的更新
- **决策清单 #7**:USB 以**固定物理端口**为主(VM 端口=物理接口,USB2/USB3 路径经 `peer` 配对、绑定同一客户机槽位),`vid:pid`/class 仅作例外清单;TUI「Assign VM ports」学习并按机器标识持久化;hub 下游不转发为已知限制。
- **MVP(devd)**:端口表(machines/ports/slots)+ udev watcher(拓扑/状态变化、TUI 状态)+ QMP(`device_add/del` 占位、状态查询)+ 默认策略与排除规则;例外清单与 per-port opt-out 一并;hub 子端口绑定、`hot_xhci`、第二控制器后置。
- §12.1 的规则引擎(`match: vid/pid/class/port/serial/speed` + `default_action: ask`)保留为**例外层**的实现,不再是默认路径;12.2「分类分配/根口 vs hub 分层」中,`usb-hub` 仅在**用户明确要求把慢设备放 hub** 时使用(默认不创建 hub,所有 VM 端口直接对应 xHCI 根口,避免全速限制);12.3 的「模式 B 占位」成为默认实现。

### 12.4 显示模式:`cage` 与 `vfio`
- `display.mode: cage | vfio`(另保留 `headless-vnc` 仅作调试/备用);**切换 = 重启 VM**(命令行不同:`-device vfio-pci` vs `-device virtio-gpu`+窗口;宿主 console/fb 的绑定在启动前后变化)。TUI 在启动面板里选定;image.yaml 记录默认,可 `kvm run --display cage|vfio` 覆盖。
- **`cage`**:虚拟 GPU(virtio-gpu / std)+ cage 全屏 kiosk(§8.3);宿主仍有显示 → 可有宿主热键叠加(见下)。
- **`vfio`**:GPU 直通,宿主在 VM 运行期间**没有任何显示**(console/fb 已解绑)。后果与对策——设备管理/紧急操作必须不依赖宿主屏幕:
  1. **宿主物理电源键**(logind/acpid/evdev)→ ACPI `system_powerdown`;长按/再按 → 强制 `quit`(`power_button_action`)。
  2. **宿主级热键**(devd 读 evdev 的专用键盘设备,**不依赖 QEMU 的输入抓取**;默认 `ctrl-alt-shift-F12` force_stop):`force_stop` / `release_input` / `restore_display`(把 GPU 还给宿主需 VM 关闭,故仅 force_stop+reboot)。
  3. **管理面板(Web,小型)**:devd 内置,仅监听 **VM 虚拟网络的宿主端**(user 模式:`10.0.2.2:8088` 通过 `guestfwd` 或 `-netdev user,...,hostfwd` 反向不可;实现:devd 监听 `127.0.0.1:8088`,QEMU `guestfwd=tcp:10.0.2.100:80-tcp:127.0.0.1:8088`,客户机浏览器访问 `http://10.0.2.100`;nat 模式:仅绑 `br-omloader` 网关 IP)。**不暴露到局域网**;功能:USB 设备列表、attach/detach/规则 pin、查看日志、`poweroff/reset/force-stop`;**令牌**:启动时随机生成并在 TUI/`kvm run` 输出;默认**只读 + 仅 USB attach/detach**,force-stop 需二次确认。
  4. 兜底:串口控制台(`-serial` 到宿主 PTY,经宿主 SSH 或物理串口访问,可选)+ SSH 到宿主(若 add-on 含 sshd;可选)。
  `cage` 模式额外:热键 `ctrl-alt-h` 呼出宿主 overlay/TUI(cage 外的 tty2 或 `omloader-tui`),不关闭 VM。
- 信任边界提醒:面板可被客户机内程序访问 → 令牌 + 只读默认 + 仅限设备管理,恶意客户机最多能请求 attach 宿主已允许范围内的 USB 设备(受规则 `exclude` 约束,不能转发启动盘)。

### 12.5 键盘与鼠标(evdev,不走 usb-host)
- 主键鼠用 `input-linux`(evdev 抓取),延迟低,不占 xHCI 口,且由 `grab-toggle`(`ctrl-ctrl`)在宿主/客户机间切换;这些设备**加入永久排除**,不会被 `usb-host` 转发。需要把某键盘整个交给客户机(如带自定义固件、需客户机软件配置)时,用规则 `action: auto` 并从 evdev 候选中去除该设备(`input.evdev: [by-id 列表]` 显式)。
- 无宿主桌面的前提:evdev 在 `cage` 与 `vfio` 模式均可用(与显示无关)。

### 12.6 配置字段汇总(替换 §3 `kvm.usb` / `kvm.display` 与 boot.yaml `kvm.usb` / `kvm.display`)
image.yaml:
```yaml
kvm:
  display:
    mode: cage                 # cage | vfio | headless-vnc    (切换需重启)
    cage: {vga: virtio, resolution: native}
    vfio: {devices: [auto], rom: "", reset_quirk: none}
  devices:
    usb:
      xhci: {p2: 8, p3: 6, hub: auto, hot_xhci: false}   # 改动需重启;hot_xhci=预留 pcie-root-port
      default_action: ask
      rules: []                 # 见 12.1
      map: {persist: true}      # 12.2 端口映射表持久化
    input: {evdev: auto, grab_toggle: "lctrl+rctrl"}
    panel: {enabled: true, bind: guest-net, token: random, access: usb-only}   # vfio 默认 enabled,cage 默认 false
```
boot.yaml(宿主级):
```yaml
kvm:
  devices:
    usb:
      default_action: ask
      rules: []
      always_exclude: [boot-media, store-disks, evdev-grabbed, hubs]   # 硬规则名,不可去掉
    hotkeys: {force_stop: "ctrl-alt-shift-F12", release_input: "lctrl+rctrl", host_overlay: "ctrl-alt-h", power_button_action: acpi}
    panel: {enabled: auto, port: 8088}
  display: {kiosk: cage}        # cage | sdl-kms | none
```

### 12.7 对前文的修订
- §1.1(5):USB 改为「逐设备 `usb-host` 直通 + 守护进程热插拔」,删除「可选整控制器直通」。§9 风险 3(启动盘占 USB 控制器)不再适用。
- §5 步骤 4c/4d:改为「启动 `omloader-devd`,创建 xHCI(p2/p3)与可选 hub,加载端口映射表,枚举现有设备并按规则 attach」;删除整控制器 vfio 绑定。退出时 devd 随 QEMU 结束,宿主驱动恢复(libusb release)。
- §10.7:USB 性能行改为「大流量设备挂根口;hub 仅全速」。
- §8.2:Phase 2 = devd(udev+QMP+规则+端口映射+重连)+ evdev + 热键 + cage;Phase 3 = vfio 显示模式 + 管理面板 + 宿主热键兜底(去掉「USB 控制器直通」)。
- §8.1 体积:devd 为 Go 二进制(随 omloader);需 `libusb-1.0` 已随 QEMU 依赖;Web 面板内嵌静态页,≈ 1–2 MB。
- §8.4 测试:见 12.9。

### 12.8 待核实(⚠)与可能的分歧(设计评审意见)
1. **端口上限与 `p2/p3` 语义**:源码确认 `p2`、`p3` 默认 4,按 `XHCI_MAXPORTS_2/3` 钳制;具体上限我未读到常量值(印象为 15,⚠)。需 `qemu-system-x86_64 -device qemu-xhci,help` 与源码核对。
2. **`usb-hub` 速度**:已确认 `dev-hub.c` 中 `speedmask = LOW|FULL`,`MAX_PORTS=8`;即 hub 之后只有 LS/FS。与你的设计一致。
3. **`usb-host` 过滤与自动重连**:已确认 `hostbus/hostaddr/hostport/vendorid/productid` 属性存在,且有 2 秒轮询的 auto-connect,`errcount>=3` 后停止重试(需要设备拔出后重置)。`hostport` 的格式(`1.2.3`)以 `usb_host_get_port` 输出为准。
4. **与你设计的潜在分歧 / 建议调整**:
   - **「全程不重启 VM」与「端口数固定」**:xHCI 端口数固定意味着端口用尽后只能靠 hub(仅 LS/FS)或重启。建议默认给足(p2=8/p3=6 或更大)并提供 `hot_xhci`(预留 pcie-root-port 热插第二个 xHCI)作为不重启的扩容手段;否则「大流量设备挂根口」在端口用尽时会与「不重启」冲突。
   - **管理面板放在虚拟网络里**:方便,但(a)依赖客户机网络已启动、客户机里有浏览器(macOS/BSD/无网卡驱动时不可用)→ 因此保留物理电源键与宿主 evdev 热键作为不依赖客户机的兜底,不能只靠 Web;(b)信任边界:客户机可访问面板 → 令牌、只读默认、仅设备管理。建议面板作为**增强**,不是唯一手段。
   - **vfio 模式下「宿主无显示」**:单 GPU 时 TUI 也消失,切回只能靠关闭 VM;建议 TUI/devd 在 vfio 启动前一次性展示「本次将进入 vfio,宿主屏幕将关闭;恢复方式:电源键/热键」并要求确认(可用 `--yes` 跳过)。
   - **永久排除 evdev 键鼠**:evdev 抓取与 `usb-host` 互斥正确,但若用户只有一个 USB 键盘且希望完全由客户机接管(如在 Windows 内使用厂商软件),需明确的「转交客户机」操作并提示失去宿主热键(devd 的宿主热键读 evdev,转交后失效 → 需另一个宿主输入设备或电源键)。
   - **等时设备(摄像头、USB 音频)**:`usb-host` 等时有局限,稳定性靠实测;如大量使用,建议 USB 音频改走 `-audiodev` 或虚拟声卡而非直通。
   - **QEMU 版本**:trixie 的 QEMU 10.x 与 master 的 `hcd-xhci`/`host-libusb` 行为可能有差异,⚠需针对实际版本复核。

### 12.9 测试(不涉及真机)
- **单元**:规则引擎(匹配/优先级/永久排除/去抖)纯函数 + fixture;端口映射分配与持久化;xHCI/hub 容量规划(含 LS/FS 才能入 hub);命令行生成 golden(p2/p3/hub/pcie-root-port);sysfs 路径解析(启动盘追溯)。
- **集成(远程测试机,QEMU-in-QEMU)**:外层 VM 用 `-device qemu-xhci -device usb-storage,drive=... -device usb-kbd -device usb-mouse -device usb-tablet` 等模拟 USB 设备;在外层 VM 内跑 omloader + 内层 QEMU,验证 devd:udev→规则→QMP `device_add/device_del`、重连去抖、端口映射稳定性、hub 仅挂 LS/FS(用外层 `usb-kbd`(LS)与 `usb-storage`(HS)对比)、永久排除(把外层的启动盘作为 `usb-storage` 并确认不被转发)、`p2/p3` 上限回读。外层 QMP `device_del/add` 模拟热插拔。无 KVM 嵌套时回退 TCG。
- **留给用户的真机验证(暂不做)**:真实设备兼容性(手机、摄像头、音频接口、采集卡)、等时稳定性、vfio 显示与热键兜底。

---

## 13. 显示(本地优先;取代此前以 remote 为主的 §13 版本与 §12.4 / §12.6 的 `display` 部分)

> 澄清后的定位:**主要显示手段都是本地**——(1) `local`:虚拟 GPU 画面显示在本机显示器;(2) `vfio`:显卡直通,客户机直接驱动物理显示器。`remote` 降级为**可选/调试**:QEMU VNC 主要用作自动化测试和诊断(截图、无显示器时看画面);客户机原生 RDP/Sunshine 只在文档里说明,**不构建**;SPICE usbredir 及 remote 安全/转发/TLS 等细节从 MVP 移除(保留最小默认:关闭、回环绑定)。
> 用户所说「VNC 一类」的本意是「把虚拟机画面接到本地屏幕」;本地场景下直接用 QEMU 自带显示后端更好(见 13.2),VNC/SPICE 只作为回退。

### 13.1 显示模式
`kvm.display.mode`:`local | vfio`(必选其一;切换**需重启 VM**);`kvm.display.debug_vnc`(可选,默认关,任意模式可叠加)。
| 模式 | 说明 | 阶段 |
|---|---|---|
| `local` | 虚拟 GPU(virtio-gpu / std / qxl / vmware)→ cage 全屏 kiosk → 本机显示器 | MVP |
| `vfio` | GPU 直通,客户机驱动物理显示器;宿主无显示,兜底靠电源键、宿主 evdev 热键(§12.4) | 后续,需真机 |
| `debug_vnc` | QEMU 内置 VNC(回环/unix socket),用于测试截图/诊断;可运行时用 QMP `display-update` 开关监听(QEMU ≥ 7.1,⚠`-vnc none` 下行为需实测) | MVP(仅测试用) |
`local + debug_vnc` 可同时(同一控制台,二者并存;gl 与 VNC 同用时有限制⚠,debug 下关 gl)。`vfio + debug_vnc` 只会看到仿真 VGA(引导期),不是直通 GPU 输出。旧的 `remote` 模式、`display.modes` 列表、`remote.*` 配置段作废,仅保留 `debug_vnc: {enabled, bind: loopback|unix, password}`。

### 13.2 `local` 的三种实现与对比
| 方案 | 路径 | 优点 | 缺点 |
|---|---|---|---|
| **(a) cage + QEMU 自带 GTK/SDL** | QEMU 作为 Wayland 客户端直接在 cage 内全屏 | 无网络/编码/拷贝环节,延迟最低;virtio-gpu 光标平面、剪贴板(需 vdagent)、分辨率随显示器;Linux 客户机可用 **virtio-gpu-gl(virgl)** 3D 加速,**venus(Vulkan)⚠需 virglrenderer ≥ 1.0 + 宿主 Vulkan 驱动 + 客户机 Mesa venus,仅 Linux 客户机**;依赖少(cage 只托管一个窗口) | Windows/macOS 客户机无 3D(Windows 仅 2D:viogpudo/QXL;macOS 2D);GTK 依赖较重 |
| (b) cage + 本地 viewer(`remote-viewer`/vncviewer)经 **unix socket** 连 QEMU 的 SPICE/VNC | QEMU → 编码 → socket → viewer 解码 → 屏幕 | 查看器与 QEMU 解耦(viewer 崩溃不影响 VM、可重连);SPICE 光标/输入/多显示器更成熟 | 额外拷贝与延迟、CPU 占用;无 virgl 3D;多一个 GUI 依赖(virt-viewer) |
| (c) QEMU `-display dbus` + 小客户端 | D-Bus 共享帧缓冲/DMA-BUF,自写或第三方客户端 | 可低开销、可定制 | 客户端生态不成熟(⚠Debian 无稳定现成客户端),要自研,不适合 MVP |
**默认 (a)**:本地显示是主场景,直接显示零中间环节、延迟最低、依赖最少,并能给 Linux 客户机 virgl 加速;(b) 保留为 **`local.backend: viewer` 回退**(GTK/SDL 在某些 GPU/cage 组合下失败、或需要 SPICE 的光标/多屏特性时);(c) 仅列为未来研究。
- **(a) 的后端选择**:`local.toolkit: gtk | sdl`。**默认 sdl**(`-display sdl,gl=on|off,full-screen=on`,依赖少:SDL2 + Wayland/KMS;支持 virgl;无菜单栏);`gtk` 作选项(`-display gtk,full-screen=on,show-menubar=off,zoom-to-fit=on,grab-on-hover=on`,功能更全:剪贴板/zoom/缩放更成熟,依赖 GTK3 更重)。⚠两者在 cage(wlroots)下的全屏、光标锁定、键盘快捷键抑制行为需实测;若 SDL 在 Wayland 下表现不佳则默认回 GTK。
- 进一步精简(⚠未验证):SDL2 kmsdrm 直出 DRM(省去 cage),见 §8.3 选项 3。

### 13.3 细节
- **全屏/无边框**:cage 本身即 kiosk(单应用全屏、无装饰);QEMU 加 `full-screen=on`。
- **分辨率随显示器**:virtio-gpu 默认 `edid=on`,窗口(=显示器)大小变化会更新 EDID,Linux/Windows(viogpudo)客户机可自适应⚠;std VGA(bochs)无法任意分辨率,需 VESA 模式;QXL 需驱动/vdagent;因此 `vga` 默认 `virtio`(linux/windows 装 viogpudo)与 `std`(安装器/无驱动时)按 profile:windows 安装期 `std`,装好 virtio-win 后切 `virtio`(需重启)。`local.resolution: native|WxH` 可强制。
- **多显示器**:后续(virtio-gpu `max_outputs=N`;GTK 多窗口/SDL 多显示器;cage 每输出一个窗口需实测);MVP 单显示器,选主输出。
- **输入路径**(取代 §12.5 默认):
  - `input.mode: window`(**local 默认**):QEMU 窗口接收输入;鼠标用 `usb-tablet`/`virtio-tablet`(绝对坐标,光标无缝、无需抓取/释放),键盘经窗口(`grab-on-hover`,Wayland 键盘快捷键抑制⚠)。无需 evdev 抓取,宿主键鼠热插拔自然。
  - `input.mode: evdev`:`input-linux` 抓取指定键鼠,绕过合成器,最低延迟、适合游戏(相对鼠标);`grab_toggle` 切换;键鼠自动排除出 `usb-host`(§12.1)。**vfio 默认 evdev**(无窗口)。
  - 两者都可选;宿主热键不依赖二者:devd **被动只读** evdev(不抓取,可与合成器/`input-linux` 并读)监听 `force_stop`/`host_overlay` 组合键。
- **宿主 overlay/TUI 热键**(`ctrl-alt-h`):`local` 下切到 tty2/`omloader-tui`(cage 退到后台不杀 VM)或叠加 TUI 终端;vfio 下无效(靠电源键/force_stop)。
- **VM 退出时的行为**:QEMU 退出 → cage 随之退出(`cage -- qemu...`,应用结束即结束)→ devd/ExecStopPost 还原(§5、§11.7)→ 按 `exit.action` 回 TUI/关机/重启。QEMU 崩溃同样回到 TUI 并展示日志尾部。
- **虚拟 GPU 的 3D**:`local.gl: auto|on|off`:仅 Linux 客户机 + virtio-gpu-gl + 宿主 Mesa/DRM 可用时 `on`;Windows/macOS 强制 `off`(2D)。

### 13.4 重启 / 运行时
| 操作 | 需重启 VM? |
|---|---|
| `display.mode`(local ↔ vfio)、`local.backend/toolkit/vga/gl`、xHCI 规格、`input.mode` 中的 evdev 抓取列表(增减设备不用重启,换 `window ↔ evdev` 抓取需重启⚠) | 是 |
| USB attach/detach/规则 | 否(§12) |
| `debug_vnc` 开关/改地址/改密码 | 否(`display-update`、`set_password`,⚠需实测);但需启动时带 VNC 服务器(`-vnc none`/unix socket) |
| 宿主热键、`host_overlay`、电源键行为 | 否 |

### 13.5 MVP 与测试
**MVP**:`kvm-vm` 类型(§3)+ QEMU 启动器(纯函数命令行、QMP 客户端、退出/还原、资源 auto 简化版)+ **`omloader-devd` 动态 USB 热插拔(不重启)**(§12)+ **`local` 显示(cage + SDL/GTK,virtio-gpu/std)** + `debug_vnc`(仅测试/诊断,默认关)。
**后续**:`vfio`(需真机,暂不做)、`local.backend: viewer` 回退、virgl/venus 3D、多显示器、SDL-kmsdrm 去 cage、nat/SMB/管理面板(原 Phase 2)。
**无需真机、可在远程 QEMU 主机测**:
- 单元:配置解析/矩阵校验(mode 与 debug_vnc 合法组合)、命令行 golden(sdl/gtk/viewer × vga × gl)、USB 规则/映射、input 模式拼装。
- 集成(嵌套 KVM,否则 TCG):外层 VM 带 `virtio-gpu` + DRM,内层 omloader 跑 cage + QEMU SDL/GTK,**用 `debug_vnc` 或 QMP `screendump` 截图验证出画**(cage 在外层以 llvmpipe 软渲染,可测);验证全屏、退出时 cage 退出并回 TUI、VM 异常退出处理、USB 热插拔(外层模拟 `usb-storage/usb-kbd/usb-tablet`)、`display-update` 开关 VNC。
- 需真机:vfio、真实显示器分辨率/EDID、3D 加速、延迟体感、真实 USB 设备。

### 13.6 配置字段
```yaml
kvm:
  display:
    mode: local                 # local | vfio          (切换需重启)
    local:
      backend: direct           # direct(cage+QEMU 自带显示) | viewer(cage+remote-viewer/unix socket,回退)
      toolkit: sdl              # sdl | gtk      (backend=direct)
      vga: virtio               # virtio | std | qxl | vmware     (按 profile;windows 安装期建议 std)
      gl: auto                  # auto | on | off          (仅 Linux 客户机 + virtio-gpu-gl)
      resolution: native        # native | WxH
      monitors: 1               # MVP 仅 1
    vfio: {devices: [auto], rom: "", reset_quirk: none, keep_emulated_vga: true}   # 后续阶段
    debug_vnc: {enabled: false, bind: loopback, password: random}                  # 测试/诊断
  devices:
    input: {mode: window, evdev: [], grab_toggle: "lctrl+rctrl"}   # window | evdev;vfio 下默认 evdev
```
boot.yaml 提供同名宿主默认;`kvm run --display local|vfio [--debug-vnc]`。

### 13.7 包体积与依赖(估计,⚠需 `apt-get -s install` 实测,压缩后)
| 组件 | 增量 |
|---|---|
| cage + wlroots + libinput + seatd | ≈ 4–8 MB |
| SDL2(wayland/kms)+ Mesa(llvmpipe + DRI: i915/radeonsi/virgl)+ libdrm/gbm | Mesa 是大头 ≈ 40–80 MB(可只保留需要的 DRI 驱动) |
| QEMU SDL UI(`qemu-system-gui` 含 ui-sdl/ui-gtk 模块,或拆分的 module 包) | ≈ 1–2 MB(模块本体) |
| GTK3 全家(若用 `toolkit: gtk`) | **再 + 25–40 MB**(gtk3、pango、cairo、gdk-pixbuf、wayland-egl 等) |
| virglrenderer(`virtio-gpu-gl`) | ≈ 2–4 MB(+ Vulkan 驱动用于 venus ≈ 10–30 MB ⚠) |
| remote-viewer/virt-viewer(仅 viewer 回退) | 依赖 GTK,≈ 30 MB+;**不进默认 add-on**,按需 |
结论:**默认 add-on 用 SDL(不带 GTK)**,比 GTK 方案省约 30 MB;整体 local 显示栈 ≈ 50–90 MB(主要是 Mesa),与 §8.1 估计一致或略小。debug_vnc 不需额外包(QEMU 自带)。

### 13.8 决策清单与阶段更新
- 决策 8 改为:**显示主模式 `local | vfio`**(均为本地显示);`remote` 降级为 `debug_vnc`(测试/诊断);客户机原生 RDP/Sunshine 仅文档。`local` 默认「cage + QEMU 自带 SDL(GTK 备选)」,`viewer`(SPICE/VNC unix socket)为回退;3D(virgl/venus)仅 Linux 客户机、后续。
- 阶段:**Phase 1(MVP)**:kvm-vm + QEMU 启动器 + devd 动态 USB + `local`(cage+SDL)+ debug_vnc;**Phase 2**:GTK 备选、`display.local.spice` 叠加服务端(已实现:与本地 cage+SDL 共存、无头时作为唯一显示、TCP + 密码文件、外部 virt-viewer;不含 usbredir/TLS)、virgl、nat/SMB/管理面板、资源 pinning、`hot_xhci`;**Phase 3**:`vfio`(含兜底)、venus、多显示器;**Phase 4+**:macOS 文档、SPICE usbredir、可回收 COW。
