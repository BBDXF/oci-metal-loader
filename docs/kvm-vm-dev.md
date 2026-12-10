# kvm-vm 开发说明(内部:泳道与接口)

分支 `feature/kvm-vm`(自 origin/main)。契约:`internal/kvm/contract.go` 与 `internal/kvm/devdcfg/`(L0 冻结,改动请找 L0)。

## 泳道与写入范围(互不重叠)
状态:L0、L1、L2、L3、L5 已完成并合入;L4、L6、L7 待做。范围收敛:无 macOS/OpenCore;无 Mesa/GL(`local` = cage + pixman + SDL 软件渲染)。

| 泳道 | 内容 | 独占文件 |
|---|---|---|
| L0 | 契约、子命令空壳、`runBoot` 分派 | `internal/kvm/{contract,boot}.go`、`devdcfg/` |
| L1 | `kvm:` 配置类型/校验/schema/`import kvm-vm`、`ports.policy`、`hid.mode` | `internal/config/{kvm_types,validate,load}.go`、`configs/defaults.yaml`、`schema/*`、`internal/imgimport/*`、`cmd/omloader/import_kvm.go` |
| L2 | 启动器、MakePlan、cmdline、QMP、state 侧车、`kvm run/plan/doctor`、`boot --dry-run` | `internal/kvm/{preflight,plan,cmdline,qmp,launch,restore,share,env,power}.go`、`internal/boot`(仅 kvm-vm)、`internal/snapmgr/{store,state}.go` |
| L3 | devd(sysfs/peer/uevent/QMP 占位/策略/HID/evdev) | `internal/kvm/devd/*`、`cmd/omloader/devd.go` |
| L4 | TUI | `internal/tui/*`、`cmd/omloader/{tui,tui_oneshot}.go` |
| L5 | 单个 add-on `kvm.sqfs` + attach/detach/status | `internal/kvm/addon.go`、`build/*`、`Makefile` |
| L6 / L7 | e2e / 文档 | `test/*kvm*` / `docs/*`、`README*` |

依赖顺序:L0 → (L1 ∥ L3 ∥ L5) → L2 → L4 → L6 → L7。每次合入 `gofmt`/`go vet`/`go test` 全绿。

## 接口要点
- `omloader kvm ...`、`omloader devd ...` 经 `m4Commands` 在 `init()` 注册(`cmd/omloader/{kvm,devd}.go`),当前为 "not implemented" 空壳。
- `runBoot` 在 `type: kvm-vm` 时调用 `kvm.RunBoot(kvm.BootArgs, out, errw) int`(L2 实现)。TUI 调用方须在 kvm-vm 退出后回到 TUI,且不停 udev 队列(L4)。
- devd.json(`/run/omloader/kvm/<name>/devd.json`):L2 写、L3 读,类型 `devdcfg.Config`;`ports.policy: all|table`,`hid.mode: window|evdev|usb-host`(已解析,无 auto)。
- 路径:QMP `/run/omloader/kvm/<name>/qmp.sock`;状态侧车 `<snaproot>/<image>/<node>.state/{OVMF_VARS.fd,tpm/}`;add-on `omloader/addons/kvm.sqfs`(挂 `/run/omloader/kvm-addon`,其 `usr/` overlay 到 `/usr`)。
- xHCI 默认 `id=omxhci,p2=15,p3=15`(QEMU 上限 15)。
- USB 无端口表 → `policy: all`:转发全部设备,永久排除启动盘、hub、宿主已挂载存储;纯 HID 默认不走 usb-host。
- 显示 `local|vfio`(vfio MVP 外)+ `debug_vnc`;退出动作 `poweroff|reboot|tui`;TPM、大页、pinning 等字段保留但校验报"未实现"(L1)。

完整设计与计划见维护者的 `kvm-vm-design.md` / `kvm-vm-mvp-plan.md`。

## devd 不变量(用户决定:不启动 kvm-vm 就不做任何 USB 转发)
- `omloader devd` **不是常驻服务**:无 systemd unit、无 udev 规则、无自启动、不挂在 loader 启动路径、宿主启动时不做 chmod/ACL/驱动解绑。
- 只作为**某一个运行中 kvm-vm 会话的子进程**:L2 在 QEMU 的 QMP 套接字就绪后启动 `omloader devd run --config <run>/devd.json --pid <qemu-pid>`;无存活 QMP 套接字时 `run` 拒绝启动(`ErrNoVM`);同一 VM 第二个实例拒绝(`devd.lock` flock);QEMU 退出(套接字不可连/pid 消失,约 4 s 内)即退出并执行还原。
- 在 QEMU 存在之前不触碰任何 USB/evdev 节点:占位设备与 `input-linux` 对象都经 QMP 创建;只有 `plan|ports|status` 只读命令可在无 VM 时使用。
- 崩溃兜底:L2 在其清理路径(QEMU 退出/崩溃后,等价 ExecStopPost)调用 `omloader devd restore --run-dir <run>`(幂等,只按 `devd-restore.json` 记录行事:QMP 仍在则 object-del/device_del,再对无驱动的接口 `drivers_probe` 重新绑定)。
- 状态文件 `<run>/devd-status.json`(schema `devd.Status`,TUI 用 `omloader devd status --json`)。
- QEMU 的 QMP chardev 同时只服务一个客户端:devd 用短会话(每次 reconcile 拨号-批量-关闭),L2 的 QMP 使用也应短会话,或自行另开一个 monitor。

## L2 启动器(实现说明)
- 入口 `kvm.RunBoot` → `Env.Run`(`Env` 注入 Runner/进程启动器/QMP 拨号/时钟/信号,测试用假实现)。`Prepare` 无副作用地算出 plan、快照栈、argv、devd.json(`--dry-run` 打印它们)。
- 运行顺序:preflight(缺 qemu 时自动 attach add-on 一次)→ `boot.BuildPlan`(kvm-vm 复用 lxd-vm 的快照树;不做 kexec,不做 vm_root_size 扩容)→ base 校验戳 `base.verified`(size+mtime 命中则不重算 sha256;`verify.base_checksum: skip` 关闭)→ 保存 tree、建 COW、种 `<node>.state/OVMF_VARS.fd`(祖先 → `firmware/OVMF_VARS.base.fd` → 发行版模板)→ governor(先写 `restore.json`)→ `boot.AssembleStack`(loop `--direct-io=on`,失败回退)→ virtiofsd(sandbox chroot,失败回退 none)→ QEMU(cage 包装)→ QMP 就绪(`qmp.sock` 给 devd,`qmp-ctl.sock` 给启动器长会话)→ **此时才**启动 `omloader devd run`→ 监控(QMP 事件、信号/电源键→`system_powerdown`,超时→`quit`→SIGKILL)。
- 退出清理(逆序,必执行):devd 停止 + `devd restore --run-dir` → QEMU 兜底 kill → virtiofsd → dm/loop 拆除(busy 重试 5 次,失败仅告警)→ squashfs 卸载 → governor 还原 → 退出动作(`poweroff|reboot` 调 `systemctl`;`tui` 返回 0 回到菜单;崩溃走 `kvm.exit.on_crash`,rc=1)。
- `omloader boot`/TUI 对 kvm-vm:不停 udev 队列;rc==0 后回到 TUI 而不是退出(`cmd/omloader/tui.go`)。
- state 侧车钩子在 `snapmgr`:删除节点/revert/临时节点 GC 时随 `.cow` 删除;`Verify` 不把 `.state` 当孤儿;flatten 把终节点 NVRAM 写成新镜像 `firmware/OVMF_VARS.base.fd`。

## Test(e2e-kvm)
L6 的端到端一次通过,在**远端**(nested KVM)运行。外层 QEMU 引导 loader(VGA 虚拟成 `/dev/dri/card0`、xHCI 带 usb-kbd/usb-storage、启动 U 盘即那根 xHCI),attach `kvm.sqfs`,再在 cage/pixman/SDL 下 `omloader kvm run` 一个极小的 direct-kernel 客机(`kvm.debug.*`,uefi + NVRAM)。
- 入口:`make e2e-kvm`(≈ `make kvm-addon-remote` + `make fixture` + `make sync` 之后),脚本 `test/e2e-kvm.sh`。
- 依赖产物:`out/omloader.iso`(`make iso-remote`)、`out/kvm.sqfs`、`out/fixture-{vmlinuz,initrd.img}`(`make fixture`)、静态 busybox(`apt install busybox-static`);宿主允许时用嵌套 KVM,否则外层 QEMU 也退回 TCG(内层更慢)。
- 客机由 `test/make-kvm-guest.sh` 构建:fixture 内核 + (fixture initramfs 拼上一个含静态 busybox 与 `test/kvm/guest-init` 的迷你 cpio)+ 64 MiB 空 raw 盘 → `out/kvm-guest/{vmlinuz,initrd.img,base.raw}`。
- loader 内钩子 `test/kvm/hook.sh` 与外层脚本经串口日志的 `E2EKVM:<MARK>` 行通信(外层 QMP:screendump、device_add/del、system_powerdown);Env:`SKIP_PAYLOAD=1`(复用 `out/omloader-payload.cpio.gz`)、`TIMEOUT`(默认 900 s)。
- 显示栈结论(e2e 实测):无 Mesa 时 SDL2 的 **Wayland 后端**在 cage 下会挂死(libdecor 无插件)/段错误(GL 窗口重建),因此 QEMU 的 SDL 走 **cage 自带的 Xwayland + `SDL_VIDEODRIVER=x11`**;add-on 带 `xwayland`、`xkbcomp`、`libgl1/libglx0`(glvnd 薄库,非 Mesa)。
- 电源键:启动器在 VM 期间持有 logind `handle-power-key` inhibitor,否则宿主 loader 会被 logind 关机;键由启动器的 evdev 监听转成客机 `system_powerdown`。
- xHCI:`usb-kbd`/`usb-tablet` 固定在最高两个端口(`devd.ReservedTop`),占位符只用其余端口(否则 `usb port N not found (in use?)`)。
- 典型耗时:`make e2e-kvm` ≈ 233 s(嵌套 KVM,48 项断言全过)。
- 覆盖(除 doctor/attach/出画/guest 标记/USB 占位与热插拔/退出与电源/快照侧车/不变量外):virtiofs 共享
  读+写回、UEFI secure-boot 变体(q35 `smm=on` + `cfi.pflash01 secure=on`,SB 版 OVMF,新 NVRAM 种自
  `OVMF_VARS_4M.ms.fd`)、热键 force-stop(QMP 注入 `sendkey ctrl-alt-shift-f12` → devd 日志
  `force_stop hotkey`)、raw-squashfs base 上 `--direct-io=on` 失败静默回退、Debian live 13 上 attach
  add-on(QEMU 10.0.13、ldd 无缺库、doctor ok)。
