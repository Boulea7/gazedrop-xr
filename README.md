# GazeDrop XR

用 PICO Space Pro 和附近的电脑或另一台头显互传文件。发送方在自己的设备上选择文件，接收方核对配对码后决定是否保存。截图、文档和已有的 `.agctx.json` 上下文文件都可以通过系统文件选择器发送。

## 传输演示

进度条显示当前文件实际传输的字节数。下面的截图和实录来自使用旧版瞄准图标的 `64842fc`。截图记录了两个隔离的本地伴侣传送 21.3 MB 公开测试照片时的进度。[照片来源为美国国家公园管理局](https://npgallery.nps.gov/AssetDetail/F44FF828-155D-4519-3E8CDA6F43338416)

![发送沙丘照片，已发送 7.4 MB，进度为 34%](docs/media/transfer-progress.png)

另一段 7.6 秒实录展示了 14.9 MB 测试文件的传送、送达和保存回执。两个桌面伴侣经本机回环连接，接收方点击保存后，落盘文件与源文件的 SHA-256 一致。[播放传输演示](https://github.com/user-attachments/assets/be9afbbd-8eff-472c-ba15-baa624133d00)

## 在头显上使用

1. 点击 **选择文件**，可以先预览所选照片。在附近设备列表中选择接收方，点击 **与此设备配对**。两台设备应连接到同一受信任的局域网，或通过已授权的调试隧道连接。
2. 在另一台设备的 GazeDrop 查看配对码。核对两边的符号和顺序后，在发送端点击 **配对码一致**。
3. 检查文件名、大小和接收方，点击带有接收设备名称的发送按钮。头显显示传输进度。
4. 接收方打开 **收件箱**，检查发送设备、文件名、大小和配对码，选择 **接受并保存** 或 **拒绝**。接受的普通文件保存在 `Downloads/GazeDrop`。使用系统文件管理器即可打开。
5. **传输记录**显示本次运行中已送达、已保存及已拒绝的文件。旧版对端仅返回送达回执时，最终保存状态未知。等待接收的文件应在关闭应用前处理。

也可以在系统文件或相册中选中一份文件，点 **分享 → GazeDrop**。文件会出现在发送页，可预览支持的图片。选择接收设备、核对配对码并点击发送后才会开始传输。

分享一段会话摘录或交接说明时，在头显发送页点 **分享摘录**，也可以在其他应用中选中文字后共享给 GazeDrop。预览显示接收方将看到的全文，最多 4 KiB，识别到的疑似密钥会在预览中遮盖。核对文字、接收方和配对码后，再点带设备名的发送按钮。旧版接收端需要先升级才能接收文字摘录。

接收方可以展开阅读并选择保存或拒绝。接受的摘录以 UTF-8 纯文本保存。头显在 **收件箱 → 已存摘录** 里可以重读和复制，重开应用后仍可查看。Mac 默认放在 `~/.gazedrop/inbox/`，可在 Finder 按 **⌘⇧G** 打开这个目录。待确认的文字摘录保存在当前收件进程中，请在退出前处理。发送方只有在原配对仍有效并取得对应决定后，才显示已保存或已拒绝。

默认语言为中文。顶部的 **English** 可切换语言，选择会保留。

在 PICO 的 **空间视图 → 空间选设备** 中，可以给已核对配对码的接收设备标记实际位置。把右手柄放到设备旁，按提示用 A 键标记。完成系统眼动校准后，选择 **核对注视位置**，看向光点并按 A 键。之后可以注视已标记的位置再按 A 键选中接收方，最后仍要在发送页按下带设备名的发送按钮。位置不可用、眼动权限未授予或标记过于接近时，可以直接 **按名称选择**。

如果文件已经完整到达新版 Mac 伴侣，重启后可以回到 **收件箱**，按原来的配对码决定保存或拒绝。Mac 自接收起保留待收文件和决定记录 24 小时，超过时限会清理尚未保存的文件。已经保存到 **下载/GazeDrop** 的文件由你管理。

接收设备校验完文件后，发送页会标出 **已送达**。接收方点保存或拒绝后，下面会显示这次决定。临时断线时，原配对有效期间会继续查询。原配对到期或接收设备已关闭这份回执时，页面会保留送达记录；可请接收方在收件箱核实。发送端的伴侣服务已退出时，也请先向接收方核实，再决定是否重新发送。

## 连接 Mac 与 PICO

在电脑的仓库根目录构建网页和配套服务。以下命令用于通过已授权的 USB 或无线调试隧道连接头显。

```sh
make build-daemon
(cd web && npm ci && npm run build)
./daemon/bin/gazedropd --listen 127.0.0.1:9499 --peer-id my-gazedrop-mac --no-mdns --no-agent-scan --web-dir "$PWD/web/dist"
```

在 Mac 打开 [本机网页伴侣](http://127.0.0.1:9499/)。网页、连接状态和传输记录使用这一个端口。开发时也可在 `web` 目录运行 `npm run dev`，通过终端显示的地址访问，由 Vite 转发到本机 9499 服务。

另开终端，启动只处理配对和文件请求的头显入口。Mac 网页上的收件决定仍由本机操作。

```sh
./daemon/bin/gazedropd --listen 127.0.0.1:24997 --peer-forward 127.0.0.1:9499
```

在仓库根目录构建调试包。安装时用 `adb devices -l` 确认目标，再将命令中的 `SERIAL` 替换为对应的 USB 或无线序列号。以下命令让头显通过专用入口找到这台电脑。

```sh
(cd android && ./gradlew assembleDebug)
adb -s SERIAL install -r android/app/build/outputs/apk/debug/app-debug.apk
adb -s SERIAL reverse --no-rebind tcp:9499 tcp:24997
adb -s SERIAL shell am start -n dev.gazedrop.xr/.platform.LaunchActivity
```

只使用 USB 隧道时，先运行 `adb -s SERIAL forward --no-rebind tcp:24998 tcp:9498`，在所选头显上打开 GazeDrop，再从仓库根目录运行以下命令，需要 `curl` 和 `jq`。它每 30 秒向 Mac 登记同一台头显，短暂断线时每 5 秒重试。遇到另一台设备会立即停止，连续四次失败也会退出。保持终端运行，在 Mac 网页点选头显并核对双方的配对码。按 Ctrl-C 可停止，登记会在最后一次成功后的 90 秒到期。

```sh
./scripts/renew-usb-peer.sh
```

调试包和发布包均支持同一受信任局域网的 mDNS 设备或回环隧道。客户端在连接前校验私有目标地址，传输期间固定该地址。传输协议 v1 使用 HTTP、临时 X25519 配对和 SHA-256 文件校验。需要链路加密时，请使用已加密的可信隧道。

在同一受信任局域网双向使用时，可把监听地址改为 `:9499` 并移除 `--no-mdns`。在两台设备打开 GazeDrop 后，从附近设备列表选择对方。Mac 上的网页仍由本机浏览器打开。

要在另一端口并行运行独立伴侣，请指定固定的 `--peer-id`，并为 `--downloads-dir`、`--inbox-dir` 和 `--staging-dir` 选择独立目录。在头显建立对应调试转发后，打开 `gazedrop://beam?peer=PEER_ID&host=127.0.0.1&port=PORT`，其中 `PEER_ID` 来自该伴侣的 `/api/v1/self`。点击配对、核对符号后可选择 **记住本机连接**。下次从启动器打开时，这台电脑会出现在设备列表中，发送前仍要重新配对。**忘记本机连接**可移除记录。

## English

GazeDrop shares files between a PICO Space Pro and another headset or computer. Start the desktop companion and the headset app, select the receiving device and pair. Compare the pairing code on both displays, choose your file, and send. The receiver reviews the request in **Inbox**, then accepts or declines. Accepted files appear in **Downloads/GazeDrop**.

**Transfers** shows when a file arrives and when its recipient saves or declines it. A Mac receiver keeps complete, verified incoming files and their decisions for 24 hours across companion restarts. The original sender can check that file's receipt until its pairing expires. Restarting the sending service clears its outgoing history. The desktop command-line tools can also prepare context files for manual sharing.

## 应用图标

GazeDrop 的原创图标“收件槽”是一张正滑入浅蓝色槽口的文件。PICO 启动器将底板、文件和槽面分成三层，网页标签、已安装的网页伴侣与 Android 启动器沿用同一图形。[新旧图标对照](https://github.com/user-attachments/assets/fd9e2b2e-1b42-44eb-88e5-02ea028a1860) · [可编辑 SVG](brand/gazedrop.svg) · [图标导出与验证](brand/README.md)

## 开发入口

- Android 客户端使用 PICO Spatial Compose。运行 `./gradlew testDebugUnitTest lintDebug assembleDebug` 验证编译、测试与 APK。
- 桌面伴侣位于 `web`，使用 React。守护进程和 CLI 位于 `daemon`，提供 mDNS、握手、传输和收件决策。协议和命令说明见 [PROTOCOL.md](docs/PROTOCOL.md) 和 [GazeDrop Skill](skills/gazedrop/SKILL.md)。
- v0.1.0 的旧版头显录屏和比赛素材保留在[历史 Release](https://github.com/Boulea7/gazedrop-xr/releases/tag/v0.1.0)。

本项目采用 [MIT License](LICENSE)。运行 `gazedropd --licenses` 或 `gazedrop licenses` 可查看随桌面程序分发的许可。网页构建也包含 [前端依赖许可](web/public/third-party-LICENSE.txt) 和 [Lucide 图标许可](web/public/lucide-LICENSE.txt)。
