# GazeDrop XR

用 PICO Space Pro 和附近的电脑或另一台头显互传文件。发送方在自己的设备上选择文件，接收方核对配对码后决定是否保存。截图、文档和已有的 `.agctx.json` 上下文文件都可以通过系统文件选择器发送。

## 在头显上使用

1. 点击 **选择文件**，可以先预览所选照片。在附近设备列表中选择接收方，点击 **与此设备配对**。两台设备应连接到同一受信任的局域网，或通过已授权的调试隧道连接。
2. 在另一台设备的 GazeDrop 查看配对码。核对两边的符号和顺序后，在发送端点击 **配对码一致**。
3. 检查文件名、大小和接收方，点击带有接收设备名称的发送按钮。头显显示传输进度。
4. 接收方打开 **收件箱**，检查发送设备、文件名、大小和配对码，选择 **接受并保存** 或 **拒绝**。接受的普通文件保存在 `Downloads/GazeDrop`。使用系统文件管理器即可打开。
5. **传输记录**显示本次运行中已送达、已保存及已拒绝的文件。旧版对端仅返回送达回执时，最终保存状态未知。等待接收的文件应在关闭应用前处理。

默认语言为中文。顶部的 **English** 可切换语言，选择会保留。**空间视图**支持系统眼手和手柄点选，使用相同的收件箱和确认步骤。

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

只使用 USB 隧道时，先运行 `adb -s SERIAL forward --no-rebind tcp:24998 tcp:9498`，再在所选头显上打开 GazeDrop。以下命令在前台每 30 秒为同一台头显续约。保持终端运行，在 Mac 网页点选头显并核对双方的配对码。按 Ctrl-C 停止续约，USB 登记会在最后一次续约后 90 秒到期。

```bash
(
  set -e -o pipefail
  headset=http://127.0.0.1:24998/api/v1/self
  registry=http://127.0.0.1:9499/api/v1/peers/announce
  peer_id=$(curl -fsS --max-time 5 "$headset" | jq -er 'select(.device_kind == "pico-space-pro") | .peer_id | strings | select(length > 0)')
  while true; do
    card=$(curl -fsS --max-time 5 "$headset" | jq -ce --arg id "$peer_id" '
      select(.device_kind == "pico-space-pro" and .peer_id == $id) |
      {peer_id, display_name, device_kind, addresses: ["127.0.0.1"], port: 24998}')
    test -n "$card"
    curl -fsS --max-time 5 -H 'Content-Type: application/json' --data-binary "$card" "$registry" > /dev/null
    sleep 30
  done
)
```

调试包和发布包均支持同一受信任局域网的 mDNS 设备或回环隧道。客户端在连接前校验私有目标地址，传输期间固定该地址。传输协议 v1 使用 HTTP、临时 X25519 配对和 SHA-256 文件校验。需要链路加密时，请使用已加密的可信隧道。

在同一受信任局域网双向使用时，可把监听地址改为 `:9499` 并移除 `--no-mdns`。在两台设备打开 GazeDrop 后，从附近设备列表选择对方。Mac 上的网页仍由本机浏览器打开。

要在另一端口并行运行独立伴侣，请指定固定的 `--peer-id`，并为 `--downloads-dir`、`--inbox-dir` 和 `--staging-dir` 选择独立目录。在头显建立对应调试转发后，打开 `gazedrop://beam?peer=PEER_ID&host=127.0.0.1&port=PORT`，其中 `PEER_ID` 来自该伴侣的 `/api/v1/self`。点击配对、核对符号后可选择 **记住本机连接**。下次从启动器打开时，这台电脑会出现在设备列表中，发送前仍要重新配对。**忘记本机连接**可移除记录。

## English

GazeDrop shares files between a PICO Space Pro and another headset or computer. Start the desktop companion and the headset app, select the receiving device and pair. Compare the pairing code on both displays, choose your file, and send. The receiver reviews the request in **Inbox**, then accepts or declines. Accepted files appear in **Downloads/GazeDrop**.

**Transfers** distinguishes delivery from the recipient’s decision. Receipt polling requires a compatible receiver and a live pairing session. The current app shows transfers from the current run. The desktop command-line tools can also prepare context files for manual sharing.

## 开发入口

- Android 客户端使用 PICO Spatial Compose。运行 `./gradlew testDebugUnitTest lintDebug assembleDebug` 验证编译、测试与 APK。
- 桌面伴侣位于 `web`，使用 React。守护进程和 CLI 位于 `daemon`，提供 mDNS、握手、传输和收件决策。协议和命令说明见 [PROTOCOL.md](docs/PROTOCOL.md) 和 [GazeDrop Skill](skills/gazedrop/SKILL.md)。
- v0.1.0 的旧版头显录屏和比赛素材保留在[历史 Release](https://github.com/Boulea7/gazedrop-xr/releases/tag/v0.1.0)。

本项目采用 [MIT License](LICENSE)。
