# 安装、配置与使用 OCI Metal Loader

[English](INSTALL.md) | 简体中文 · [README](../README.zh-CN.md) · [开发文档（英文）](DEVELOPMENT.md)

> **Alpha 阶段。** 这里描述的内容均在 QEMU/OVMF 中验证过（包括 Ventoy 1.1.17 启动 mini ISO 与 F6 菜单）。**尚未在真机上测试**；涉及真机的说法都标注了 *(真机未测试)*。

目录：[1 需求](#1-需求) · [2 下载与校验](#2-下载与校验) · [3 安装到 Ventoy 盘](#3-安装到-ventoy-盘) · [4 首次启动](#4-首次启动) · [5 获取镜像](#5-获取镜像) ·
[6 默认账号与安全](#6-默认账号与安全) · [7 终端界面 TUI](#7-终端界面-tui) · [8 快照流程](#8-快照流程) · [9 配置参考](#9-配置参考) · [10 文件与目录布局](#10-文件与目录布局) ·
[11 内核命令行参数](#11-内核命令行参数omloader) · [12 环境变量](#12-环境变量) · [13 命令行参考](#13-命令行参考) · [14 故障排查 / FAQ](#14-故障排查--faq) · [15 限制](#15-限制) · [16 macOS 客户机](#16-macos-客户机阶段-1-实验性)

## 1. 需求

| | |
|---|---|
| 机器 | 支持 **UEFI** 的 x86_64 电脑。不支持传统 BIOS/CSM 启动。 |
| **Secure Boot（安全启动）** | **必须在固件里关闭。** ISO 里的 GRUB 和内核没有 Secure Boot 签名。 |
| U 盘/移动硬盘 | 能放下压缩包（mini ISO 约 290 MB）加上你的镜像即可。LXD VM 镜像每个 1–10 GiB（raw），容器镜像 100–500 MiB；快照和数据还需要额外空间（建议从 32 GiB 起步）。 |
| [Ventoy](https://github.com/ventoy/Ventoy) | 先在盘上安装（测试版本 1.1.17）。omloader 刻意绑定 Ventoy，没有单独的安装器。 |
| 内存 | 加载器运行在内存里（squashfs 之上的 tmpfs overlay）。测试虚拟机用 2 GiB；建议 **4 GiB 或更多**，展平（flatten）大镜像时需要更多。*(真机未测试)* |
| 网络（可选） | 仅支持有线 DHCP（`en*`/`eth*`）。已安装 Wi-Fi 工具但没有配置。只有在线拉取镜像才需要网络，也可以直接把镜像拷到盘里。 |
| 客户系统 | 仅 Linux（LXD VM 与容器镜像）。Windows ISO/VHD(x) 请在同一个盘上直接用 Ventoy。 |

## 2. 下载与校验

从 [Releases 页面](https://github.com/BBDXF/oci-metal-loader/releases)下载：`omloader-<版本>.zip`（唯一的统一压缩包，根目录 = Ventoy 数据分区根目录：`omloader/omloader-mini.iso`、`omloader/inject/omloader-payload.cpio.gz`、已注释的 `boot.yaml`、`sources.yaml`、`images/` `lives/` `firmware/` 占位、`ventoy/ventoy_grub.cfg`、`ventoy.json.example`、示例、schema、`README-FIRST.txt`）、`omloader-<版本>-linux-amd64.tar.gz`（静态二进制，可在其他 Linux 主机上做脚本/导入）、`omloader-<版本>-packages.txt` 和 `SHA256SUMS`。开发版 ISO 可用手动工作流 *ISO (manual)* 按需构建（Actions → Run workflow → *Artifacts*）。

    sha256sum -c --ignore-missing SHA256SUMS         # Linux/macOS
    Get-FileHash .\omloader-0.4.0.zip -Algorithm SHA256   # Windows PowerShell，与 SHA256SUMS 比对

也可以自己构建：`make iso`（podman 或 docker，见 [build/README.md](../build/README.md)）。

## 3. 安装到 Ventoy 盘

1. 用 Ventoy2Disk 在盘上安装 Ventoy，它会建立一个大的数据分区（默认 exFAT）和一个很小的 `VTOYEFI` 分区。
2. **安装：** 把 `omloader-<版本>.zip` 解压到数据分区的**根目录**（直接是文件，没有版本号目录）。压缩包根目录 = 分区根目录（由 `build/mk-bundle.sh`、`make bundle` 生成）。压缩包里没有 `ventoy.json`：请把 `ventoy/ventoy.json.example` 手工合并进你自己的（不要覆盖已有文件，见 [ventoy.md](ventoy.md)）。
3. **可选，Debian live 底座：** 把官方 Debian live ISO 拷到 `omloader/lives/`（文件名任意 `*.iso`，不含空格；仅支持 Debian）：Debian 13 stable 见 <https://cdimage.debian.org/debian-cd/current-live/amd64/iso-hybrid/>，或 testing 每周版 `debian-live-testing-amd64-standard.iso`（<https://cdimage.debian.org/cdimage/weekly-live-builds/amd64/iso-hybrid/>，内核/固件最新；未经 omloader 测试，文件名每周被覆盖）。何时值得用：见 [README「底座：omloader-mini.iso 与 Debian live ISO」](../README.zh-CN.md)。
4. 从盘启动电脑（UEFI，关闭 Secure Boot）。在 Ventoy 主菜单按 **F6**：omloader 菜单第一项 `omloader mini (/omloader/omloader-mini.iso)`（默认，8 秒后自动启动），之后每个 `omloader/lives/*.iso` 一项 `omloader live: <路径>`。使用 `ventoy.json.example` 的设置（`VTOY_DEFAULT_IMAGE` = `F6>omloader mini (...)`）时，Ventoy 的 5 秒超时后会自动打开 F6 菜单。F6 菜单是 Ventoy 的 GRUB 菜单，Ventoy 主列表不受影响。
5. **升级：** 只用新压缩包覆盖 `omloader/omloader-mini.iso`、`omloader/addons/kvm.sqfs`（与 loader 版本绑定）、`omloader/inject/`（payload，版本必须与 mini ISO 一致）和 `ventoy/ventoy_grub.cfg`。保留 `omloader/images/`、`omloader/store.img`、`omloader/boot.yaml`、`omloader/last-boot` 以及你的 `ventoy/ventoy.json`。`omloader/sources.yaml` 改过之后就是你的（只在想获取新的内置镜像站时才覆盖）；`schema/`、`examples/` 只是参考副本，可随意覆盖。

**安装压缩包后数据分区的布局**（`[zip]` = 来自压缩包，`[你]` = 由你或加载器创建）：

```text
<数据分区根目录>                   exFAT / NTFS / ext4 / xfs / FAT32；优先卷标 VTOYDATA；在加载器里挂载到 /mnt/images
├── ventoy/
│   ├── ventoy_grub.cfg           [zip] F6 菜单：mini（第 0 项，默认）+ 每个 omloader/lives/*.iso 一项
│   ├── ventoy.json.example       [zip] 手工合并（VTOY_DEFAULT_IMAGE "F6>omloader mini (/omloader/omloader-mini.iso)"、超时 5、VTOY_SECONDARY_BOOT_MENU 0）
│   └── ventoy.json               [你] Ventoy 自己的配置（压缩包里没有）
├── omloader/                     加载器的一切都在这里
│   ├── omloader-mini.iso         [zip] 纯基础系统（Debian 内核、驱动、固件、工具、stage 1；里面没有 omloader）
│   ├── inject/
│   │   └── omloader-payload.cpio.gz   [zip] omloader payload（二进制、unit、脚本、TUI、附加工具）；必需，版本与 mini ISO 一致
│   ├── lives/                    [zip: README.txt] [你] 可选的 Debian live ISO（*.iso，文件名不含空格）
│   ├── images/                   [zip: README.txt] 镜像根目录
│   │   └── <名称>/               [你] 每个镜像一个目录：image.yaml + base.raw（lxd-vm）| base.squashfs（lxd-container）；首次启动对话框后会有 init.json
│   ├── firmware/                 [zip: README.txt] [你] 可选的额外固件，路径同 /lib/firmware
│   ├── boot.yaml                 [zip，全部已注释] 全局配置（第 9 节）
│   ├── sources.yaml              [zip] 镜像源/镜像站（合并到内置目录之上）
│   ├── console.conf              [你] 可选：font=NAME，指定 Linux 控制台字体
│   ├── last-boot                 [加载器] 上次启动的镜像/快照（3 行），由 TUI 写入（`boot.remember_last`）
│   └── store.img                 [加载器] ext4 存储文件（卷标 OMLOADER）；没有存储时首次启动在后台自动创建（40G）
├── schema/                       [zip] JSON schema（omloader、image、sources）
├── examples/                     [zip] omloader.yaml、ubuntu-24.04/image.yaml
└── README-FIRST.txt              [zip]

可选的第二个分区：ext4/xfs/btrfs，卷标 OMLOADER  ── 在加载器里挂载到 /mnt/snap（快照、数据、缓存；见第 10 节）
```

名称与路径由代码固定：`ventoy_grub.cfg` 写死了 `/omloader/omloader-mini.iso`、`/omloader/inject/omloader-payload.cpio.gz`、`/omloader/lives/*.iso`；F6 第一项的标题必须与 `VTOY_DEFAULT_IMAGE` 完全一致。

**镜像、快照和配置放在哪？** 三种方式（加载器会自动识别，见[第 10 节](#10-文件与目录布局)）：

| 方式 | 做法 | 说明 |
|---|---|---|
| A. **存储文件**（最简单） | 保留 Ventoy 的单个分区，镜像放进 `omloader/images/`。其余什么都不用做：首次启动时加载器会在后台自动创建 `omloader/store.img`（`storage.snapshots.store_file.auto_create`，20G）。也可在加载器里手工创建：`omloader store create --path /mnt/images/omloader/store.img --size 40G`（或 TUI 的 Storage 页）。 | 不需要 Linux 分区。exFAT 不支持稀疏文件，文件会被完整分配。见 [store-file.md](store-file.md)。 |
| B. **`OMLOADER` 分区**（最稳） | 增加一个卷标为 `OMLOADER` 的 ext4（也接受 xfs/btrfs）分区（如 `mkfs.ext4 -L OMLOADER /dev/sdX3`；可在 Ventoy2Disk 的 *选项 → 分区设置 → 保留空间* 里预留）。 | 少一层文件系统；真正的 `OMLOADER` 分区总是优先于存储文件。 |
| C. **都不要** | 自动创建被禁用/无法进行（`auto_create: false`、宿主只读、空间不足）。 | 快照/缓存只在内存里，关机即丢（日志里会显示 `SNAPOK=0`）。适合试用。 |

**OMLOADER 分区 / `store.img` 容量建议。** 经验公式：

`大小 ≈ (虚拟机数量 × vm_root_size + 快照预留) ÷ (1 − min_free_percent)`；`vm_root_size` 默认 20G，快照预留取虚拟机部分的 50%（快照很多时再加），`min_free_percent` 默认 10%（低于它加载器会拒绝创建/启动）。容器另加其 `upper` 目录的增长量（通常几百 MB 到几 GB）。

| 虚拟机数 | 虚拟机盘（×20G） | + 50% 预留 | ÷ 0.9 | 推荐值 |
|---|---|---|---|---|
| 1 | 20G | 30G | 34G | **40G**（实际最低 30G） |
| 2 | 40G | 60G | 67G | **80G** |
| 4 | 80G | 120G | 134G | **150G** |

原因：每台虚拟机用 dm-snapshot，其 COW 文件（`snapshots/<image>/<id>.cow`）最大可长到扩容后的虚拟大小（`vm_root_size`）；每个快照/分支各有一份 COW；数据卷和下载缓存（`cache/`）也在存储里。COW 在 ext4/xfs/btrfs 上是稀疏文件，所以每台 20G 是最坏情况，轻度使用远小于此。基础镜像（`base.raw`、`rootfs.squashfs`）放在**数据分区**的 `omloader/images/`，不占存储（仅在没有数据分区时才放进存储）。`snapshot flatten` 会把新镜像（最大为扩容后大小，如 20G）写进 images 目录，`export --raw/--qcow2/--squashfs` 写到你指定的路径：请在目标位置预留空间，而不是存储里。自动创建的 `store.img` 默认 **40G，够约 1 台虚拟机**。首次启动前可在 `omloader/boot.yaml` 设 `storage.snapshots.store_file.size: 80G`，或手工创建：`omloader store create --path /mnt/images/omloader/store.img --size 80G`（TUI Storage 页有扩容向导，见 [store-file.md](store-file.md)）。exFAT 上文件会被完整分配，需要 U 盘有同样多的剩余空间。

**哪个分区是数据分区？** 1. 内核参数 `omloader.data=LABEL=x|UUID=x|/dev/x` 指定的分区；2. 卷标为 `VTOYDATA` 的分区；3. 否则就是**存放 ISO 文件的那个分区**，不管卷标是什么（例如 `VHDX`），无需改名。
**NTFS** 处处可用，包括存放 ISO 的分区：第一阶段优先用内核驱动（`ntfs3`，否则 7.x 的 `ntfs`），失败再回退 ntfs-3g（FUSE）。若 Windows 让卷处于休眠（快速启动）或脏状态，则以**只读**挂载（镜像可用，其上的存储文件不可用）。

## 4. 首次启动

在 Ventoy 主菜单按 **F6**，选 `omloader mini`（或等 8 秒超时自动进入）。GRUB 对 ISO 做 loopback，加载内核和 initrd，并把 payload（`omloader/inject/omloader-payload.cpio.gz`）作为额外 initrd 一起加载；第一阶段找到 ISO（F6 条目会传 `omloader.isofile=`），基于 Debian 的加载器启动（通常一分钟内，USB 慢时更久），**TUI** 出现在 tty1 和串口控制台。除非配置，否则不会自动启动任何镜像。
payload 缺失会明确报错（菜单打印路径与处理办法，或底座以普通 root 登录、没有 omloader 启动），绝不静默跳过。**Debian live** 条目走同样的流程（`boot=live findiso=...`，只有控制台，不启动 Debian 桌面），由 payload 钩子 `zz-omloader` 把 omloader 拷进 live 根。底座只由你在 F6 里选的条目决定：没有 `boot.mode`（也没有任何其他 `boot.yaml` 键）。

- **带倒计时的自动启动**（F6 条目的内核行是固定的）：在数据分区创建 `omloader/boot.yaml`：
  ```yaml
  boot:
    default_image: ubuntu-noble   # 留空/不写 = 显示 TUI；`last` = TUI 上次启动的镜像
    default_snapshot: current     # current | base | 快照标签（标签/base = 一次性启动）
    timeout: 10                   # 秒；按任意键取消倒计时并打开 TUI
  ```
  TUI 立即打开并在底部显示横幅 `Booting ubuntu-noble (current) in N s -- press any key to cancel`（首帧画出后才开始计时，且不短于 5 秒；不会等待查看者，VNC 连接得比这更晚就可能错过）。按任意键取消并留在 TUI；否则按预选的镜像+快照启动，效果与按 Enter 相同。`boot.ui: shell` 时改由 shell 在 tty1/串口打印倒计时。
- 在 TUI 里按 `S`（或 `q` 退出）进入 root shell（自动登录）。`poweroff` / `reboot` 照常使用，加载器会干净地卸载分区。
- 状态行 `OMLOADER_LOADER: snap=... images=...`（串口控制台 / `journalctl -u omloader-mounts`）说明找到了哪个存储与镜像分区。

### 无人值守启动（不按任何键直接启动指定镜像）

两个倒计时串联：**Ventoy** 打开 F6 菜单并启动 `omloader mini`，然后 **omloader** 选镜像。

1. **Ventoy 一侧**：数据分区上的 `ventoy/ventoy.json`（Ventoy 自己的配置；压缩包只附带 `ventoy/ventoy.json.example`，请手工合并，不要覆盖已有的 `ventoy.json`）：
   ```json
   {
     "control": [
       { "VTOY_DEFAULT_IMAGE": "F6>omloader mini (/omloader/omloader-mini.iso)" },
       { "VTOY_MENU_TIMEOUT": "5" },
       { "VTOY_SECONDARY_BOOT_MENU": "0" }
     ]
   }
   ```
   `F6>` 之后的文字必须与 `ventoy/ventoy_grub.cfg` 第一项的标题完全一致（两处一起改）。5 秒无按键后 Ventoy 打开 F6 菜单，菜单再过 8 秒启动第一项（`omloader mini`）。
2. **omloader 一侧**：同一分区上的 `omloader/boot.yaml`：
   ```yaml
   boot:
     default_image: ubuntu-noble   # 或 `last` = TUI 上次启动的镜像（需要 remember_last，默认开启）
     default_snapshot: current     # current | base | 快照标签（标签/base = 一次性启动）
     timeout: 10                   # 秒
   ```
   加载器起来后显示倒计时横幅，然后启动该镜像。

**取消：** 在 Ventoy 菜单倒计时内按任意键（如方向键）即可停止；在 F6 菜单里手动选择条目；omloader 倒计时期间按**任意键**（键盘或串口控制台）即打开 TUI。
**内核参数：** 在 F6 菜单里对条目按 `e`，在 `linux` 行末追加如 `omloader.image=ubuntu-noble omloader.snapshot=current`：立即启动、没有倒计时（优先于 `boot.yaml`）。更多参数见 `boot.extra_cmdline_flags`（[第 11 节](#11-内核命令行参数omloader)）。
**故障排查：** *Ventoy 显示菜单并一直等待* → `VTOY_DEFAULT_IMAGE` 与 F6 第一项标题不完全一致（或 `ventoy.json` 不在第一分区的 `ventoy/` 下）。*F6 没有 omloader 菜单* → 缺少 `ventoy/ventoy_grub.cfg`。*F6 菜单提示 “omloader payload missing”* → 缺少 `omloader/inject/omloader-payload.cpio.gz`。*没有 `omloader live` 条目* → `omloader/lives/` 里没有 `*.iso`。*进入了 TUI 而不是镜像* → 找不到/无效的 `boot.yaml`（`omloader config validate -c boot.yaml`）、`default_image` 为空、`last` 尚无记录，或按过键。快照要持久保存需要存储（第 3 节）。也可从 Ventoy 主列表直接启动 `omloader-mini.iso`（memdisk 模式无效，见 [ventoy.md](ventoy.md)）：此时第一阶段从分区上读取 payload 文件。*（仅在 QEMU 中验证，真机未测试。）*

### 加载器如何选择 ISO / 数据分区 / 配置 / 存储
| 项目 | 顺序（先匹配者生效） |
|---|---|
| mini ISO（第一阶段） | `omloader.live=`/标签 `OMLOADER_LIVE` > 含 `live/live.squashfs` 的任意块设备（光驱、`/dev/mapper/*`、磁盘）> iso-scan：先查看起来像 Ventoy 的分区；每个分区内 `omloader.isofile=`（F6 条目传 `/omloader/omloader-mini.iso`）> `VTOY_DEFAULT_SEARCH_ROOT` > `VTOY_DEFAULT_IMAGE` > `omloader/omloader.iso`、`omloader/omloader-*.iso`、`/omloader.iso`、`/ISO/omloader.iso` > 标签为 `OMLOADER_LIVE` 的任意 `*.iso`（见 [ventoy.md](ventoy.md)） |
| Debian live | 不经第一阶段：F6 条目用 live-boot（`findiso=`）启动 `omloader/lives/<名称>.iso`；存放它的分区就是数据分区 |
| payload | F6 菜单的额外 initrd > （仅 mini）第一阶段从存放 ISO 的分区读取 `<data>/omloader/inject/omloader-payload.cpio.gz` > 报错，只有裸底座 |
| 数据分区 | `omloader.data=` > 标签 `VTOYDATA` > 存放 ISO 的分区 |
| `boot.yaml` | 数据分区的 `omloader/boot.yaml` > `OMLOADER` 分区 > ISO 所在分区 |
| 存储 | **任意**磁盘上标签为 `OMLOADER` 的 ext4/xfs/btrfs 分区 > `omloader/` 下的存储文件（见 [store-file.md](store-file.md)）> 内存（不持久） |

警告：内置磁盘上的 `VTOYDATA` 或 `OMLOADER` 标签同样会被识别；不同分区上有多个 omloader mini ISO 会有歧义（按上述顺序取第一个，请查看 `OMLOADER_STAGE1: iso:` 日志行）。

## 5. 获取镜像

镜像位于 `omloader/images/<名称>/`（`image.yaml` + `lxd-vm` 的 `base.raw` 或 `lxd-container` 的 `base.squashfs`）。三种方式：

1. **在加载器里拉取**（需要网络）。在 TUI 的 *Pull* 页（`2`）选择，或用命令行：
   ```sh
   omloader images list --os ubuntu --type vm            # 浏览目录（--type container|vm）
   omloader pull lxc:ubuntu/noble --vm --name ubuntu-noble --out /mnt/images/omloader/images
   omloader pull lxc:debian/bookworm --container --name debian-bookworm --out /mnt/images/omloader/images
   ```
   源与镜像站（官方、USTC、南大、清华、CERNET……）：`omloader source list`、`omloader source test`、`--source S --mirror M|auto|official`、`mirror_policy.region_preset: cn`。
   全部说明见 [sources.md](sources.md)。下载会校验 sha256 并缓存（`/mnt/snap/cache`，`omloader cache ls|gc`）；`--offline` 绝不联网。
2. **导入已有文件**（LXD 导出：含 `rootfs.squashfs` 的目录或 `lxd.tar.xz`；VM 为 `disk.qcow2`）：
   ```sh
   omloader import lxd /path/to/lxd-container-dir --name mybox --out /mnt/images/omloader/images
   omloader import lxd-vm /path/to/disk.qcow2 --name myvm --out /mnt/images/omloader/images     # 转成 base.raw；--no-probe 跳过内核探测
   omloader import lxd-vm /path/to/disk.qcow2 --name myvm --out /mnt/images/omloader/images --compress   # 存为 base.raw.sqfs（zstd squashfs），见下
   ```
   导入也可在任意 Linux 电脑上用发布包里的 `omloader` 完成（`--out` 指向已挂载盘的 `omloader/images/`）；VM 的内核探测需要 root，此时用 `--no-probe` 并自己在 `image.yaml` 里写 `kernel:`。
3. **直接拷贝现成的镜像目录**（`image.yaml` + 基础文件，见[9.3](#93-imageyaml单个镜像的配置)）到盘的 `omloader/images/`。

#### 省空间：压缩的 VM 镜像（`format: raw-squashfs`）

普通 `base.raw` 在 exFAT/vfat 上（无稀疏文件）要占满整个虚拟大小。加 `--compress` 后，磁盘存为 `base.raw.sqfs`：一个 zstd squashfs（256K 块），里面只有一个文件 `base.raw`；通常只占磁盘大小的 15-50 %，空块不占空间（全新 1 GiB 的 Debian 测试盘：159 MiB）。加载器以只读方式挂载它，把内部的 `base.raw` 作为 dm-snapshot 的 origin；快照、回退、flatten、export 用法不变。`image.yaml` 会写 `format: raw-squashfs`、`base: base.raw.sqfs`、`raw_size: <磁盘字节数>`，`sha256` 是 `.sqfs` 文件的校验和。默认仍是 raw，两种格式可并存。

```sh
omloader import lxd-vm disk.qcow2 --name myvm --out DIR --compress      # 导入时压缩（pull lxc:... --vm --compress 同理）
omloader images compress myvm --images-root /mnt/images/omloader/images # 就地转换已有 raw 镜像（离线；成功后删除 base.raw，--keep-raw 保留）
omloader snapshot flatten myvm V1 --name myvm-v1 --compress             # flatten 成压缩镜像
```

说明：需要 `mksquashfs`（Debian 加载器自带；其他 PC 上 `apt install squashfs-tools`）。客户机内核需要 `squashfs` 模块（Debian/Ubuntu 内核都有，会自动加入客户机 initramfs）；此时客户机里会挂载数据分区的文件系统，而不是普通 raw 基础盘用的 FIEMAP 映射。随机读要解压 256K 块（QEMU 中测试盘顺序读约 650-720 MB/s，raw 约 2.4 GB/s；虚拟机正常启动运行，CPU 较慢时重 IO 负载会略慢）。转换 10 GiB 以上的镜像要几分钟，并需要输出所需的剩余空间（工具会先估算、事后核对；若压缩毫无收益则保留 raw）。不要转换正在运行/使用中的镜像。

**导入 VM 磁盘前，请先在客户机里把空闲空间清零或 trim**，这样空闲块可被压成几乎零，raw/qcow2 也更小。Linux 客户机：`sudo fstrim -av`（磁盘支持 discard/精简配置时），否则一次性写零：`sudo zerofree -v /dev/vdaX`（文件系统需未挂载/只读），或 `dd if=/dev/zero of=/zero bs=1M; rm /zero; sync`。然后再导出/转换（`qemu-img convert -O qcow2 -c ...` 或这里的 `--compress`）。

**最佳实践：一个底座，多个分支。** 不要把同一个系统导入多次。只导入一次，用这个底座的快照/分支（`omloader snapshot create/revert`、`--snapshot LABEL`）；每个分支只在自己的 COW 层里保存改动。只有确实需要独立镜像（比如链太长）时才用 `snapshot flatten`，并尽量加 `--compress`。

桌面环境（哪些源有现成的桌面 VM、如何给服务器镜像加桌面）：[desktops.zh-CN.md](desktops.zh-CN.md)。

**ISO 里有什么：** `omloader-mini.iso` 是纯 Debian stable live 基础系统（内核、驱动、固件、基础工具、stage 1）；`omloader` 二进制、脚本、unit 和 TUI 来自 payload `omloader/inject/omloader-payload.cpio.gz`。用 `omloader version --long` 查看具体版本（读取 `/etc/omloader-release`，TUI 的 `?` 帮助里也有）；不启动也能看：ISO 根目录的 `omloader-release` 和 `packages.txt`（Release 另附 `omloader-<ver>-packages.txt`）。

校验手写配置：`omloader config validate -c omloader.yaml -i omloader/images/NAME/image.yaml`；`omloader config show --resolved` 会显示每个值及其来源层/行号。

## 6. 默认账号与安全

每个镜像——LXD 容器、LXD VM 和实验性 OCI——启动时都会得到**公开的默认登录**：用户 **`oci`**，密码 **`Oci123`**（sudo 需密码），`root` 使用同一密码，并以 `oci` 在控制台（tty1 与串口）自动登录。
**任何能接触到客户系统控制台或网络服务的人都知道这个密码，请在联网前修改：**

```yaml
# VTOYDATA 上的 omloader/boot.yaml（对所有镜像生效）
guest_defaults:
  autologin: false
  root_password_hash: "!"        # 锁定 root；或 $6$... 哈希（优先于明文 root_password）
  users:
    - {name: alice, password_hash: "$6$...", sudo: true, ssh_authorized_keys: ["ssh-ed25519 AAAA... alice@pc"]}
```
单个镜像可在 `image.yaml` 里用 `runtime.users` / `runtime.root_password_hash` / `runtime.autologin` 覆盖 `guest_defaults`（合并规则见 [DEVELOPMENT.md](DEVELOPMENT.md#default-accounts-guest_defaults-all-image-types)）。
加载器只写入镜像自己的 COW 层，从不修改基础镜像。哈希可用 `openssl passwd -6` 生成。

## 7. 终端界面 TUI

默认启动 `omloader tui`。按键：`1`–`5` 切换标签页（Images、Pull、Storage、Network、Settings），方向键/`j`/`k`，Enter，Esc，`?` 或 `F1` 查看当前页帮助，`S` 进 shell，`P` 重启/关机，`q`/Esc 退出到 shell，`Ctrl+C` 取消正在运行的操作（不会退出 TUI）。
**一键启动**（没有子菜单；只有会丢数据时才确认一次）：

| 位置 | 按键 | 作用 |
|---|---|---|
| Images | `Enter` / `n` | base image 行只是模板：打开新建实例表单（名字可选，留空 = 下一个空闲编号）；实例行上 `Enter` 启动该实例（继续它自己的 `current`）；上次启动的镜像会被预选 |
| Images | `o`/`→`、`Space`/`m` | 打开快照树（选中镜像或实例的）、操作菜单；实例行上 `d` 删除（会确认） |
| 快照树 | 在 `current` 上 `Enter` | 立即启动（在 live 状态所在的快照上也一样） |
| 快照树 | 在冻结快照或 `base` 上 `Enter` | 把 live 状态还原到它并启动。**若 live 状态有改动，弹出一个对话框提示改动将丢失**（`Enter`/`y` = 还原并启动，**`K` = 先把当前状态存为快照**——标签默认 `snap-YYYYMMDD-HHMM`，回车接受——`Esc`/`n` = 取消）。没有改动（从未启动/懒创建）则不弹窗 |
| 快照树 | `s`、`r`、`d`、`Space`/`m` | 创建快照、只还原不启动（同一对话框）、删除（会确认）、操作菜单（终端支持时也可用 `Alt+Enter`/`Ctrl+Enter`） |

删除、prune/GC、存储和实例操作仍保留确认；启动与还原只有上面这一个对话框。实例——一个基础镜像，多个实例：[第 8 节](#8-快照流程)。

完整按键与界面说明、颜色/ASCII 降级、控制台字体规则见 [tui.md](tui.md)。界面目前只有英文。`boot.ui: shell` 或内核参数 `omloader.ui=shell` 可改为启动到 shell。

## 8. 快照流程

模型（类似虚拟机）：**`base`** 是原始只读镜像；**`current`** 是唯一的可写实时状态；带标签的**快照**是冻结点。启动 `current` 是*继续*它（每次启动不新增层）。

```sh
omloader snapshot list ubuntu-noble --tree
omloader snapshot create ubuntu-noble before-upgrade --note "clean install"   # 把 current 冻结成快照，并在新的空层上继续
omloader snapshot revert ubuntu-noble before-upgrade [--keep experiment]      # 丢弃 current（或用 --keep 先存为快照），从标签（或 "base"）继续
omloader snapshot delete ubuntu-noble before-upgrade                          # 容器（overlay）镜像会把它合并进子层；VM（dm-snapshot）镜像拒绝：请用 flatten
omloader boot --image ubuntu-noble                                            # 继续 current
omloader boot --image ubuntu-noble --snapshot before-upgrade                  # 临时：在其上加一层一次性层，不保留
omloader boot --image ubuntu-noble --ephemeral                                # 在 current 之上一次性启动
```
**快照只能在镜像启动之前，于加载器（命令行/TUI）里创建、回滚、删除。** 正在运行的系统无法打快照或回滚：先关机、回到加载器，再管理快照（不支持热快照）。
另有 `snapshot tag|untag|note|gc|prune|df|verify|export|flatten`（见[第 13 节](#13-命令行参考)）。声明为 `snapshot: false` 的数据卷在各层之外，`revert` 不会影响它。
VM 客户系统通过 `kexec` 启动，关机时无法卸载存储，所以下次进入加载器时存储 ext4 可能需要日志回放（自动完成）。

### Instances（一个基础镜像，多个实例）

一个基础镜像可以派生出多个**实例**，每个都是独立的系统：自己的快照树（`<snap-root>/<镜像>-<后缀>/`）、自己的数据卷、自己的主机名。键为 `<镜像>-<后缀>`：后缀可以是**空**（默认实例，就是镜像本身）、**数字** >= 1（自动分配最小空闲号）或**自定义名**（`[A-Za-z0-9]{1,24}`，不含 `-`/`_`/`.`）。镜像名本身可含 `-`（如 `ubuntu-24-04`），所以键的解析先精确匹配镜像名，否则在最后一个 `-` 处拆分。

```sh
omloader instance create ubuntu-noble                # 下一个空闲编号
omloader instance create ubuntu-noble dev            # 自定义名
omloader instance list [--image ubuntu-noble]        # 别名 ls
omloader instance rm ubuntu-noble dev [--with-data]  # 删它的快照树（--with-data 连数据卷）
omloader boot --image ubuntu-noble --instance 1      # 启动实例 1
omloader boot --image ubuntu-noble --instance dev    # 启动具名实例
omloader snapshot list ubuntu-noble --instance dev   # 该实例的快照树
```

- 默认实例**就是**镜像本身：`instance rm` 只删带后缀的实例；删默认实例用 `images rm`（会列出依赖它的实例和孤儿快照目录，`--with-data` 连数据卷）。
- **TUI**：Images 列表里每个镜像下面缩进列出它的实例（`#0` = 默认实例，`#1`……或具名）。base image 行只是模板：`Enter`/`n` 打开新建实例表单（名字可选，留空 = 下一个空闲编号，从基础/默认 `init.json` 预填）。实例行上：`Enter` 启动、`o` 打开它自己的快照树、`d` 删除（见 [tui.md](tui.md)）。
- **不并行**：metal 是 `kexec`——启动即替换正在运行的系统，所以同一时刻只有一个实例在跑（启动由 `/run/omloader/boot.lock` 串行化，运行中的实例靠 `in-use.json` 标记尽力检测）。实例是彼此独立的系统，不是并发系统。（WSL 加载器共享内核，可以并行跑多个。）
- 每个实例有自己的 `init.json`（在实例的 snap 目录里）；首次启动向导从基础/默认的那份预填（主机名默认 = 键的 sanitized 形式）。实例快照的 `snapshot flatten` 默认名 `<key>-flat-<label>`。

## 9. 配置参考

三类 YAML 文件，全部可选（每项都有内置默认值）：

| 文件 | 位置 | Schema |
|---|---|---|
| 全局配置 `omloader.yaml` / **`boot.yaml`**（格式与键相同；盘上通常叫 `boot.yaml`） | `<数据分区>/omloader/boot.yaml`、`<OMLOADER>/omloader/boot.yaml`、`<ISO 所在分区>/omloader/boot.yaml`（取第一个存在的）；命令行：`-c FILE` | [`schema/omloader.schema.json`](../schema/omloader.schema.json) |
| 内置默认值 `configs/defaults.yaml` | 嵌入二进制；见 [9.1](#91-全局配置omloaderyaml--bootyaml) | 同上 |
| `sources.yaml`（镜像源与 mirror 目录） | 内置 `configs/sources.yaml`、ISO 内 `/etc/omloader/sources.yaml`，然后是你放在 `<数据分区>/omloader/sources.yaml` 的副本…… | [`schema/sources.schema.json`](../schema/sources.schema.json)、[sources.md](sources.md) |
| 单镜像 `image.yaml` | `<images>/<名称>/image.yaml` | [`schema/image.schema.json`](../schema/image.schema.json) |

层次：内置默认值 < `omloader.yaml`/`boot.yaml` < `image.yaml`，按键深度合并。未知键会报错（附文件和行号）。大小可写 `512M`、`20G`、`1.5G` 或字节数。
标记**保留**的键会被接受和校验，但当前代码尚未使用。

### 9.1 全局配置（`omloader.yaml` / `boot.yaml`）

**`storage`**

| 键 | 类型 | 默认值 | 含义 |
|---|---|---|---|
| `storage.images.label` | 字符串列表 | `[VTOYDATA, OMLOADER]` | **保留。** 加载器脚本自己按卷标 `VTOYDATA`（镜像）和 `OMLOADER`（存储）查找。 |
| `storage.images.path` | 字符串 | `/omloader/images` | 命令行 `--images-root` 的默认值。在加载器里会显式传 `/mnt/images/omloader/images`。 |
| `storage.snapshots.label` | 字符串 | `OMLOADER` | **保留**（卷标 `OMLOADER` 固定写在 `mounts.sh` 里）。 |
| `storage.snapshots.path` | 字符串 | `/snapshots` | 命令行 `--snap-root`/`--root` 的默认值。在加载器里为 `/mnt/snap/snapshots`。 |
| `storage.snapshots.fs_required` | 列表 | `[ext4, btrfs, xfs]` | **保留**（加载器固定接受这几种文件系统）。 |
| `storage.snapshots.fallback` | `tmpfs` \| `none` | `tmpfs` | **保留**（没有存储时加载器总是用内存）。 |
| `storage.snapshots.store_file.enabled` | bool | `true` | 在宿主分区上查找 ext4 存储文件（[store-file.md](store-file.md)）。 |
| `…store_file.path` | 字符串 | `""` | 宿主分区内的确切路径，优先检查。 |
| `…store_file.glob` | 列表 | `[/omloader/store.img, /omloader/*.dat, /omloader/*.img, /ventoy/*.dat]` | 宿主分区内的匹配模式，按此顺序，先匹配者胜；只有 ext4 卷标为 `OMLOADER` 的文件才算（`e2label` 或 `CreatePersistentImg.sh -l OMLOADER`）；Ventoy 的 `vtoycow` 文件会被忽略。 |
| `…store_file.auto_create` | 布尔 | `true` | 没有 OMLOADER 分区/文件且宿主可写时，启动时自动创建 `omloader/store.img`（只读、`omloader.store=off`、剩余空间不足 大小+1 GiB 时跳过；≥ 4G 时缩小到可用空间）。 |
| `…store_file.host_match.label` / `.uuid` | 字符串 | `""` / `""` | 可选：限制哪个数据分区可存放该文件（空 = 数据分区：VTOYDATA，否则是存放 ISO 的分区；uuid 优先于卷标；不匹配则不搜索存储文件）。 |
| `…store_file.size` | 大小 | `40G` | 自动创建的存储文件大小，也是 `omloader store create` 的默认大小（与下载缓存 `cache.max_size_gb` 无关）。 |
| `…store_file.prealloc` | `auto`\|`yes`\|`no` | `auto` | `auto` = exFAT/vfat 上完整分配（无稀疏文件），其他文件系统为稀疏。 |

**`snapshot`、`verify`**

| 键 | 类型 | 默认值 | 含义 |
|---|---|---|---|
| `snapshot.max_chain_depth` | 整数 ≥ 1 | `5` | 一个镜像的最大层数（作为 `image.yaml snapshots.max_chain_depth` 的初值）；更深时启动/创建会被拒绝。 |
| `snapshot.persistent` | bool | `true` | **保留。** |
| `snapshot.retention.keep_last` | 整数 ≥ 1 | `10` | `snapshot prune` 保留最新的这么多个快照。 |
| `snapshot.retention.min_free_percent` | 整数 0–99 | `10` | 空间保护：存储剩余空间低于该百分比时拒绝创建/启动。 |
| `snapshot.retention.keep_tagged` | bool | `true` | `prune` 绝不删除带标签（tag）的快照。 |
| `verify.base_checksum` | `sha256`\|`skip` | `sha256` | 启动时按 `image.yaml sha256` 校验基础镜像；`skip` 关闭。 |

**`boot`**

| 键 | 类型 | 默认值 | 含义 |
|---|---|---|---|
| `boot.default_image` | 字符串 | `""` | 内核命令行没有 `omloader.image=` 时，倒计时 `timeout` 秒后自动启动的镜像。空 = TUI/shell；`last` = TUI 上次启动的镜像。 |
| `boot.timeout` | 整数 ≥ 0 | `10` | 倒计时秒数，在 TUI 内以横幅显示（按任意键取消；TUI 的倒计时不会短于 5 秒）。 |
| `boot.remember_last` | 布尔 | `true` | TUI 把上次启动的镜像/快照记录到 `<数据分区>/omloader/last-boot`（3 行：镜像、快照、`ephemeral`），下次预选；`default_image: last` 会自动启动它。不可写则静默跳过。 |
| `boot.default_snapshot` | 字符串 | `current` | `current`、`base` 或快照标签（标签/base 为一次性层）。同时是 `omloader boot --snapshot` 的默认值。 |
| `boot.kernel_cmdline_extra` | 字符串 | `""` | 追加到 **VM** 客户系统内核命令行（在 `image.yaml kernel.cmdline` 之后）。 |
| `boot.extra_cmdline_flags` | 列表 | `[]` | 不带前缀的 `omloader.*` 参数，效果等同写在内核行，如 `[poweroff_on_fail=1, experimental=oci]`。 |
| `boot.vm_fix_esp_fstab` | bool | `true` | VM 客户系统：把其 `/boot/efi` 的 fstab 条目标为 `nofail`（ESP 不会被映射；避免 90 秒的紧急模式超时）。 |
| `boot.ui` | `tui`\|`shell` | `tui` | 没有自动启动时的控制台。内核参数 `omloader.ui=` 优先。 |

没有 `boot.mode`：它已被移除（未知键会报错）。底座（mini 或 Debian live ISO）在 Ventoy F6 菜单里选择，见[第 3 节](#3-安装到-ventoy-盘)。

**`data`、`devices`** —— 全部**保留**（接受并校验，当前不起作用；数据卷是按镜像声明的，见 9.3）：
`data.default_backend`（`dir`；可选 `dir ext4-file partition disk network`）、`data.default_vm_backend`（`ext4-file`）、`data.default_location`（`/OMLOADER/data`）、`data.auto_home_volume`（`true`）、
`data.fallback_if_missing`（`system-layer`；`fail`、`tmpfs`）、`devices.policy`（`isolate`；`passthrough`、`hide`）、`devices.windows_ntfs`（`ro_or_hide`；`ro`、`hide`、`rw`）、`devices.hibernated_fs`（`refuse`；`ro`、`ignore`）。

**`network`、`mirror_policy`、`cache`、`policy`**

| 键 | 类型 | 默认值 | 含义 |
|---|---|---|---|
| `network.timeout_sec` | 整数 ≥ 1 | `15` | HTTP 超时。 |
| `network.retries` | 整数 ≥ 0 | `3` | 每个请求的重试次数。 |
| `network.proxy` | URL | `""` | 所有下载使用的 `http://`、`https://` 或 `socks5://` 代理。 |
| `network.no_proxy` | 字符串 | `""` | 逗号分隔的不走代理的主机、域名后缀（`.lan`）或 CIDR。 |
| `network.extra_ca` | 路径 | `""` | 额外 CA 证书的 PEM 文件（如公司代理的 CA）。 |
| `network.dns` | 列表 | `[]` | **保留**（仅供参考；解析器是 systemd-resolved，用 DHCP 下发的 DNS）。 |
| `mirror_policy.strategy` | `fallback`\|`fastest`\|`mirror-only` | `fallback` | `fallback`：先官方后镜像站；`fastest`：探测并选最快；`mirror-only`：从不使用官方服务器。 |
| `mirror_policy.health_check` | bool | `true` | **保留。** |
| `mirror_policy.cache_ttl_hours` | 整数 ≥ 0 | `24` | 缓存的目录索引多久内视为新鲜（`cache.offline: auto`）。 |
| `mirror_policy.region_preset` | 字符串 | `global` | `cn`：同时把所有源里 `region: cn` 的服务器作为后备。 |
| `cache.path` | 路径 | `/OMLOADER/cache` | 下载缓存；该默认值在存储已挂载时表示加载器里的 `/mnt/snap/cache`。 |
| `cache.max_size_gb` | 整数 ≥ 0 | `20` | `omloader cache gc` 的默认上限。 |
| `cache.offline` | `auto`\|`on`\|`off` | `auto` | `on` = 绝不联网（只用缓存）；`off` = 总是检查上游；`auto` = 缓存新鲜就用，否则联网。 |
| `policy.allow_online` | bool | `true` | `false` = 全部离线模式。 |
| `policy.allowed_sources` | 列表 | `[]` | 仅允许这些源名称（空 = 全部）。 |

**`sources`、`default_source`** —— 与 `sources.yaml` 的键相同（见 [sources.md](sources.md)）；`default_source` 默认 `lxc-images`。每个源：`type`（`simplestreams`\|`oci-registry`\|`http`\|`local`）、
`url`、`mirrors`（纯 URL 列表）、`proxy`（`direct` = 不用代理）、`rewrite`（`[{from, to}]`）、`title`、`note`、`enabled`、`mirror`（`official`\|`auto`\|服务器 id）、`servers.<id>`（`title`、`url`、`path`、`region`、`note`、`enabled`、`rewrite`）。

**`experimental`**：`experimental.oci_images`（bool，默认 **`true`**）—— 实验性的 Docker/OCI 镜像导入、拉取与启动；设为 `false` 关闭（也可用 `OML_EXPERIMENTAL=off`、`omloader.experimental=off`；`oci` / `--experimental-oci` 强制开启）。

**`guest_defaults`**（公开的默认值，见[第 6 节](#6-默认账号与安全)）

| 键 | 类型 | 默认值 | 含义 |
|---|---|---|---|
| `guest_defaults.hostname` | 字符串 | `image` | `image` = 镜像名转成 RFC 1123 标签（`vm-ubuntu-noble`），`keep` = 保留客户系统自己的，或写一个具体名字。`runtime.hostname` 优先。 |
| `guest_defaults.autologin` | bool | `true` | 控制台自动登录（tty1 与 ttyS0）。 |
| `guest_defaults.autologin_user` | 字符串 | `oci` | 自动登录账号（不在用户列表里时回退为 root）。 |
| `guest_defaults.root_password` | 字符串 | `Oci123` | root 明文密码（由加载器哈希）。不能与 `root_password_hash` 同时设置。`root_password_hash: '!'` 锁定 root。 |
| `guest_defaults.root_password_hash` | 字符串 | – | `$6$…` crypt 哈希、`!` 或 `*`。 |
| `guest_defaults.users[]` | 列表 | 一个用户 `oci` | 离线创建的账号：`name`、`password` 或 `password_hash`、`groups`、`shell`（绝对路径）、`sudo`（bool）、`ssh_authorized_keys`。默认：`{name: oci, password: Oci123, sudo: true, groups: [sudo]}`。 |

示例：[`examples/omloader.yaml`](../examples/omloader.yaml) 与随附的 [`configs/defaults.yaml`](../configs/defaults.yaml)。

### 9.2 `sources.yaml`

定义镜像从哪里来。内置：`lxc-images`（images.linuxcontainers.org 及清华、南大、USTC、CERNET 等镜像站）、`lxd-images`、`ubuntu-releases`、`ubuntu-daily`、`dockerhub`（实验性）。
压缩包已附带 `<数据分区>/omloader/sources.yaml`（直接编辑它），它会合并到内置目录之上（后者优先；`enabled: false` 关闭某个源）。顶层只允许 `sources` 与 `default_source`。
完整格式、合并规则和已验证的镜像站列表见 [sources.md](sources.md)。

### 9.3 `image.yaml`（单个镜像的配置）

位于 `<images>/<名称>/image.yaml`；由 `pull`/`import` 写出，也可手工编辑。必填：`name`、`type`、`format`、`base`。

| 键 | 类型 | 默认值 | 含义 |
|---|---|---|---|
| `name` | 字符串 | – | 镜像名（= 目录名；不含路径分隔符）。 |
| `type` | `lxd-vm` \| `lxd-container` \| `oci` | – | `lxd-vm`：整盘镜像，用自带内核经 `kexec` 启动（**不是**虚拟化；旧写法 `vm` 已被拒绝）。`lxd-container`：根文件系统跑在加载器内核上。`oci`：实验性（默认开启）。 |
| `format` | `raw` \| `raw-squashfs` \| `squashfs` | – | `lxd-vm` 必须是 `raw` 或 `raw-squashfs`（zstd squashfs，内含一个 `base.raw`，需要 `raw_size`；见第 5 节）；容器/oci 必须是 `squashfs`。 |
| `raw_size` | 字节 | – | 仅 `raw-squashfs`：squashfs 内磁盘镜像的大小（由 `--compress` / `images compress` / `flatten --compress` 写入）。 |
| `base` | 路径 | – | 基础文件：相对镜像目录（`base.raw` / `base.raw.sqfs` / `base.squashfs`，pull/import 写出的形式）或加载器文件系统上的绝对路径。`boot` 不支持 `://` URL。 |
| `sha256` | 64 位十六进制 | – | 基础文件校验和（`raw-squashfs` 为 `.sqfs` 文件的校验和），启动时校验（`verify.base_checksum`）。 |
| `kernel.path` | 客户系统内路径 | – | VM：客户根文件系统里的内核（如 `/boot/vmlinuz`）。VM 启动必填。 |
| `kernel.initrd` | 客户系统内路径 | – | VM：initrd（需要同时有 `kernel.path`）。 |
| `kernel.cmdline` | 字符串 | – | VM：内核命令行（`root=`/`ro`/`rw` 会被加载器替换；之后追加 `boot.kernel_cmdline_extra`）。 |
| `kernel.root_partition` | 整数 ≥ 0 | `0` = 自动 | VM：根分区编号（自动检测第一个 ext4/xfs 根）。 |
| `kernel.inject_modules` | 列表 | – | VM：要放进注入 initrd 的额外客户内核模块（如 `[dm_snapshot, overlay]`）。 |
| `snapshots.mode` | `dm-snapshot`\|`overlayfs` | 按类型 | `lxd-vm` = `dm-snapshot`，容器 = `overlayfs`（其他值被拒绝）。 |
| `snapshots.path` | 路径 | `<snap-root>/<名称>` | 快照树与各层的位置。 |
| `snapshots.max_chain_depth` | 整数 ≥ 1 | 取自 `snapshot.max_chain_depth` | 单镜像的上限。 |
| `runtime.hostname` | 字符串 | `guest_defaults.hostname` | 具体名字，或 `keep`。 |
| `runtime.network` | 字符串 | – | 容器：`dhcp` 安装 DHCP 客户端配置，`none` 不动网络。 |
| `runtime.env` | 字符串→字符串 映射 | – | 容器 init/入口的环境变量。 |
| `runtime.entrypoint` / `runtime.cmd` / `runtime.workdir` | 列表 / 列表 / 路径 | – | 要运行的命令（OCI 风格镜像）；LXD 容器使用自己的 init。 |
| `runtime.autologin` / `runtime.autologin_user` | bool / 字符串 | `guest_defaults` | 控制台自动登录；设置其中任一项则两者都取自镜像（用户为空 = root）。 |
| `runtime.users[]` | 列表 | `guest_defaults.users` | 账号（`name`、`password`\|`password_hash`、`groups`、`shell`、`sudo`、`ssh_authorized_keys`）。只要设置（哪怕 `[]`）就替换默认列表。 |
| `runtime.root_password` / `runtime.root_password_hash` | 字符串 | `guest_defaults` | 替换默认的 root 密码对。 |
| `runtime.shell` | `auto`\|`image`\|`busybox` | `auto` | 容器：客户系统没有 login/getty 或没有 init 时的控制台 shell：`auto` = 镜像自带 shell（有就用），否则把加载器的静态 busybox 绑定挂载进去（不会进入快照）；`image` = 从不用 busybox；`busybox` = 强制。`debug_shell: always\|never` 是旧写法。单次启动覆盖：内核参数 `omloader.shell=`、`omloader boot --shell`、TUI 菜单「Boot with the busybox shell」。shell 能看到整个客户系统（所有进程，无命名空间）；busybox 小工具只是 PATH 的后备，选项比 GNU 工具少。 |
| `runtime.shutdown_sync` | bool | `true` | 容器：安装关机钩子，关机时把加载器分区以只读重新挂载。 |
| `data[]` | 列表 | – | 持久数据卷（仅容器）：`name`、`mount`（客户系统内绝对路径）、`backend`、`path`、`size`、`snapshot`、`shared`。 |
| `data[].backend` | `dir`\|`ext4-file`\|… | – | **已实现：`dir`**（绑定挂载 `<data-root>/<镜像>/<名称>`，默认 data root 为 `/mnt/snap/data`）**和 `ext4-file`**（`<path>` 或 `<data-root>/<镜像>/<名称>.img`，按 `size` 创建，默认 1G）。`partition`、`disk`、`network` 被接受但会警告并跳过。 |
| `data[].snapshot` | bool | `false` | `true` 尚未实现（按持久处理并警告）。 |
| `data[].shared` | bool | `false` | 接受；**保留**。 |

完整示例：[`examples/ubuntu-24.04/image.yaml`](../examples/ubuntu-24.04/image.yaml)。`omloader import … --data name:/mount:backend[:size[:snapshot]]` 可在导入时声明数据卷。

### 9.4 在客户机中使用本机磁盘（`guest_defaults.host_disks`）

**默认开启**（`rw` 模式，与 Ventoy 数据分区可直接读写一致；访问前不会挂载）。本机磁盘以 `<mount_root>/<磁盘>/<名称>`（如 `/mnt/disks/nvme0n1/VHDX`）出现在客户机里，包括存放 ISO/VHDX 与其他文件的 Ventoy NTFS 数据分区。

```yaml
guest_defaults:
  host_disks:
    mode: rw            # rw（默认）| ro | off
    disks: boot         # boot = 仅包含加载器数据分区的那块盘 | all
    mount_root: /mnt/disks
    automount: true     # 虚拟机 fstab 使用 x-systemd.automount
    force_rw_data: true   # 默认；false 则 omloader 数据/存储分区保持只读
```

- `<名称>` = 文件系统 LABEL，否则 GPT 分区名，否则 `p<N>`；仅保留 `[A-Za-z0-9._-]`（最长 32 字符），同盘重名加 `_p<N>`。挂载根目录下的 `README.txt` 有完整列表。
- 可挂载：ntfs、exfat、vfat、ext2/3/4、xfs、btrfs；BitLocker、LUKS、swap、LVM 成员、未知文件系统会跳过。
- 虚拟机（kexec）：加载器读取 GPT/MBR，客户机 initramfs 把整盘映射为一个 dm-linear（`oml-<盘>`），再为每个分区映射 `oml-<盘>p<N>`；store 文件映射也基于同一个整盘设备，因此不会出现分区/整盘占用冲突。fstab 条目（`noauto,x-systemd.automount,nofail`）写入客户机。容器则 bind 挂载加载器自己的挂载点。
- omloader 数据/存储分区默认可读写（与 Ventoy 一致）；设 `force_rw_data: false`（或 `mode: ro`）可保持只读，`mode: off` 则完全不显示本机磁盘。切勿删除或移动 `omloader/store.img` 及 `omloader/` 下任何内容。
- NTFS 需要客户机有驱动（`ntfs3` 模块或 `ntfs-3g`），不少发行版 VM 内核两者都没有（需在镜像里安装 `ntfs-3g`）。若 Windows 启用了快速启动/休眠，卷为脏状态，ntfs3 会拒绝读写挂载：请完全关机（或关闭快速启动）。
- 虚拟机：若客户机内核缺少已映射文件系统所需的模块（如 Ubuntu 云内核未装 `linux-modules-extra` 时的 exfat），加载器会在 kexec 前打印警告，并在 `README.txt` 中加入同样提示（仅改 README，不阻止启动）。
- 仅全局配置（无按镜像覆盖）。

### 9.5 虚拟机根盘大小（`vm_root_size`）

`lxd-vm` 客户机的根是一个与镜像磁盘等大的 dm-snapshot（如 Ubuntu 桌面版仅 4G 且几乎已满）。启动时加载器把 snapshot 的 origin 扩展到 `vm_root_size`（默认 `20G`；基础文件不会被修改，COW 仍为稀疏文件），移动 GPT 备份头，扩展最后一个分区，并对 ext4 执行 `e2fsck -fp` + `resize2fs`（xfs：`xfs_growfs`，btrfs：`btrfs filesystem resize`；MBR 逻辑分区会跳过并警告）。可在 `guest_defaults.vm_root_size` 设置，或在 `image.yaml` 中按镜像设置 `vm_root_size:`（优先）；首次启动对话框的 `disk` 行（lxd-vm 镜像）对该镜像覆盖两者（`keep` = 镜像自身大小）。`0`/`off`/`keep` = 不扩容；基础盘已 >= 该值则不处理。容器不受影响。

限制：根分区必须是最后一个分区且为主分区（GPT，或 MBR/dos 的主分区 1-4；扩展分区容器与逻辑分区会被跳过并告警）。文件系统：ext2/3/4（`e2fsck` + `resize2fs`）、xfs（在加载器内临时以读写方式挂载后执行 `xfs_growfs`）、btrfs（`btrfs filesystem resize max`）；其他文件系统只扩分区不扩文件系统（告警）。任何失败只告警并按原样启动。已扩容启动过快照的镜像不要再改成 `off`（文件系统会超出设备）。该大小只是虚拟大小，实际占用随客户机写入增长（COW 位于存储区）。

### 9.6 首次启动初始化对话框与时钟（`guest:`、`clock:`）

每个镜像（以 `base` 为根的快照谱系）在首次启动前必须由用户确认一次：TUI 显示包含时区、主机名、语言、键盘布局、用户、密码的表单，并标明每项来源（`image` = 镜像自带的 LXD `metadata.yaml` 模板，`default config` = `guest:` / `guest_defaults`）。标为 `image` 且未修改的字段保留镜像自己的值。结果保存为 `<images>/<image>/init.json`，之后所有快照的启动不再询问；`snapshot revert base` 会清除它。未确认初始化的镜像**不参与**自动启动倒计时：TUI 会打开表单并提示 "Image not initialised, confirm to boot."。`omloader boot` 会拒绝此类镜像，除非加 `--accept-defaults`（或内核参数 `omloader.init=accept`，或配置 `guest.init: accept-defaults`）。

应用方式：带 cloud-init 的镜像写入 `/var/lib/cloud/seed/nocloud/` NoCloud 种子（`user-data`、`meta-data`，以及——当客户机自身没有网络配置时（LXD Ubuntu 镜像即如此）——每个 `e*` 网卡 DHCP 的 `network-config`）；systemd 镜像写入 `localtime`、`timezone`、`locale.conf`、`vconsole.conf`（即 `systemd-firstboot` 会写的内容，使其无需再询问）；其他（Alpine/OpenRC）写入 `/etc/localtime`、`/etc/timezone`、`/etc/TZ`。`/etc/adjtime` 按 `clock.rtc` 写入。VM 镜像始终采用对话框中的主机名（LXD VM 镜像的 `/etc/hostname` 是只有 LXD 才会填充的模板，否则客户机会保留构建时名称），并把 LXD VM 镜像自带的 incus-agent/lxd-agent 单元屏蔽（`/etc/systemd/system/<unit> -> /dev/null`）：没有 Incus agent 驱动时它们否则会陷入重启循环。

```yaml
guest:
  timezone: Asia/Shanghai   # IANA 名称（UTC+8，默认值）；可改为 UTC、Europe/Berlin 等
  hostname: "{image}"    # {image} = 规范化后的镜像名
  locale: en_US.UTF-8
  keymap: us
  init: confirm          # confirm | accept-defaults（不弹窗）| skip（不初始化；systemd-firstboot 保持屏蔽）
clock:
  rtc: localtime         # localtime（默认，与 Windows 一致）| utc
```

`guest.timezone` 与 `clock.rtc` 同时作用于加载器自身的时区与 RTC 模式（`timedatectl`）。

**Windows 双系统：** Windows 把硬件时钟当作*本地时间*；默认的 `clock.rtc: localtime` 与之一致，Windows 无需改动。仅 Linux 的机器可设为 `clock.rtc: utc`；若想在有 Windows 时仍用 `utc`，让 Windows 使用 UTC：`reg add "HKLM\SYSTEM\CurrentControlSet\Control\TimeZoneInformation" /v RealTimeIsUniversal /t REG_DWORD /d 1 /f`。

## 10. 文件与目录布局

**代码仓库**（给开发者；详见 [DEVELOPMENT.md](DEVELOPMENT.md#repository-layout)）：

```
oci-metal-loader/
├── cmd/omloader/  internal/        Go 源码（命令行、配置、快照、启动、拉取、TUI）
├── configs/        defaults.yaml, sources.yaml   （嵌入二进制）
├── schema/         omloader / image / sources 的 JSON schema
├── examples/       omloader.yaml, ubuntu-24.04/image.yaml
├── build/          Containerfile, build-iso.sh, mk-iso-inner.sh, stage1-init, grub.cfg, base/rootfs/ + payload/rootfs/（unit 与脚本）, mk-bundle.sh, config-pkg/（压缩包骨架：ventoy_grub.cfg、boot.yaml 等）
├── test/           QEMU 端到端测试与夹具
├── docs/           本指南, ventoy.md, store-file.md, sources.md, tui.md, DEVELOPMENT.md
└── .github/workflows/   ci.yml（快速检查）, iso.yml（手动构建 ISO）, release.yml（打 tag 发布）
```

**Ventoy 盘上**（压缩包与加载器创建的内容）：Ventoy 数据分区带注释的完整目录树见[第 3 节](#3-安装到-ventoy-盘)。概要：

```text
数据分区（优先卷标 VTOYDATA，否则是存放 ISO 的分区）  ── 在加载器里是 /mnt/images
├── ventoy/        ventoy_grub.cfg（F6 菜单）、ventoy.json.example、你自己的 ventoy.json
├── omloader/      omloader-mini.iso、inject/omloader-payload.cpio.gz、lives/、images/<名称>/、firmware/、
│                  boot.yaml、sources.yaml、console.conf、last-boot、store.img
└── schema/  examples/  README-FIRST.txt

OMLOADER 分区（ext4/xfs/btrfs，可选）  ── 在加载器里是 /mnt/snap
```

**存储**（`/mnt/snap`，即 `OMLOADER` 分区或存储文件）：

```
/mnt/snap/
├── snapshots/<镜像>/    快照根目录（snap-root）：tree.json、<id>.cow（VM 的 dm-snapshot 层）或 <id>/{upper,work}（容器 overlay 层）、in-use.json —— 每个实例一个：<镜像>-<后缀>/（第 8 节）
├── data/<镜像>/<卷>      持久数据卷（dir），或 <卷>.img（ext4-file）
├── cache/               下载缓存（blob、目录索引、tmp/*.part）
├── omloader/            可选的配置副本（boot.yaml、sources.yaml、console.conf）——这里也会被读取
└── omloader/images/     没有数据分区时的镜像目录（仅存储分区时）

（数据分区）omloader/firmware/  可选的额外固件，路径同 /lib/firmware（见 FAQ）
```

**live ISO 内部**（只读 squashfs 层 + 内存 overlay；只有上面两个分区里的内容会持久保存）：

```
/usr/local/bin/omloader                静态二进制
/etc/omloader/sources.yaml             内置目录副本（优先级最低）
/usr/local/lib/omloader/*.sh           mounts.sh, autoboot.sh, console-font.sh, tui-launch.sh, switch-root.sh
/etc/systemd/system/omloader-*.service mounts, console, autoboot
/run/omloader/{env,ui,uicfg,medium.env}  运行时状态：IMAGES_ROOT、SNAPDEV、SNAPOK、STOREFILE、选中的配置文件、ISO 宿主挂载点
/mnt/images  /mnt/snap                 VTOYDATA 与存储的挂载点
ISO：/boot/{vmlinuz,initrd.img,grub/grub.cfg,efiboot.img}  /live/{live.squashfs,omloader.squashfs}   卷标 OMLOADER_LIVE
ISO 是纯底座；omloader payload（`make payload` -> `<data>/omloader/inject/omloader-payload.cpio.gz`，mini 与 Debian live 由 Ventoy F6 菜单加载，mini 也可由第一阶段从分区读取）提供 omloader：见 docs/ventoy.md。
```

加载器启动决策读取配置的顺序（第一个存在且有效的文件）：`/mnt/images/omloader/boot.yaml`、`/mnt/snap/omloader/boot.yaml`、`<ISO 所在分区>/omloader/boot.yaml`。
缓存位置：`/mnt/snap/cache`（没有存储时只在内存里）。`sources.yaml` 的各层见 [sources.md](sources.md)。

## 11. 内核命令行参数（`omloader.*`）

Ventoy 自己的菜单不能传内核参数，请改用 `boot.yaml`（`boot.extra_cmdline_flags`），或在 F6 菜单条目上按 `e`，把参数追加到 `linux` 行。当运行的是 ISO 自己的 GRUB 菜单（从 Ventoy 主列表启动 `omloader-mini.iso`）时，参数也可写到 `/boot/grub/extra.cfg`（`set omloader_args="..."`）。

| 参数 | 含义 |
|---|---|
| `omloader.image=NAME` | 自动启动该镜像（不进 TUI）。 |
| `omloader.snapshot=S` | 配合 `omloader.image`：`current`（默认）、`base` 或快照标签。 |
| `omloader.ui=tui\|shell` | 没有自动启动时的控制台界面（优先于 `boot.ui`）。 |
| `omloader.poweroff_on_fail=1` | 自动启动失败时关机。 |
| `omloader.shell=auto\|image\|busybox` | 容器/OCI 启动的控制台 shell 策略（覆盖 `runtime.shell`）。 |
| `omloader.experimental=off\|oci` | `off` 关闭默认开启的实验性 OCI 支持；`oci` 强制开启（等同 `OML_EXPERIMENTAL`）。 |
| `omloader.store=off` | 不挂载存储文件（维护用：离线检查/扩容）。 |
| `omloader.font=NAME\|auto\|default` | Linux 控制台字体（[tui.md](tui.md)）。 |
| `omloader.gfx=WxH\|off` | GRUB 视频模式（通过 ISO 自己 GRUB 菜单的 `omloader_args`；F6 菜单与 Ventoy GRUB2 模式下无效）。 |
| `omloader.data=LABEL=x\|UUID=x\|/dev/x` | 指定数据分区（默认：卷标 `VTOYDATA`，否则是存放 ISO 的分区）。 |
| `omloader.live=/dev/X`、`omloader.isofile=/path.iso`、`omloader.isodev=LABEL=…\|UUID=…\|/dev/…` | 第一阶段：指定 live 介质 / ISO 文件位置（F6 的 mini 条目会设置 `omloader.isofile=/omloader/omloader-mini.iso`）。 |
| `omloader.selftest=1`、`omloader.hook=1`、`omloader.marker=NAME` | 测试辅助（挂载检查后关机；从 `OMLSTAGE` 盘运行 `hook.sh`；测试客户系统的标记）。 |

加载器自己的内核命令行是 `console=tty0 console=ttyS0,115200 loglevel=4 systemd.show_status=auto`。

## 12. 环境变量

| 变量 | 使用者 | 含义 |
|---|---|---|
| `OML_EXPERIMENTAL` | `omloader` | 逗号分隔的实验功能；`off` 关闭实验性 OCI 镜像（默认开启），`oci` 强制开启。 |
| `OML_SOURCES` | `omloader` | 额外的 `sources.yaml`，优先于盘/ISO 上的副本。 |
| `OMLOADER_VERSION` | TUI | 二进制构建时没有版本号时，TUI 顶栏显示的版本。 |
| `OML_VERSION` | `build/version.sh`、`make` | 覆盖构建版本（默认：git tag，否则 `VERSION`）。 |
| `CONTAINER_ENGINE`、`DEBIAN_MIRROR`、`SOURCE_DATE_EPOCH` | `build/build-iso.sh` | `podman`/`docker`；Debian 镜像站（默认 `http://deb.debian.org/debian`，国内可用 `http://mirrors.ustc.edu.cn/debian`）；稳定输出的时间戳。 |
| `OML_REMOTE`、`OML_REMOTE_PASS`、`OML_RDIR` | `Makefile` 远程测试目标 | 可选的 ssh 测试主机（无默认值）；切勿提交凭据。 |

## 13. 命令行参考

不带参数运行 `omloader` 的输出（v0.1.x）：

```
usage:
  omloader version
  omloader config validate [-c omloader.yaml] [-i image.yaml]
  omloader config show --resolved [-c omloader.yaml] [-i image.yaml]
  omloader config get [-c omloader.yaml] KEY   (print one resolved value, e.g. boot.default_image; for scripts)
  omloader boot --image NAME [--snapshot current|base|LABEL] [--ephemeral] [--instance SFX] [-c global.yaml]
            [--images-root DIR] [--snap-root DIR] [--dry-run] [--no-kexec] [--exec-cmd-log FILE]
            [--force] [--ro] [--no-inject] [--data-root DIR]
  omloader tui [-c omloader.yaml] [--images-root DIR] [--snap-root DIR] [--data-root DIR] [--ascii]   (interactive terminal UI; docs/tui.md)
  omloader guest-assemble --plan /omloader/plan.json   (runs inside the guest initramfs)
  omloader snapshot <op> ...   (run 'omloader snapshot' for the operations)
  omloader store create|info|check|grow|find ...   (ext4 store FILE on exFAT/NTFS: see docs/store-file.md)
  omloader import lxd PATH --name N --out IMAGES_ROOT [--force] [--autologin] [--data SPEC]...
  omloader images list [--source S] [--mirror M] [--type container|vm] [--os X] [--release R] [--variant V] [--arch amd64] [--offline] [-c omloader.yaml]
  omloader pull lxc:<os>/<release>[/<variant>] [--vm|--container] [--arch amd64] [--name N] [--out IMAGES_ROOT] [--source S] [--mirror M] [--variant V]
  omloader pull docker:<image[:tag]> [--mirror auto|ID|official] [--name N] [--out IMAGES_ROOT] [--experimental-oci]   # EXPERIMENTAL, on by default; uses the bundled crane (sources.md)
            [-c omloader.yaml] [--offline] [--force] [--no-probe] [--compress] [--tmp DIR]
  omloader import lxd-vm PATH --name N --out IMAGES_ROOT [--no-probe] [--compress]   (disk.qcow2 | dir with disk.qcow2 [+lxd.tar.xz])
  omloader images compress NAME [--images-root DIR] [--snapshots-root DIR] [--keep-raw]   (lxd-vm: base.raw -> base.raw.sqfs 就地转换)
  omloader images rm NAME [--with-data] [--images-root D] [--snap-root D] [--data-root D] [-c omloader.yaml]   (refuses while it runs or has snapshots/instances, unless --with-data)
  omloader instance create IMAGE [NAME] [--images-root D] [--snap-root D] [-c omloader.yaml]   (no NAME: the next free number; each instance has its own snapshot tree)
  omloader instance list [--image X] [--images-root D] [--snap-root D] [-c omloader.yaml]   (alias: ls)
  omloader instance rm IMAGE SUFFIX [--with-data] [--images-root D] [--snap-root D] [-c omloader.yaml]   (deletes the instance's snapshot tree; --with-data: its data volumes too)
  omloader source list|test [NAME] [--mirror M] [-c omloader.yaml] [--offline]   (M: official | auto | a server id from sources.yaml; docs/sources.md)
  omloader source ref IMAGE [--source dockerhub] [--mirror M] [-c omloader.yaml]    (Docker Hub image reference rewritten for a proxy mirror; experimental)
  omloader cache ls|gc [--max-size-gb N] [-c omloader.yaml]
  omloader net status [-c omloader.yaml] [--offline]
  EXPERIMENTAL Docker/OCI images (on by default; switch off with experimental.oci_images: false, OML_EXPERIMENTAL=off or omloader.experimental=off):
    omloader import oci-dir|oci-archive|docker-archive PATH --name N --out IMAGES_ROOT ...   and  boot of type: oci images
```

`omloader snapshot`（不带参数）：

```
usage: omloader snapshot <op> [flags] <image> [args]   common flags: --root SNAPROOT --images-root IMGROOT --instance SFX -c omloader.yaml
Snapshots are managed here, in the loader, before the image is booted (no hot snapshots).
Model: base = the original image (read-only), current = your live state; snapshots are labelled frozen points in between.
--instance SFX operates on that instance's snapshot tree ("" the default instance = the image itself, a number, or a custom name).
  list <image> [--tree] [--sizes]
  create <image> <label> [--note TEXT] [--tag T]...       freeze the live state as <label>
  revert <image> <label|base> [--keep LABEL]              discard the live state, continue from <label>/base (alias: rollback)
  delete <image> <label> [--recursive] [--force]          leaf: removed; one child: merged into it (overlay only); --recursive: subtree
  gc <image> [--ephemeral] [--dry-run]                    remove leftovers of ephemeral boots
  prune <image> [--dry-run]                               snapshot.retention.keep_last / keep_tagged
  tag <image> <label> <tag>...   untag <image> <label> <tag>...   note <image> <label> <text>
  df <image>        verify <image> [--deep]
  export <image> <label> --squashfs OUT (overlay) | --raw OUT | --qcow2 OUT (dm; root, run in the loader)
  flatten <image> <label> [--name NEW] [--compress]                new image NEW (default <image>-flat-<label>); needs root; raw: the target fs must hold the full origin size
Boot: omloader boot --image <image> [--snapshot current|base|<label>] [--ephemeral] [--instance SFX]   (current continues the live state)
```

存储文件命令见 [store-file.md](store-file.md)。`omloader version` 打印内嵌的版本号。退出码：0 成功，1 出错。需要挂载、loop 或 `kexec` 的命令要 root（加载器的 shell 就是 root）。

## 14. 故障排查 / FAQ

- **选择 omloader 条目后黑屏 / 没有菜单。** 多半是 Secure Boot 没关：请关闭。Ventoy 菜单只在 VGA 显示；加载器的启动日志同时输出到串口（`console=ttyS0,115200`）。
  帧缓冲控制台会按分辨率挑选字体（`omloader.font=`、`console.conf`）。*真机表现未测试。*
- **AMD 核显机器（如 Ryzen 5600G）：kexec 后虚拟机黑屏。** `amdgpu` 在 kexec 后无法重新初始化 GPU（上游已知问题）。启动虚拟机客户机时，请带 `nomodeset` 启动：在 F6 菜单条目上按 `e`，把 `nomodeset` 追加到 `linux` 行（或从 Ventoy 主列表启动 `omloader-mini.iso`，在它自己的 GRUB 菜单选「Safe display」）：加载器中 `amdgpu` 不会碰 GPU，客户机内核只初始化一次，显示即可正常。代价：加载器 TUI 使用固定的较低分辨率。容器 / Docker-OCI 镜像用普通菜单项即可。客户机的 `kernel_cmdline_extra` 中无需再加 `nomodeset`。
- **第一阶段提示找不到 live 介质 / 进入救援 shell。** 加载器找不到它的 ISO：ISO 可放在 exFAT、NTFS、ext4、xfs 或 FAT32 上，通常是 `/omloader/omloader-mini.iso`；请经 F6 菜单启动（它用 `omloader.isofile=` 指定路径），或自己指定。
- **虚拟机里启动后控制台分辨率变低（如 1920x1080 -> 1280x800）。** 虚拟机的显示驱动替换了固件帧缓冲。请带 `nomodeset` 启动（见上一条 AMD 说明），或在虚拟机里固定视频模式；真机上由原生驱动选择模式。详见 [ventoy.md](ventoy.md)。
- **GPU 初始化错误 / 黑屏（如 AMD 上的 `fatal error during GPU init`）。** ISO 在 live 根文件系统中内置 amdgpu（`firmware-amd-graphics`）、Intel i915 GuC/HuC（`firmware-intel-graphics`）、bnx2/bnx2x 网卡、Realtek、Intel 无线及 misc 固件；NVIDIA 使用免固件的 nouveau/efifb。绕过办法：在内核参数中加 `nomodeset` / `amdgpu.modeset=0`（F6 菜单：对条目按 `e`；或用 ISO 自己 GRUB 菜单的「Safe display」条目）；控制台仍可通过固件帧缓冲工作。反馈问题：进入 shell（`S`）后发送 `dmesg | grep -i -E 'amdgpu|firmware'` 的输出。
- **Secure Boot。** 不支持（没有签名的 shim/内核）。请在固件设置里关闭。
- **NTFS。** NTFS 分区（包括存放 ISO 的分区）由第一阶段优先用内核驱动（`ntfs3`，否则 `ntfs`）挂载，失败再回退 ntfs-3g（FUSE）。若 Windows 让卷处于休眠（快速启动）或脏状态，则以**只读**挂载：镜像可读，但其上的存储文件不可用（快照只在内存里）。请彻底关闭 Windows（`shutdown /s /t 0`）或运行 `chkdsk`。
- **exFAT 与稀疏文件。** raw 的 `base.raw` 在这里要占满全部大小：用 `omloader images compress` 转换 VM 镜像（第 5 节）。exFAT 不能创建稀疏文件，所以 `store create` 和 `ext4-file` 数据卷会立即占满全部大小（20G 以上会很慢）；vfat 文件限制 < 4 GiB。可以减小 `--size`，或改用 `OMLOADER` ext4 分区。
- **关机后快照消失。** 没有找到存储（日志里 `SNAPOK=0`）：创建存储文件或 `OMLOADER` 分区（[第 3 节](#3-安装到-ventoy-盘)）。
- **VM 客户系统：`update-grub`/ESP 报错。** 客户的 `/boot/efi` 刻意不挂载（`boot.vm_fix_esp_fstab`）：客户系统由 `kexec` 启动，从不使用 ESP；要写入 ESP 的工具无处可写。
- **VM 镜像无法启动 / “no ext4/xfs root partition”。** 支持：UEFI/GPT 磁盘，ext4 或 xfs 根分区且内核与 initrd 在 `/boot` 下（设置 `kernel.path`/`kernel.initrd`、`kernel.root_partition`）；不支持 LVM/LUKS 根；仅在 Debian 风格（initramfs-tools）客户系统上验证过。
- **拉取很慢或失败。** 使用镜像站：`omloader source test`、`omloader pull … --mirror auto`、`mirror_policy.region_preset: cn`，或设置 `network.proxy`。详见 [sources.md](sources.md)。`--offline` 只用缓存。
- **网络起不来。** 仅对有线 `en*`/`eth*` 配置了 DHCP；检查 `networkctl`、`omloader net status`。Wi-Fi 未配置，ISO 不内置 Wi-Fi 固件：把固件文件放到数据分区 `omloader/firmware/`（路径同 /lib/firmware，如 `iwlwifi-cc-a0-77.ucode`、`rtw88/*.bin`；来源：Debian 的 firmware-iwlwifi/firmware-atheros 等包 `apt download` + `dpkg -x`，或 https://git.kernel.org/pub/scm/linux/kernel/git/firmware/linux-firmware.git），启动时会叠加到 /lib/firmware 并重载缺固件的驱动；对 GPU 固件无效（早期启动需要，已内置）；之后用 shell 里的 `iwctl` 手动连接。
- **想改/去掉默认登录。** 见[第 6 节](#6-默认账号与安全)。
- **`Docker/OCI images are experimental and have been disabled here`。** Docker/OCI 支持是实验性的、默认开启；有设置把它关了（`experimental.oci_images: false`、`OML_EXPERIMENTAL=off` 或 `omloader.experimental=off`）。去掉该设置，或用 `--experimental-oci` 强制开启。
- **日志在哪？** 串口控制台与 `journalctl`；`OMLOADER_LOADER:` 和 `OMLOADER_STAGE1:` 行汇总了检测结果。

## 15. 限制

Alpha 阶段，仅在 QEMU/OVMF 中测试。仅 UEFI x86_64；不支持 Secure Boot；仅 Linux 客户系统；VM 客户系统：ext4/xfs 根且 `/boot` 可用，无 LVM/LUKS，仅在 Debian 风格客户系统上验证，无独立数据卷，关机时不能干净卸载存储；
容器的控制台登录仅对 systemd 客户系统实现（其他得到 busybox 调试 shell）；无热快照；dm-snapshot 的 VM 快照不能“合并删除”（请用 `flatten`）；Wi-Fi 未配置；拉取只支持 Simplestreams 源（sha256 校验，无 GPG）；
Docker/OCI 镜像是实验性功能（默认开启；需要带 systemd 或 shell 的镜像，不支持端口映射，代理支持不均衡；可用 `experimental.oci_images: false` 关闭）。完整列表见 [DEVELOPMENT.md](DEVELOPMENT.md#known-limitations)。

### 常见问题：TUI 显示 "store RAM only"

TUI 在此状态下打开时会弹出一次 "RAM mode" 提示（Enter 或 Esc 关闭；自动启动倒计时期间不弹）。快照只在内存中，断电即失。优先级：`OMLOADER` 分区 > 存储文件（`omloader/store.img`、`omloader/*.dat|*.img`、`ventoy/*.dat`，ext4 卷标必须为 `OMLOADER`）> 内存。默认首次启动时加载器会在后台自动创建 `omloader/store.img`（`storage.snapshots.store_file.size`，40G；不阻塞 TUI，下次启动才使用，启动镜像会取消创建）。以下情况不会创建：宿主只读（Windows 快速启动/休眠导致的 NTFS → 请完全关机）、剩余空间 < 4G + 1G、`auto_create: false`、`omloader.store=off`。原因见 Storage 页面/加载器日志，详见 [store-file.md](store-file.md)。

## 16. macOS 客户机(阶段 1,实验性)

`omloader macos` 注册一个 `macos` profile 的 `kvm-vm` 镜像:版本目录来自 **macrecovery**(osrecovery.apple.com——BaseSystem.dmg + chunklist,sha256 + chunklist 验证),恢复介质是含 `com.apple.recovery.boot/{BaseSystem.dmg,BaseSystem.chunklist}` 的 FAT32 MBR 盘镜像,外加 OpenCore 介质与空的 raw 基础盘(默认 64 GiB)。不内置任何 Apple 文件。OpenCore 介质是固定版本、sha256 验证的下载(LongQT-sea/OpenCore-ISO v0.7,MIT),或 `--opencore PATH`(用户自备 ISO),或 `pkg`(OpenCorePkg 1.0.8 release zip + 生成的极简 config.plist,放在可写 FAT32 盘镜像上)。

    omloader macos list [--json]                 # 版本目录(Big Sur 11 .. Tahoe 26;macOS 27 仅 Apple Silicon)
    omloader macos fetch VERSION                 # 恢复文件进缓存(验证过;create 会复用)
    omloader macos create NAME --version V [--size 64G] [--opencore download|pkg|PATH] [--force]
    omloader macos install NAME [--instance S] [--snapshot N] [--dry-run]   # 安装阶段

安装阶段:OpenCore 介质**加**恢复盘引导;运行 macOS 安装器(目标 = 基础盘,介质 = 恢复盘)。装完后正常启动镜像(`omloader boot NAME`):image.yaml 里的 OpenCore ISO 保持挂载。缓存:`<config cache.path>/macos/<version>/`。预检:`/dev/kvm`、OVMF、OpenCore 介质、AMD 主机的 `kvm.ignore_msrs`(修复:`modprobe -r kvm_amd && modprobe kvm_amd ignore_msrs=1`)。TUI:Images 屏按 `M`。CPU 型号随版本(Penryn 11–12、Haswell 13–14、Skylake-Client 15–26;Ventura 起需要 AVX2——5600G 支持)。**未在真机验证**——细节与限制(阶段 1 用恢复 BaseSystem 安装而非完整安装器;`pkg` 的 OpenCore 无 VirtualSMC;不生成 SMBIOS/OSK)见 [macos-on-linux.md](macos-on-linux.md)。
