# GazeDrop macOS 伴侣审核复现五步（T10）

>  canonical 目标路径（看板仓 pico-space-pro-kit-claude）：`docs/iterate/gazedrop-review-notes.md`。
> 分区 F 按本轮约束只在 GazeDrop worktree `_wt/gazedrop/F` 内提交，故正文先落在本仓 `docs/iterate/gazedrop-review-notes.md`，由集成/编排环节复制到看板仓同名路径（见 `docs/iterate/contracts/F-T10.md`）。
> 适用产物：`gazedrop-macos-0.1.0-universal.tar.gz`（T10 `packaging/macos/build-package.sh` 生成，universal2，含 gazedropd/gazedrop CLI、正式 Web 构建、install/uninstall、GazeDrop Companion.app、SHA256SUMS、BUILDINFO）。公开下载地址由 U9 授权发布；审核员也可按 `packaging/macos/README.md` 从源码构建。

1. **校验解压**：在产物目录执行 `shasum -a 256 -c SHA256SUMS`（校验 tar.gz 与 app zip）；`tar xzf gazedrop-macos-0.1.0-universal.tar.gz`；`cd gazedrop-macos-0.1.0-universal && shasum -c SHA256SUMS`，包内 31 个载荷文件应全部 OK。
2. **安装**：`./install.sh` 默认装到 `~/.gazedrop/current`，并把 `gazedrop`/`gazedropd` 链到 `~/.local/bin`，不注册后台；需要开机自启加 `--launchd`（用户级 LaunchAgent `dev.gazedrop.companion`，仅监听 127.0.0.1:9499）。隔离验证：`PREFIX=/tmp/gd-prefix GAZEDROP_STATE_DIR=/tmp/gd-state GAZEDROP_NO_BIN_LINKS=1 ./install.sh`。
3. **启动正式网页**：运行 `~/.gazedrop/current/gazedrop-up.sh`，出现 health 后浏览器打开 <http://127.0.0.1:9499/>。网页、API、WebSocket 同端口，由 `gazedropd --web-dir` 提供；另开终端 `gazedrop status` 应显示版本 0.1.0 与健康探针。双击包内 `GazeDrop Companion.app` 等价；包未 Apple 公证，首次被 Gatekeeper 拦截时右键 → 打开，或 `xattr -dr com.apple.quarantine "GazeDrop Companion.app"`。
4. **真实收发**：有 PICO 头显时按仓库 README「连接 Mac 与 PICO」走同一可信局域网（`gazedrop-up.sh` 默认 `:9499` 并广播 mDNS）或已授权 USB 调试隧道；头显选设备、核对四符号、发送，Mac 网页收件箱点 **接受并保存**，文件落 `~/Library/Application Support/GazeDrop/downloads`，发送与落盘 SHA-256 一致。无头显时在仓库运行 `./packaging/macos/verify-package.sh <tar.gz>`：脚本在临时目录完成隔离安装、双实例回环、正式网页资源加载、262 KB 中文文件名文件发送→待决→批准→落盘哈希一致、`.app` 启停与卸载；本轮已实跑输出 `PACKAGING VERIFY OK`。
5. **卸载排障**：`~/.gazedrop/current/uninstall.sh` 移除 LaunchAgent 与符号链接并保留版本/状态，加 `--purge` 删除 `~/.gazedrop` 与状态目录。日志：up 脚本在 `~/Library/Logs/gazedrop-xr/gazedropd.log`；LaunchAgent/.app 在 `~/Library/Application Support/GazeDrop/logs/gazedropd.log`。

边界：本包为本地可复现构建，不含 Apple 签名/公证（由用户本人开发者身份完成）；Android 正式签名链见 T08 与 U3；公开下载与旧 Release 取代说明属 U9 对外写；头显同版真机端到端与 30 分钟稳定性见 T12。
