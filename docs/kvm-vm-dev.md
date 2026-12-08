# kvm-vm 开发说明(内部:泳道与接口)

分支 `feature/kvm-vm`(自 origin/main)。契约:`internal/kvm/contract.go` 与 `internal/kvm/devdcfg/`(L0 冻结,改动请找 L0)。

## 泳道与写入范围(互不重叠)
状态:L0、L1、L3、L5 已完成并合入;**L2 为下一步**;L4、L6、L7 待做。

| 泳道 | 内容 | 独占文件 |
|---|---|---|
| L0 | 契约、子命令空壳、`runBoot` 分派 | `internal/kvm/{contract,boot}.go`、`devdcfg/` |
| L1 | `kvm:` 配置类型/校验/schema/`import kvm-vm`、`ports.policy`、`hid.mode` | `internal/config/{kvm_types,validate,load}.go`、`configs/defaults.yaml`、`schema/*`、`internal/imgimport/*`、`cmd/omloader/import_kvm.go` |
| L2 | 启动器、MakePlan、cmdline、QMP、state 侧车、`kvm doctor`、`boot --dry-run` | `internal/kvm/{preflight,plan,cmdline,qmp,launch,restore,share}.go`、`internal/boot`(仅 kvm-vm)、`internal/snapmgr/{store,state}.go` |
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
