# GazeDrop XR macOS 伴侣打包（T10）

本目录把当前 `ux/consent-first-sharing` 头显分支对应的 **Go 守护进程 + CLI + 正式 React 网页伴侣** 打成可复现的 macOS 分发包，供审核员与用户在没有源码、没有 Node/Go 工具链的 Mac 上安装并复现核心收发流程。

产物（`packaging/macos/dist/`，由 `build-package.sh` 生成，不入库）：

- `gazedrop-macos-<version>-universal.tar.gz`：通用二进制（arm64 + x86_64），内含 `bin/gazedropd`、`bin/gazedrop`、`web/`（正式构建的网页）、`install.sh`、`uninstall.sh`、`gazedrop-up.sh`、`apps/GazeDrop Companion.app`、`SHA256SUMS`、`BUILDINFO.txt`。
- `GazeDrop-Companion-<version>.zip`：自包含双击 `.app`（二进制与网页在包内 `Contents/Resources/companion/`）。
- `SHA256SUMS`：上述两个对外产物的 SHA-256。

版本号取自 `daemon/internal/server/server.go` 的 `server.Version`，可用 `GAZEDROP_VERSION=x.y.z` 覆盖。

## 从源码构建

```sh
# web/node_modules 缺失时，可从主检出目录建符号链接，不要重新安装：
#   ln -s /path/to/gazedrop-xr/web/node_modules web/node_modules
./packaging/macos/build-package.sh
```

脚本会执行 `npm run build`、交叉编译 darwin arm64/amd64 并用 `lipo` 合成 universal2、生成图标与校验和。需要 macOS 自带的 `sips`、`iconutil`、`ditto`、`lipo`。

## 审核员五步复现（tar 包）

1. **校验并解压**：
   ```sh
   shasum -a 256 -c SHA256SUMS          # 校验 tar.gz 与 app zip
   tar xzf gazedrop-macos-<version>-universal.tar.gz
   cd gazedrop-macos-<version>-universal
   shasum -c SHA256SUMS                 # 校验包内全部载荷文件
   ```
2. **安装**（默认装到 `~/.gazedrop/current`，并把 `gazedrop` CLI 链到 `~/.local/bin`；不注册后台服务）：
   ```sh
   ./install.sh
   ```
   需要开机自启的用户运行 `./install.sh --launchd`（注册用户级 LaunchAgent `dev.gazedrop.companion`，仅监听 `127.0.0.1:9499`，日志在 `~/Library/Application Support/GazeDrop/logs/`）。
3. **启动并打开正式网页**：
   ```sh
   ~/.gazedrop/current/gazedrop-up.sh
   ```
   浏览器打开 <http://127.0.0.1:9499/>。网页、WebSocket 与 API 由同一个 `gazedropd --web-dir` 提供；`gazedrop status` 可做回环探针。
4. **完成一次真实收发**：
   - 与 PICO 头显：按仓库根 `README.md`「连接 Mac 与 PICO」使用同一可信局域网（`gazedrop-up.sh` 默认监听 `:9499` 并广播 mDNS）或已授权的 USB 调试隧道（`scripts/renew-usb-peer.sh`）；头显选设备、核对四符号、发送，Mac 网页收件箱点 **接受并保存**，文件落在 `~/Library/Application Support/GazeDrop/downloads`（LaunchAgent/.app 布局）或 `~/Downloads/GazeDrop`（手动指定默认布局时）。
   - 无设备时的 Mac 侧自检：在两个隔离目录各起一个包内 `gazedropd`（不同端口、`--no-mdns`），用包内 `gazedrop send --url` 发送文件，再用 `gazedrop inbox --pending` 与 `gazedrop approve` 完成决定，比对落盘 SHA-256。仓库内 `./packaging/macos/verify-package.sh <tar.gz>` 把这条链路（含安装、网页资源、`.app` 生命周期、卸载）全部自动化。
5. **卸载**：
   ```sh
   ~/.gazedrop/current/uninstall.sh          # 移除 LaunchAgent 与符号链接，保留版本和状态
   ~/.gazedrop/current/uninstall.sh --purge  # 同时删除 ~/.gazedrop 与状态目录
   ```

双击 `.app` 的用户：解压 `GazeDrop-Companion-<version>.zip` 后把 **GazeDrop Companion** 拖到 Applications，双击即启动回环守护并打开网页；退出 App 会停止守护。包未做 Apple 公证/签名（发行签名与公证由用户本人的开发者身份完成，见待办 U3/U9），首次被 Gatekeeper 拦截时可右键 → 打开，或执行 `xattr -dr com.apple.quarantine "/Applications/GazeDrop Companion.app"`。

## 隔离测试布局

安装脚本支持环境变量重定向，便于在临时目录从零验证，不触碰本机常驻伴侣与 `~/Library/LaunchAgents`：

```sh
PREFIX=/tmp/gd-prefix GAZEDROP_STATE_DIR=/tmp/gd-state \
  GAZEDROP_NO_BIN_LINKS=1 ./install.sh
PREFIX=/tmp/gd-prefix GAZEDROP_STATE_DIR=/tmp/gd-state ./install.sh --print-launchd-plist | plutil -lint -
```

## 安全与网络口径

- 包内 LaunchAgent 与 `.app` 默认只绑定回环 `127.0.0.1`，并关闭 mDNS、本地 Agent 扫描与系统通知；需要局域网被头显发现时，用 `gazedrop-up.sh`（默认 `:9499` + mDNS）或自行调整启动参数。
- 配对与传输协议 v1 使用临时 X25519 派生四符号比对材料与 HMAC confirm proof、SHA-256 校验；业务载荷在可信本地链路或已加密隧道内传输（见 `docs/PROTOCOL.md` 与待办 T53 的裁决）。
- 本目录脚本不生成、不引用任何真实 keystore 或密码；Android 签名见 `android/keystore.properties.example` 与 T08。

## English

`build-package.sh` assembles a versioned, universal macOS companion from the Go daemon/CLI and the production React web build: a tarball with `install.sh`/`uninstall.sh` and a self-contained `GazeDrop Companion.app`, plus `SHA256SUMS`. Reviewers verify checksums, run `./install.sh`, start `gazedrop-up.sh`, open <http://127.0.0.1:9499/>, and complete a real transfer (headset over trusted LAN/USB tunnel, or two isolated loopback daemons). `verify-package.sh` automates the isolated install, health probe, web serving, transfer-with-approval and SHA-256 match, app lifecycle and uninstall. The package is not Apple-notarized; use right-click Open or `xattr -dr com.apple.quarantine` on first launch.
