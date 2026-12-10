OCI Metal Loader - bundle / 统一压缩包
=====================================
This zip = the ROOT of the Ventoy data partition. / 本压缩包 = Ventoy 数据分区的根目录。

EN
1. Install Ventoy on your USB stick (UEFI machine, Secure Boot OFF). Verify the zip: sha256sum -c --ignore-missing SHA256SUMS (release page).
2. INSTALL: extract this zip into the ROOT of the Ventoy data partition (exFAT, NTFS, ext4, xfs or FAT32).
   It creates omloader/ (omloader-mini.iso, inject/omloader-payload.cpio.gz, boot.yaml, sources.yaml, images/, lives/, firmware/, addons/) and ventoy/ (ventoy_grub.cfg, ventoy.json.example).
   Never overwrite your ventoy/ventoy.json: merge ventoy/ventoy.json.example by hand.
3. Edit omloader/boot.yaml (all commented out), put images into omloader/images/, boot the stick. F6 opens the omloader menu (mini / Debian live; live ISOs go to omloader/lives/).
4. UPGRADE: overwrite only omloader/omloader-mini.iso, omloader/addons/kvm.sqfs, omloader/inject/ and ventoy/ventoy_grub.cfg. Never touch omloader/images/, omloader/store.img, omloader/boot.yaml.
SECURITY: every guest gets the PUBLIC default login  oci / Oci123  (root: same password, console autologin).
Change it in omloader/boot.yaml (guest_defaults) before connecting a guest to a network.
Docs: docs/INSTALL.md (English), docs/INSTALL.zh-CN.md (中文) in https://github.com/BBDXF/oci-metal-loader

中文
1. 在 U 盘上安装 Ventoy（UEFI 电脑，关闭 Secure Boot）。先校验压缩包：sha256sum -c --ignore-missing SHA256SUMS（发布页）。
2. 安装：把本压缩包解压到 Ventoy 数据分区（exFAT、NTFS、ext4、xfs 或 FAT32）的【根目录】。
   会生成 omloader/（omloader-mini.iso、inject/omloader-payload.cpio.gz、boot.yaml、sources.yaml、images/、lives/、firmware/、addons/）和 ventoy/（ventoy_grub.cfg、ventoy.json.example）。
   不要覆盖已有的 ventoy/ventoy.json：请手工合并 ventoy/ventoy.json.example。
3. 编辑 omloader/boot.yaml（全部已注释），镜像放进 omloader/images/，用 U 盘启动。F6 打开 omloader 菜单（mini / Debian live；live ISO 放 omloader/lives/）。
4. 升级：只覆盖 omloader/omloader-mini.iso、omloader/addons/kvm.sqfs、omloader/inject/、ventoy/ventoy_grub.cfg。不要动 omloader/images/、omloader/store.img、omloader/boot.yaml。
安全提示：所有客户系统都有公开的默认登录  oci / Oci123（root 同密码，控制台自动登录）。
接入网络前请在 omloader/boot.yaml 的 guest_defaults 里修改。
文档：https://github.com/BBDXF/oci-metal-loader 中的 docs/INSTALL.md（English）、docs/INSTALL.zh-CN.md（中文）
