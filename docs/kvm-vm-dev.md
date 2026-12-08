# kvm-vm 开发说明(内部:泳道与接口)

分支 `feature/kvm-vm`(自 origin/main)。契约:`internal/kvm/contract.go` 与 `internal/kvm/devdcfg/`(L0 冻结,改动请找 L0)。

## 泳道与写入范围(互不重叠)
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
