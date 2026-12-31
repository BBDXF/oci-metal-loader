# 在 omloader 中运行 macOS:调研与方案

状态:**调研结论,尚未实现。** 本文的项目信息来自 2026-12 的网络调研(GitHub API 与各项目 README),未在本项目环境里逐一实测;标注"未验证"的条目不应作为依据。

## 1. 目标与前提

- 目标:评估 omloader 能否提供"运行 macOS"的能力。
- 测试机:AMD Ryzen 5600G(x86-64,Zen3,核显 Vega)。
- 法律:Apple 的许可协议只允许 macOS 运行在 Apple 品牌硬件上。本项目**不内置任何 Apple 的系统文件、固件、密钥或 OSK 字符串**,一律由用户自备,风险由使用者自行判断。

## 2. 三条路线

| 路线 | 本质 | 能运行什么 | 5600G |
|---|---|---|---|
| A. 用户态翻译层 | 在 Linux 上翻译 Mach/BSD 系统调用,加载 Mach-O | macOS 命令行和开发工具;图形应用部分可用 | 可以(x86-64) |
| B. 完整 macOS 虚拟机 | OpenCore + QEMU/KVM,macOS 以为自己在 Mac 上 | 完整 macOS 桌面 | 可以,但核显无驱动,流畅需要独显直通 |
| C. 内核替换/内核模块 | 把 XNU 放进 Linux 内核,或直接引导 XNU | 完整 macOS | 现有项目几乎都只支持 arm64 |

### 2.1 项目清单

| 项目 | 翻译的层 | x86-64 | 状态(调研时) |
|---|---|---|---|
| Darling (darlinghq/darling) | 用户态 `darlingserver` 实现 Mach IPC/Darwin 系统调用,Mach-O 加载,重写 AppKit(Cocotron) | 是 | 最成熟,GPL-3.0,仍活跃。早期内核模块 `darling-newlkm` 2023 年已放弃 |
| rosemary (microlift/rosemary) | Rust,Mach-O 加载器 + 重写的 Darwin 框架 + JIT | 是 | 活跃,GPL-3.0,成熟度需自测 |
| limbo (meme/limbo) | Linux 5.11 syscall user dispatch 拦截 XNU 系统调用,加载真 dyld | 是 | 已归档(2021),设计值得参考 |
| maloader (shinh/maloader) | 用户态 Mach-O 加载器 + 系统调用模拟 | 是 | 2022 后无更新,仅命令行工具 |
| wins-macho (DannyBaanks/WINS) | seccomp-bpf 拦截 Darwin 系统调用 | 是 | 很小,MIT,可借鉴 |
| xnulinux (AFK-surf/xnulinux) | XNU 编成 Linux 内核模块 | **否,仅 arm64** | 2026-11 创建,据称可引导 macOS 27 到桌面 |
| iDroid (tiann/iDroid) | 用自己的 `ikernel` 替换 XNU,在 Android/arm64 Linux 上运行 iOS/macOS | **否,仅 arm64** | 活跃,GPL-3.0,macOS 部分为实验性 |
| UniXNU、HackintARM | 在非 Apple 的 ARM64 上引导 XNU / EL2 hypervisor | 否 | 面向手机/平板芯片或 QEMU 模式 |
| OSX-KVM、quickemu、Docker-OSX | OpenCore + QEMU/KVM 完整 macOS | 是 | 成熟 |
| AmdXnuSupportPkg | AMD 上伪装 Intel CPUID/MSR 的 hypervisor | 是 | 已归档(2022) |
| Cider/Cycada(哥伦比亚大学) | 把 XNU 源码编进 Android 的 Linux 内核 | — | 从未开源,仅论文 |

**tinydroid(zhinea/tinydroid)与 macOS 无关**:它是在 Windows/Linux/浏览器里运行 Android 应用的 Wine 式项目。

**未验证、可信度低,不要参考**:LPNU(geomoded-sdk/lpnu)、machgate(kapablanka-rbx/machgate)。

### 2.2 共同限制

- 翻译层都没有 Apple 的闭源图形栈(Metal、WindowServer),图形界面应用多数跑不起来。
- 5600G 的 Vega 核显在 macOS 里没有驱动。需要独显时,可用的有 RX 6600 XT(Navi 23,原生支持到 macOS 26)和 RX 5700 XT(Navi 10,需 WhateverGreen,Tahoe 上有兼容问题)。RX 7000 系列无原生支持。
- arm64 的项目(xnulinux、iDroid)在 x86 主机上只能靠 QEMU TCG 模拟 arm64,速度大概率不可用(未验证)。

## 3. 建议路线与顺序

1. **路线 A:Darling 容器镜像(优先)。** 纯用户态,无需内核模块,可直接作为 omloader 的一种容器镜像(switch_root/overlay 路径),通过 binfmt_misc 注册 Mach-O,快照和实例机制可直接复用。范围先限定为"macOS 命令行和开发工具"。rosemary 作备选,半年后复查。
2. **路线 B:macOS kvm-vm 预设(见第 4 节)。** 想要完整桌面时才做;需要自备文件和(为了流畅)独显直通。
3. **路线 C:** xnulinux 等 omloader 支持 arm64 主机后再评估,现在只记录。

## 4. QEMU 方案(路线 B)如何处理

复用现有 `kvm-vm`(OVMF、swtpm、快照链、实例),增加一个 `machine: macos` 预设,**只生成 QEMU 参数和磁盘布局,不分发任何 Apple 文件**。

### 4.1 需要的输入(全部由用户提供)

1. **OpenCore 引导盘**:小 EFI 镜像,作为第一块启动盘(用户自备或用 OSX-KVM 等项目生成)。
2. **macOS 恢复镜像或已安装的磁盘**:恢复镜像可用 macrecovery 脚本从 Apple 服务器下载,由用户在自己机器上运行。
3. **SMBIOS 机型、序列号**:用户在 OpenCore 配置里生成。
4. **OSK 字符串**:由用户在配置里填写,项目不内置。

### 4.2 预设生成的 QEMU 要点

| 项 | 内容 |
|---|---|
| 机器 | `-machine q35`,OVMF 固件 |
| 模拟 Mac 设备 | `-device isa-applesmc,osk=<用户提供>` |
| CPU | 客体看到的是 Intel CPU 型号,**QEMU/KVM 下 AMD 主机通常不需要 AMD_Vanilla 内核补丁**(LongQT-sea/OpenCore-ISO、zoxknez/macos-vm 的说法,我们未实测)。型号随版本:Big Sur/Monterey 用 Penryn,Ventura/Sonoma 用 Haswell,Sequoia/Tahoe 用 Skylake(来自 zoxknez/macos-vm,单一来源)。Ventura 及以上需要 AVX2(5600G 支持) |
| KVM 参数 | AMD 上通常需 `kvm.ignore_msrs=1`(omloader 在启动前设置并在预检里提示) |
| 存储 | SATA(`ich9-ahci`)或 NVMe,**不用 virtio** |
| 网卡 | `vmxnet3` 或 `e1000-82545em` |
| 输入 | `usb-kbd`、`usb-tablet`(`usb-ehci`/`nec-usb-xhci`) |
| 显示 | 默认 VNC/SDL 软件渲染(卡顿);有独显时 VFIO 直通,走现有 `display.mode: vfio`(目前 MVP 里被拒绝,需要先实现) |

### 4.3 与 omloader 现有能力的衔接

- 磁盘走现有 dm-snapshot/qcow2 快照,可回滚;每个实例有独立的 NVRAM 和快照树(已有 per-instance NVRAM)。
- 向导新增 macOS 预设:检查用户提供的文件是否齐全,缺失时给出明确提示,而不是启动后黑屏。
- 预检新增:`/dev/kvm` 可用、AMD 时 `ignore_msrs`、OpenCore 盘存在、OVMF 可用。
- 不在 CI 里测 macOS 本体;只测参数生成(golden 测试)和预检逻辑。

### 4.4 在 5600G 上的预期

- 能启动的前提:OpenCore 配置与所选 macOS 版本匹配。AMD_Vanilla 补丁只在真机或 VMware 的 AMD 主机上才需要,KVM 里一般不用。
- 无 GPU 加速时界面卡顿,仅适合测试软件和开发。
- App Store、iMessage、iCloud 依赖正确的序列号,可能被 Apple 拒绝,不保证可用。
- 不支持 Apple Silicon 版 macOS(ARM)在 x86 主机上运行。

### 4.5 实施前先做的手动验证

1. 在 5600G 上用 OSX-KVM 手工跑通一次,确认 AMD 补丁和显示方案可行。
2. 记录它用到的完整 QEMU 命令行,与 4.2 对照,再决定是否值得做向导。

## 5. 版本上限

- **macOS 26 Tahoe 是 x86(Intel/OpenCore)能运行的最后一个版本**(最新约 26.7.x)。Apple 已在 WWDC 2025 宣布,macOS 27(Golden Gate,2026-09-14 发布)只支持 Apple Silicon,删除了 Intel 内核和驱动,OpenCore Legacy Patcher 也表示不会尝试支持。来源:MacRumors、oclp.dev、borncity(2026)。
- OSX-KVM 的 `fetch-macOS-v2.py` 列表已含 Tahoe(26),README 推荐 Sonoma(14)。有人在 AMD Ryzen 9 3950X + KVM 上跑通 Tahoe 26.7.1(mickys/kvm-tahoe-nvidia,实验性,含独显直通)。
- 在 x86 上跑 macOS 27 的 `hao`(lythka/hao)是开发者预览,靠把 ARM 程序在 Intel 上运行的层实现,仅在一台 2012 款 MacBook Pro 上证明过,不作为本项目目标。
- 实际建议:追求稳定选 Sonoma(14)或 Sequoia(15);要最新选 Tahoe(26),但 AMD_Vanilla 之类对新版本的修补周期不确定。

## 6. 待决问题

- 目标是命令行和开发工具,还是完整图形桌面?(决定先做 A 还是 B)
- 是否有可直通的受支持独显?
- 需要的 macOS 版本?(决定 OpenCore 与 AMD 补丁的兼容性)
