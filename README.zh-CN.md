# OCI Metal Loader (`omloader`)

[![CI](https://github.com/BBDXF/oci-metal-loader/actions/workflows/ci.yml/badge.svg)](https://github.com/BBDXF/oci-metal-loader/actions/workflows/ci.yml) [![Release](https://img.shields.io/github/v/release/BBDXF/oci-metal-loader?include_prereleases)](https://github.com/BBDXF/oci-metal-loader/releases) [![License: GPL-3.0](https://img.shields.io/badge/license-GPL--3.0-blue)](LICENSE)

**从 U 盘直接在裸机上启动 LXD 镜像，并且自带快照。**

[English](README.md) | 简体中文

> 📖 **完整安装与配置指南：[docs/INSTALL.zh-CN.md](docs/INSTALL.zh-CN.md)**（[English](docs/INSTALL.md)）——全部配置项、目录布局、命令行、FAQ。

## 下载

从 [Releases 页面](https://github.com/BBDXF/oci-metal-loader/releases)下载唯一的统一压缩包 `omloader-<版本>.zip`（以及 `SHA256SUMS`、`omloader-<版本>-packages.txt`、静态 `linux-amd64` 压缩包），用 `sha256sum -c --ignore-missing SHA256SUMS` 校验。压缩包根目录 = Ventoy 数据分区根目录（UEFI，关闭 Secure Boot）：**安装** = 解压到该分区根目录，并把 `ventoy/ventoy.json.example` 合并进 `ventoy/ventoy.json`；**升级** = 只覆盖 `omloader/omloader-mini.iso`、`omloader/addons/kvm.sqfs`、`omloader/inject/`、`ventoy/ventoy_grub.cfg`（不要动 `images/`、`store.img`、`boot.yaml`）。也可自行构建：`make iso payload bundle`（[build/README.md](build/README.md)）。

`omloader` 是一个 UEFI 加载器（基础 ISO `omloader-mini.iso` + 一个 payload，见 [docs/ventoy.md](docs/ventoy.md)），可以放在 [Ventoy](https://github.com/ventoy/Ventoy) 盘里（也能单独启动）。把 **LXD VM（整盘）镜像和容器镜像**放进盘里，选一个，
它就直接在真实硬件上运行：**不用安装，不用虚拟化**，支持类似虚拟机的快照，数据重启后不丢。

> **Alpha 阶段。** 目前所有测试都在 QEMU/OVMF 里完成，还没有在真机上验证。见[状态](#状态)。

## 有什么不同

- **真正的裸机，没有任何虚拟化。** 不涉及 QEMU/KVM/Hyper-V。"LXD VM 镜像"只是**镜像格式**的名字（带自己内核的整盘镜像，LXD 给虚拟机用的那种）：加载器准备好之后，用 `kexec` 把硬件交给镜像自带的内核，所以它是原生运行的。容器镜像（只有根文件系统）则作为完整系统在加载器的内核上启动。直接使用原生驱动、显卡和磁盘。
- **快照是内置的。** 类似虚拟机快照：创建、回退、删除、打标签、清理、压平和导出。基础镜像只读并带校验和。
  虚拟机用 `dm-snapshot`，容器用 `overlayfs`。
- **数据不丢。** 快照和数据卷都放在持久的存储区；容器的数据卷独立于系统层，回退快照不会影响你的文件。
- **对 Windows 友好。** 镜像放在 exFAT 或 NTFS 上（全部在一个 `omloader/` 文件夹里）。存储区可以是 exFAT/NTFS 分区里的一个 *ext4 文件*（沿用 Ventoy 的 `.dat` 约定），不需要额外划分 Linux 分区。
- **和 Ventoy 配合。** 它只是 Ventoy 菜单里的一个条目；Windows/Linux 的 ISO 和 VHD(x) 仍由 Ventoy 原生启动。
- **在线和离线都行。** 可从 `images.linuxcontainers.org` 这类（simplestreams）源拉取，支持 mirror、代理和按内容寻址的缓存，并校验 SHA-256；离线模式不会访问网络。
- **易于使用。** 单个静态 Go 二进制、纯 YAML 配置、键盘操作的终端界面和可脚本化的命令行。

## 工作原理

```
Ventoy → F6 菜单（ventoy_grub.cfg）：基础 ISO（mini 或 Debian live 13）+ omloader payload → 加载器（systemd、networkd、工具集）
                          ├─ LXD 虚拟机镜像 → 在 base.raw 上叠 dm-snapshot → kexec → 客户机自己的内核
                          └─ LXD 容器镜像   → squashfs + overlayfs 可写层   → switch-root → 容器自己的 init
快照 / 数据 / 缓存 → ext4 存储区（一个分区，或 exFAT/NTFS 上的一个 ext4 文件）
```

## 快速开始

1. **获取 ISO。** 从 [Releases](https://github.com/BBDXF/oci-metal-loader/releases) 下载（见*下载*），或用 `make iso` 构建。分步说明：[docs/INSTALL.zh-CN.md](docs/INSTALL.zh-CN.md)。
2. **放进 Ventoy 盘**，在 Ventoy 菜单里启动它（[docs/ventoy.md](docs/ventoy.md)）。
3. **获取镜像**（在加载器里执行，或者把镜像复制到数据分区的 `omloader/images/` 目录）：
   ```sh
   omloader images list --os ubuntu --type vm
   omloader pull lxc:ubuntu/noble --vm --name ubuntu-noble --out /mnt/images/omloader/images
   ```
4. **启动一个镜像**（继续你的当前状态 "current"）：
   ```sh
   omloader boot --image ubuntu-noble
   omloader boot --image ubuntu-noble --snapshot base     # 一次性启动原始镜像
   ```
5. **管理快照：**
   ```sh
   omloader snapshot list ubuntu-noble --tree
   omloader snapshot create ubuntu-noble before-upgrade --note "clean install"
   omloader snapshot revert ubuntu-noble before-upgrade     # 或：revert ubuntu-noble base [--keep experiment]
   omloader snapshot delete ubuntu-noble before-upgrade
   ```

**快照的用法与虚拟机快照一致。** `base` 是原始的只读镜像；`current` 是唯一可写的当前状态：每次启动都是*继续*它（不会每次启动新增一层）。
`snapshot create` 把当前状态冻结为带标签的快照，并在其上新建一个空层继续；`revert <标签|base>` 丢弃当前状态并从该点继续（`--keep 名字` 会先把当前状态保存为快照）；
`delete` 删除快照——位于两个快照之间的快照会合并进它的子节点（仅 overlay 镜像；dm-snapshot 的 VM 镜像会拒绝并建议用 `flatten`）。
`--snapshot <标签>` 或 `--ephemeral` 会在其上用一次性层启动（不保留任何改动，快照本身不会被修改）。
**快照只能在加载器里（命令行/TUI）、在镜像启动之前创建、回退和删除；运行中的系统无法做快照或回退——请先关机，回到加载器，再管理快照（不支持热快照）。**
注意命名：命令行参数 `--vm` 和 `images list --type vm` 沿用 LXD 的镜像类型写法；`image.yaml` 里的类型是 `lxd-vm`。
6. **自动启动**默认镜像并倒计时（Ventoy 无法传递内核参数），在数据分区放 `omloader/boot.yaml`：
   ```yaml
   boot:
     default_image: ubuntu-noble
     timeout: 10     # 按任意键取消倒计时；`default_image: last` = TUI 上次启动的镜像
   ```

TUI 里 **按 Enter 立即启动**（镜像或 `current`）；在旧快照或 `base` 上按 Enter 会还原并启动，若当前状态有改动会先弹一次“当前状态将丢失”的确认（`K` 先存为快照）。

完全无人值守（Ventoy 默认项 + 此倒计时）：[docs/INSTALL.zh-CN.md](docs/INSTALL.zh-CN.md#无人值守启动不按任何键直接启动指定镜像)。

更喜欢菜单？运行 `omloader tui`（[docs/tui.md](docs/tui.md)）。

## 支持的镜像类型

| `type` | 是什么 | 内核 | 快照 | 主要限制 |
|---|---|---|---|---|
| `lxd-vm` | LXD **VM 镜像**：整盘镜像（导入时把 `disk.qcow2` 转成 `base.raw`）。"VM"只是格式的名字，不涉及虚拟化。 | 镜像自带（`kexec`） | `dm-snapshot` 的 COW 文件 | 需要 UEFI + GPT，根文件系统为 ext4 或 xfs，`/boot` 里要有内核和 initrd；不支持 LVM/LUKS 根；客户机的 initramfs 必须能被加载器扩展（目前只在 Debian/initramfs-tools 的客户机上验证过）；没有独立数据卷；只提供默认账号（`oci`/`Oci123`、sudo、root、自动登录——公开密码，见下文），没有干净卸载 |
| `lxd-container` | LXD **容器镜像**：`rootfs.squashfs`（加 `metadata.yaml`） | 加载器的内核（trixie-backports 7.3），模块以只读绑定方式提供给客户机 | `overlayfs` 的可写层 | 需要带 init 的 Linux 根；硬件支持取决于加载器内核；启动时配置默认控制台账号（自动登录支持 systemd 和 busybox-init 客户机，其他的只有 busybox 调试 shell）；数据卷支持 `dir` / `ext4-file` |
| `oci` | Docker/OCI 镜像——**实验性功能，默认开启**（关闭：`experimental.oci_images: false`） | 加载器的内核 | `overlayfs` | 需要带 systemd 或 shell 的镜像；不支持端口映射；代理支持不均衡；应用镜像通常没有 init 和登录 |
| `kvm-vm` | 整盘客户机镜像（raw/qcow2/vmdk/vdi/vhd(x) 导入为 `base.raw`），以真正的 QEMU/KVM 虚拟机运行 | 客户机自己的（QEMU 模拟硬件） | `dm-snapshot` COW 文件 | 需要 `kvm.sqfs` 扩展包 + `/dev/kvm`；本地控制台为 cage + SDL 软件渲染，可选启用 SPICE 服务端供远程 virt-viewer 连接（暂无 vfio/TPM/热快照）；原版 Windows 镜像需 `disk.bus: sata` + `net.model: e1000e`；USB 转发仅在 VM 运行期间生效 |

所有类型的共同点：基础镜像只读并带校验和；启动快照不会修改它（以一次性层启动）；仅 x86_64——kexec 类型需 UEFI（kvm-vm 的 `legacy` 档案也可跑 BIOS/MBR）。`lxd-vm`/`lxd-container`/`oci` 客户机为 Linux；`kvm-vm` 还跑 Windows 与 BSD。
详情见 [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md) 与 [docs/kvm-vm.zh-CN.md](docs/kvm-vm.zh-CN.md)。

## 对比

| | **omloader** | Ventoy | Kairos / bootc | LinuxKit |
|---|---|---|---|---|
| 无需安装，直接从 U 盘启动 | ✅ | ✅ | ❌（要安装到磁盘） | ✅（在内存里运行） |
| LXD 虚拟机 / 容器镜像 | ✅ | ❌ | ❌ | ❌ |
| 用镜像自带的内核原生运行磁盘镜像（无虚拟化层） | ✅（LXD VM 镜像） | ✅（ISO/vDisk） | ✅ | ✅ |
| 快照与回退 | ✅ | ❌ | ✅（A/B） | ❌ |
| 持久数据卷 | ✅ | ✅（`.dat`） | ✅ | ❌ |
| 启动 Windows ISO / VHD(x) | ✅ 作为 kvm-vm 客户机 | ✅ | ❌ | ❌ |
| 带 mirror/代理的在线拉取与离线模式 | ✅ | ❌ | ✅ | ➖ |

omloader 是对 Ventoy 的补充，不是替代。

## 截图

| | |
|---|---|
| ![Images](docs/img/tui-images.png) | ![Snapshot tree](docs/img/tui-tree.png) |
| ![Revert confirmation](docs/img/tui-revert.png) | ![Pull search](docs/img/tui-pull.png) |

*由真实 TUI 代码以示例数据渲染（80x25，可用 `make screenshots` 重新生成），并非真实硬件的照片。*

## 状态

Alpha。已经可用的：LXD 虚拟机和容器启动、**kvm-vm**（真正的 QEMU/KVM 客户机——Windows/BSD/legacy、扩展包、USB 转发、安全启动、宿主文件夹共享）、快照、数据卷、在线拉取、存储文件、经 Ventoy 启动、终端界面——都由 QEMU/OVMF 里的端到端测试验证过。
缺少或未验证的：真机（测试推后）、LUKS/LVM 客户机、Windows 客户机（kvm-vm 按文档可导入运行，但不在端到端测试里——Ventoy 仍是已验证的兜底）、公共服务器的实测（拉取目前只对本地模拟的 simplestreams 服务器测过）、非 Debian 系的虚拟机客户机。
**默认登录（公开密码！）：** 所有镜像——LXD 容器、LXD 虚拟机和实验性 OCI——启动时都会得到账号 `oci` / `Oci123`（sudo 需密码）、同密码启用的 root，以及以 `oci` 自动登录控制台。该密码是公开的：请在数据分区的 `omloader/boot.yaml` 里用 `guest_defaults:` 修改或关闭，或在单个镜像的 `image.yaml` 里用 `runtime.users` / `root_password_hash` / `autologin` 覆盖（详见 [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md#default-accounts-guest_defaults-all-image-types)）。加载器只写入镜像自己的 COW 层。

**虚拟机客户机与 ESP：** 客户机的 `/boot/efi`（ESP）刻意不挂载——加载器会把该 fstab 条目标为 `nofail`（`boot.vm_fix_esp_fstab`，默认开启）；客户机由 `kexec` 启动，用不到 ESP，只是会往 ESP 写入的工具（如 `update-grub`）无处可写。

**首次启动：** 每个镜像在首次启动前须确认一次（时区、主机名、语言、键盘、用户；预填自镜像或 `guest:` 默认值），未初始化的镜像不参与自动启动倒计时（docs/INSTALL.zh-CN.md 9.5）。

**主机名：** 所有客户机（容器、虚拟机、OCI）的主机名默认取镜像名（如 `vm-ubuntu-noble`，而不是 `distrobuilder-<uuid>`）；可用 `guest_defaults.hostname`（`image` | `keep` | 自定义名称）或 `image.yaml` 的 `runtime.hostname` 修改或关闭。

**限制：** **不支持 UEFI Secure Boot**，必须关闭。omloader 刻意与 Ventoy 绑定：把发布包装到 Ventoy U 盘上即可（没有 `omloader install`）。
Docker/OCI 镜像（`pull docker:`、`import oci-*`、`type: oci`）是**实验性功能，默认开启**：需要带 systemd 或 shell 的镜像，不支持端口映射，代理支持不均衡（它们是应用镜像，不是完整系统）。关闭方法：在 `omloader.yaml` 设 `experimental.oci_images: false`，或 `OML_EXPERIMENTAL=off`，或内核参数 `omloader.experimental=off`。更详细的说明和全部已知限制见 [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md)。

## 最佳实践

均为建议而非硬性规定。涉及真实硬件的说法标注 *（未测试）*。

**镜像类型怎么选：container、lxd-vm 还是 kvm-vm**

| 类型 | 运行方式 | 用于 | 不用于 |
|---|---|---|---|
| `lxd-container` / `oci` | 加载器内核上的容器（overlayfs） | Linux 服务、CLI/CI；启动最快、占用最小 | 完整系统、非 Linux 客户机 |
| `lxd-vm` | 整盘 `kexec` 到裸机——无虚拟化层 | 完整 Linux 系统；云镜像经 `omloader pull ... --vm`（目录、CN 镜像站、sha256） | 非 Linux 内核；VM 层（USB 转发、安全启动、共享）；与加载器并存（它独占整机） |
| `kvm-vm` | QEMU/KVM 客户机（`kvm.sqfs` 扩展包） | Windows/BSD/legacy-BIOS 客户机、自制磁盘、USB 转发、安全启动、宿主文件夹共享、每 VM 快照 | 极致小巧（QEMU + 约 30 MiB 扩展包；本地控制台一次一台，或经 SPICE 远程连接） |

经验法则：Linux 云镜像走 **lxd-vm**（`omloader images list --type vm`）；Windows、BSD、
legacy/BIOS 或自制磁盘走 **kvm-vm**（教程：[docs/kvm-vm.zh-CN.md](docs/kvm-vm.zh-CN.md)）；
装得进容器的 Linux 服务就用**容器**。

**存储容量**：约 `虚拟机数 × 20G × 1.5 ÷ 0.9`（1 台≈40G，2 台≈80G，4 台≈150G）；自动创建的 `store.img` 默认 40G。详见 [docs/INSTALL.zh-CN.md](docs/INSTALL.zh-CN.md)“OMLOADER 分区 / store.img 容量建议”。

**U 盘目录布局**（完整说明见 [docs/INSTALL.zh-CN.md](docs/INSTALL.zh-CN.md)“U 盘上”一节）：

```text
分区 1：数据分区（exFAT/NTFS，标签 VTOYDATA）  -> 加载器中的 /mnt/images
├── ventoy/
│   ├── ventoy.json                  Ventoy 配置：VTOY_DEFAULT_IMAGE "F6>omloader mini (...)"，VTOY_SECONDARY_BOOT_MENU "0"
│   └── ventoy_grub.cfg              F6 菜单：mini（默认）+ Debian live ISO
└── omloader/                        加载器的全部内容
    ├── omloader-mini.iso            纯基础系统（Debian 13 内核/驱动/工具 + stage 1）
    ├── addons/kvm.sqfs              kvm-vm 扩展包（QEMU/OVMF/virtiofsd/cage；随 release 压缩包交付）
    ├── inject/omloader-payload.cpio.gz   omloader payload（二进制、脚本、unit、TUI、额外工具）；必需
    ├── lives/*.iso                  可选：Debian live 13 ISO（备选基础系统；不支持 Ubuntu）
    ├── boot.yaml                    全局配置（default_image、guest_defaults 等）
    ├── sources.yaml                 自定义镜像源/镜像站
    ├── console.conf                 可选：控制台字体
    ├── firmware/                    可选：额外固件（路径同 /lib/firmware）
    ├── last-boot                    上次启动的镜像/快照（TUI 写入）
    ├── images/<名称>/               每个镜像一个目录
    │   ├── image.yaml               镜像定义
    │   └── base.raw | base.squashfs 基础文件：lxd-vm 为 raw 磁盘，lxd-container 为 squashfs（只读，永不修改）
    └── store.img                    可选：没有 OMLOADER 分区时使用的 ext4 store 文件（标签 OMLOADER）

分区 2（可选，推荐）：ext4，标签 OMLOADER   -> 加载器中的 /mnt/snap
├── snapshots/<镜像>/                tree.json、<id>.cow（VM 层）或 <id>/{upper,work}（容器层）、in-use.json
├── data/<镜像>/<卷>                 持久数据卷（目录，或 <卷>.img）
├── cache/                           下载缓存（blob、目录索引、*.part）
└── omloader/                        可选配置副本（boot.yaml、sources.yaml、console.conf）
```

**底座选择：omloader-mini.iso 还是 Debian live ISO**

发布包是一个统一压缩包（`omloader-mini.iso` + payload + 配置）；Debian live ISO 需自行下载。机制见 [docs/ventoy.md](docs/ventoy.md)。

| | omloader-mini.iso（默认） | Debian live 13 ISO（自行下载） |
|---|---|---|
| 大小 / 启动 | 约 290 MB，启动快、占内存少 | 更大，启动较慢，占内存多 |
| 测试 | 自有底座，有 e2e 覆盖 | 仅手工测试（已测：`debian-live-13.8.0-amd64-xfce.iso`） |
| 启动入口 | Ventoy 主菜单或 F6 | 仅 F6 菜单 |
| payload | 经 GRUB（F6），或由 stage 1 从数据分区读取 | 仅经 GRUB（F6） |
| 工具 | 自带 kexec、qemu-img、kpartx、sgdisk | payload 在缺失时补上 |
| 内核 | trixie-backports 的 7.3 | Debian 13，6.12（比 mini 旧） |
| 固件 | 仅精选集合（trixie-backports 20260916）：firmware-linux-free、amd/intel 显卡、bnx2/bnx2x、misc-nonfree、realtek（无 iwlwifi/atheros/brcm 无线） | Debian live 自带固件集 |
| NTFS 数据分区 | 内核驱动（`ntfs3`，否则 7.x 的 `ntfs`；ntfs-3g 回退） | 启动早期用 ntfs-3g（store 映射未测试） |

*mini 缺固件：*把文件放进 `<数据分区>/omloader/firmware/`（路径同 `/lib/firmware`）。启动时它会只读叠加到 `/lib/firmware`，并对日志里出现 `Direct firmware load ... failed` 的驱动重载一次。GPU 驱动（amdgpu、i915、nouveau、xe、radeon）不会被重载，其固件必须在 ISO 里，放在此目录无效。

*何时改用 Debian live ISO：*mini 中硬件未识别（网卡、无线、显卡、存储控制器；`dmesg | grep -i firmware` 显示加载失败）且 `omloader/firmware/` 无效；或排障时要与原版 Debian 对比 *（真实硬件未测试）*。

*步骤：*
1. 下载官方 amd64 live ISO（见下文「三种底座」），并用 `SHA256SUMS` 校验。xfce 以外的版本预期可用但未测试。
2. 复制到 `<数据分区>/omloader/lives/`（任意 `*.iso` 文件名，不含空格）。确认已安装 `ventoy/ventoy_grub.cfg`，且存在 `omloader/inject/omloader-payload.cpio.gz`（缺失时菜单会打印路径与修复提示并等待）。
3. 启动后在 Ventoy 中按 **F6**（不操作则启动默认的 mini），选择 `omloader live: <路径>`。它启动到控制台（不启动桌面），omloader TUI 在 tty1/串口。
4. 底座由 Ventoy F6 菜单里选的条目决定，`boot.yaml` 中没有对应设置。

*限制：*仅支持 Debian（Ubuntu casper 不支持：其 initrd 缺 exfat）；仅 F6 菜单，不出现在 Ventoy 主列表。

**三种底座**

| 底座 | 来源 | 内核 / 固件 | 使用场景 |
|---|---|---|---|
| omloader mini（默认） | 发布包 | 7.3.x（trixie-backports）/ 20260916 | 兼容性最好，建议从它开始 |
| Debian live 13（stable） | <https://cdimage.debian.org/debian-cd/current-live/amd64/iso-hybrid/> | 6.12 | 想用稳定的较旧内核，或需要原版更全的固件集 |
| Debian testing 每周 live | <https://cdimage.debian.org/cdimage/weekly-live-builds/amd64/iso-hybrid/> | 截至 2026-11-30：7.3.6 / 20261019（live-boot 1:20250815） | 新硬件需要最新内核/固件 |

testing 每周版：Debian Images 团队官方构建。选 `debian-live-testing-amd64-standard.iso`（文本，约 2.6 GB）；桌面版用法相同但更大。注意：每周重建，文件名不带日期且会被覆盖，请保留一份能用的副本；偶尔可能不可用；无安全支持；**未经 omloader 测试验证**。Ubuntu 等其他发行版仍不支持。

F6 菜单会列出 `omloader/lives/*.iso` 的每个文件（通配，任意名称，不含空格），所以 `debian-live-testing-amd64-standard.iso` 会显示为 `omloader live: /omloader/lives/debian-live-testing-amd64-standard.iso`。可同时放多个 ISO。

**选择底座**
- 用 **mini**（默认）：它是经过测试的底座，内核更新（7.3，trixie-backports；`KERNEL_SUITE=stable` 构建 6.12），固件 20260916。仅当硬件需要 mini 没有的固件时才换 Debian live 13 ISO（live 固件集更全，但内核较旧，为 6.12）。底座在 F6 菜单里选，`boot.yaml` 中没有对应设置。
- payload 只有一个文件 `omloader/inject/omloader-payload.cpio.gz`，版本须与 mini ISO 一致（缺失会明确报错）。下载后用 `sha256sum` 校验。升级 = 只覆盖 `omloader-mini.iso`、`addons/kvm.sqfs`、`inject/`、`ventoy_grub.cfg`。

**存储布局**
- 最稳健：**`OMLOADER` ext4 分区**（日志、断电、无需预分配）；ISO 和基础镜像留在 exFAT/NTFS 数据分区。用 Ventoy2Disk 预留空间，再 `mkfs.ext4 -L OMLOADER /dev/sdX3`，加载器按标签查找。
- exFAT/NTFS 上的 `store.img` 对 **VM 和容器**都可用（经 FIEMAP→FIBMAP + dm-linear 映射），无需重新分区，但必须**非稀疏**（预分配，默认如此），且不能移动或删除。
- NTFS 挂载顺序：`ntfs3` → `ntfs`（7.x 驱动）→ ntfs-3g。请关闭 Windows 快速启动/休眠，否则卷以只读挂载。

**空间规划**
- exFAT 没有稀疏文件：基础镜像或 `store.img` 按完整虚拟大小占用。VM 镜像按整盘大小计（或压缩存放：`omloader import lxd-vm ... --compress` / `omloader images compress NAME` → `format: raw-squashfs`，内含 `base.raw` 的 zstd squashfs，通常只占 15-50 %），容器按 squashfs 大小计，再加快照增长和 20-30 % 余量。
- 导入 VM 磁盘前，请先在客户机里清零或 trim 空闲空间（`fstrim -av`、`zerofree`）；同一个系统优先用一个底座的快照分支，而不是多次导入。见 docs/INSTALL.zh-CN.md 第 5 节。
- `vm_root_size`（默认 20G）在 COW 层内扩展最后一个主分区（GPT/MBR；ext4/xfs/btrfs）；MBR 逻辑分区会跳过并警告，失败只警告。flatten/export 使用扩容后的大小（`tree.json` 的 `origin_bytes`），请据此预留空间。
- 下载、转换、解包前会先检查剩余空间；启动时若 store 剩余 < 1 GiB 或 < 5 % 会警告。不要让 COW 层写满，否则客户机会损坏。
- 示例，64 GB U 盘 *（仅示意，未测试）*：数据约 28 GB，OMLOADER ext4 约 32 GB，约 4 GB 保留。

**正常关机**
- 请正常关闭客户机（或回到加载器）。关机末尾加载器会分离 store 的 loop 并把宿主分区只读重挂载，从而清除 exFAT 脏标志（直接写标志位仅是最后手段）；ntfs-3g 会被干净终止。断电会留下脏标志，Windows 可能提示检查磁盘。
- 客户机运行期间不要改动 `omloader/` 下的文件。

**客户机与宿主磁盘**
- VM 镜像通过 `kexec` 直接在裸机上运行（没有虚拟化层）。宿主分区出现在 `/mnt/disks` 下，但客户机内核需自带 exfat/ntfs3 驱动（Ubuntu 云镜像需 `linux-modules-extra`）；omloader 只在启动前打印提示（设计如此，不会阻止启动）。容器使用基础内核，无需额外处理。

**备份**
- 在客户机关机后备份 `omloader/`（镜像、`boot.yaml`、`store.img`）。有风险的改动前先 `snapshot create`，用 `flatten`/`export` 得到独立镜像，重要数据另存一份，不要只留在 U 盘上。

**Secure Boot**
- 请保持**关闭**。lockdown 下的 kexec 未验证。所有测试仅在 QEMU 中完成，尚无真实硬件验证。

**内核要求：谁需要哪些模块**
- 基础内核（mini：trixie-backports 7.3；Debian live 13：6.12）提供 `exfat`、`ntfs3`/`ntfs`（或 ntfs-3g）、`dm`、`loop`。**容器客户机运行在基础内核上**，自己无法添加模块，完全依赖基础内核；使用自带的基础系统时，容器可正常使用 `store.img` 和 Windows（exFAT/NTFS）主机分区（`store.img` 已由 `make e2e-store` 验证）。
- **VM 客户机**使用自己的内核：`store.img` 通过 FIEMAP（exFAT 在 6.12 无 FIEMAP 时回退 FIBMAP）+ dm-linear 映射，与客户机内核无关。但在 VM 内访问 Windows 分区（`host_disks`）取决于客户机内核：较新的内核在基础模块里自带 exfat，旧内核/云内核可能没有。omloader 会在启动 VM 前打印缺少哪个模块。上游：exfat 自 5.7、ntfs3 自 5.15 进入主线，但发行版是否把它们放进基础模块各不相同。

| 场景 | 使用的内核 | 状态 |
|---|---|---|
| 容器 + `store.img` / Windows 分区 | 基础内核（7.3） | 可用（store.img 已由 e2e-store 验证） |
| VM + `store.img` | 不需要（FIEMAP/FIBMAP + dm-linear） | 可用，与客户机内核无关 |
| VM + Windows 分区，Ubuntu 26.10（内核 7.x） | 客户机 | 自带 exfat，已验证 |
| VM + Windows 分区，Ubuntu 24.04 云内核（6.8） | 客户机 | 缺 exfat：`sudo apt install linux-modules-extra-$(uname -r)`（NTFS 用 ntfs-3g），已验证 |
| VM，其他发行版 | 客户机 | 未测试 |

## 文档

- [docs/INSTALL.zh-CN.md](docs/INSTALL.zh-CN.md)（[English](docs/INSTALL.md)）— 安装、配置参考、目录布局、命令行、FAQ
- [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md) — 架构、状态、路线图、限制、测试
- [docs/ventoy.md](docs/ventoy.md) · [docs/store-file.md](docs/store-file.md) · [docs/tui.md](docs/tui.md) · [build/README.md](build/README.md)
- 镜像源与 mirror（USTC/南大/清华/CERNET/官方）、`cloud-images` 源（各发行版官方云镜像 qcow2 VM）、Deepin/Mint 现状：[docs/sources.md](docs/sources.md) — `omloader source list|test`、`pull --source S --mirror M`。
- 桌面环境（Ubuntu GNOME / openSUSE KDE 虚拟机、Mint、Deepin 等）从哪里获取：[docs/desktops.zh-CN.md](docs/desktops.zh-CN.md)。

## 许可

[GPL-3.0](LICENSE)，与 Ventoy 相同。本项目不是 Open Container Initiative 的官方项目，与 OCI、Canonical 或 LXD 项目无关，也未获得它们的认可。
