# GazeDrop XR 最终签名包同版真机端到端与 30 分钟稳定性验收（T12）

> canonical 目标路径（看板仓 pico-space-pro-kit-claude）：`docs/iterate/gazedrop-device-acceptance.md`。
> 分区 F 按本轮约束只在 GazeDrop worktree `_wt/gazedrop/F` 内提交，正文先落在本仓 `docs/iterate/gazedrop-device-acceptance.md`，由集成/编排环节复制到看板仓同名路径（见 `docs/iterate/contracts/F-T12.md`）。
> 状态：**清单与记录模板已由分区 F 第一轮交付（真机待验）；真机战役待 U8 约机（2026-12-04 至 12-18 的周五至周日可选），所有「结果」列在佩戴头显前保持空白，不得预填。**
> 牵头：F（验收编排、记录归档、门禁复跑）；缺陷按分区回流 A（Android UI/空间）、B（传输/状态/密码）、C（Go 守护进程/协议）、D（Web）、E（品牌/素材/隐私文案）。

## 1. 验收目标与通过判据

在与商店候选**同一版本、同一提交**的正式签名包上，完成「发现 → 配对 → 四符号 → 发送 → 保存/拒绝 → 回执 → 系统分享 → 眼动选择 → 冷启恢复」全链路留证，并连续运行 30 分钟无崩溃、无 ANR、无卡死、无数据丢失。赛规截止 2026-12-19 09:00，商店审核约 7 个工作日，本战役须在 T08 正式签名包与 T10 macOS 伴侣就绪后尽快执行。

总判据：

1. 下表 AC-01～AC-16 全部为「通过」或「不适用（注明原因）」；任何「失败」必须有缺陷单与修复提交，修复后重跑受影响项并记录新证据。
2. 30 分钟采样中 `crash-buffer` 与 logcat 无 `FATAL EXCEPTION` / `ANR in dev.gazedrop.xr`；CSV 中 PID 不发生非预期变化（崩溃重启会换 PID）；内存无持续单调上涨至系统杀进程；句柄数无持续泄漏式增长。
3. 所有传输的落盘文件 SHA-256 与发送方一致；中文文件名、含空格文件名至少各一例。
4. 证据脱敏后归档到仓外 QA 目录（见第 6 节），并在本文件第 7 节登记清单与 SHA。

## 2. 前置与版本记录（开跑前填写）

| 项 | 记录 |
|---|---|
| 验收日期/时段 |  |
| 验收人 |  |
| 头显型号 / PICO OS 版本 / 序列号（脱敏登记，勿写入本仓） | 型号：　OS：　序列号尾 4 位： |
| 第二台头显（双头显互传可选项） | 有 / 无；型号： |
| Mac 型号 / macOS 版本 / 芯片 |  |
| 网络形态 | 同一可信局域网 Wi-Fi / USB 调试隧道 / 已授权加密隧道（注明） |
| GazeDrop 提交 SHA（F 集成分支合并后 head） |  |
| Android `versionCode` / `versionName` |  |
| 发布 APK 路径 | `android/app/build/outputs/apk/release/app-release.apk` |
| APK 签名证书主体 / SHA-256（`scripts/verify-release-signature.sh ... --require-non-debug`） | 主体：　证书 SHA-256： |
| 签名 keystore 由 U3 生成保管 | 是 / 否（否，则 AC-01 不得标记为商店候选验收） |
| macOS 伴侣包 | `gazedrop-macos-<version>-universal.tar.gz`，外层 SHA-256： |
| Mac 伴侣启动方式 | T10 `install.sh --launchd` / `gazedrop-up.sh` / `.app` |
| 对照基线（可选） | 旧基线 PR #1 head `2693df6` 记录仅作回归对照 |

开跑前命令留痕（在 F/集成分支 worktree，按任务提示的离线环境）：

```sh
export JAVA_HOME=$HOME/.local/share/mise/installs/java/temurin-21 ANDROID_HOME=$HOME/Library/Android/sdk
(cd android && ./gradlew testDebugUnitTest lintDebug assembleRelease --offline --max-workers=2)
./scripts/verify-release-signature.sh android/app/build/outputs/apk/release/app-release.apk --require-non-debug
(cd daemon && go vet ./... && go test -race -count=1 ./...)
(cd web && npm run typecheck && npm test && npm run build)
./scripts/zero-leak-audit.py
```

## 3. 逐项验收清单

证据编号规则：`EV-<AC号>-<序号>`，例如 `EV-05-1` 为 AC-05 的第一张截图/日志；所有证据放入仓外 QA 目录 `gazedrop-t12-<日期>/`，子目录 `screenshots/`、`logs/`、`samples/`、`files/`。

| 编号 | 场景与操作 | 预期结果 | 结果 | 证据编号/路径 | 缺陷号 |
|---|---|---|---|---|---|
| AC-01 | 安装 T08 正式签名 release APK（`adb install -r`），从启动器打开 | 安装成功；启动器图标为收件槽标；首屏无黑屏/崩溃；`apksigner` 证书为 U3 正式主体而非 Android Debug |  |  |  |
| AC-02 | 首次进入眼动/空间相关功能，触发眼动权限申请；拒绝后再进入 | 仅申请 Manifest 已声明的眼动运行时权限 `com.picovr.permission.EYE_TRACKING`；拒绝后有按名称选择兜底，不崩溃、不反复弹权限 |  |  |  |
| AC-03 | 头显与 Mac 同网（或 USB 隧道），打开设备列表，观察扫描态 | 能发现 Mac 伴侣（mDNS 或隧道登记）；扫描中刷新按钮旋转/禁用（T28 合并后）；离线但已记住的设备仍渲染行（T15）；无设备时 EmptyPane |  |  |  |
| AC-04 | 选择 Mac → 配对 → 两端核对四符号（形状+顺序）→ 点「配对码一致」 | 两端符号逐码一致（T16/T17 矢量化后跨端同池）；确认后进入可发送态；错误确认路径有提示 |  |  |  |
| AC-05 | 头显 → Mac 发送普通照片（含中文文件名、含空格文件名各一）与约 15 MB 文件 | 进度条按真实字节推进，PREPARING/VERIFYING 有阶段反馈；完成后发送端显示已送达；Mac 收件箱出现待决项，文件名/大小/符号一致 |  |  |  |
| AC-06 | Mac 网页/CLI 点「接受并保存」 | 文件落 `~/Downloads/GazeDrop`（或 T10 状态目录 downloads）；SHA-256 与头显源文件一致；可在 Finder/相册打开；头显回执变为已保存 |  |  |  |
| AC-07 | 另一文件在 Mac 点「拒绝」（可填原因） | Mac 不落盘；头显显示已拒绝；拒绝态用图标+文案而非满灰条（T18/T19） |  |  |  |
| AC-08 | Mac → 头显反向发送文件与文字摘录 | 头显收件箱出现请求；接受后经 MediaStore IS_PENDING 发布，系统文件管理器/相册可见；文字摘录以 UTF-8 文本保存，疑似密钥在预览中遮盖 |  |  |  |
| AC-09 | 系统相册/文件管理器长按分享 → GazeDrop；再测多选（T21 合并后）与非文件分享/无效分享（T22 合并后） | 单文件进入发送页并可预览图片；多选队列进入发送流程；无效分享不清空已选文件/对端/配对草稿，仅提示 |  |  |  |
| AC-10 | 头显「分享摘录」发送 ≤4 KiB 中文/英文文字 | 接收方看到全文与脱敏预览；接受后可在「已存摘录」重读、复制；重开应用仍可查看（B 区持久化口径） |  |  |  |
| AC-11 | 慢决策回执：发送后等待超过配对 TTL（约 15 分钟边界，按 T02/T03 合并后的实际语义）再在接收方决定；并测接收方关闭回执页/重启 Mac 伴侣 | 按 T02/T03 契约：决定与回执独立于配对 TTL、24h 保留期内 HMAC 匹配可查；Mac 侧 24h 重启恢复在途/待决（b716a64 已含 outgoing receipt 保留）；头显侧会话过期不连带删除已决回执 |  |  |  |
| AC-12 | 空间选设备：系统眼动校准 → 标记 Mac 位置（A 键）→ 核对注视位置 → 注视光点 dwell 选中 → A 键；再测「按名称选择」兜底 | 标记为带光环/标签/落点的空间标记（T32）；140ms 稳定 dwell 有环形进度（T13）；眼动不可用/未授权/标记过近时名称兜底路径不回归 |  |  |  |
| AC-13 | 冷启恢复：传输中/待决时强杀头显应用并重新打开；Mac 伴侣重启（T10 包） | 头显侧按 B 区恢复语义处理（待决摘录/草稿不丢或有明确提示）；Mac 侧 24h 内待收文件与决定记录恢复；已保存文件不受影响 |  |  |  |
| AC-14 | 最小化/后台：有等待文件时观察通知与前台服务（T35 合并后） | 出现「有文件等待」最小通知，不含文件名，可关闭；通知权限按需申请；后台期间接收不中断（或按实现明确限制并记录） |  |  |  |
| AC-15 | 传输中点停止/取消（T37/T38/T39 合并后） | 上传立即终止、连接关闭、无 Job/作用域泄漏；卡态回到可重试；Web XHR abort 无未处理 rejection |  |  |  |
| AC-16 | 30 分钟连续稳定性（协议见第 4 节） | 无崩溃/ANR/卡死/数据丢失；采样曲线无异常；结束后全链路仍可再发一单 |  |  |  |
| AC-17 | 双头显互传（可选，需第二台设备） | 两台头显互相发现、配对、四符号、收发照片/摘录成功；空间互见接收槽（B5.1 形态） | 不适用 / 通过 |  |  |
| AC-18 | 音频/触感反馈（T34 合并后） | 配对成功/送达/同意请求有方位轻柔音效与轻震；静音开关生效；不外放语音、不占麦克风 |  |  |  |

## 4. 30 分钟稳定性协议（AC-16）

1. 开跑前：`adb devices -l` 确认设备；启动采样（第二终端同时抓 logcat）：
   ```sh
   SERIAL=<设备序列号，勿写入本仓>
   mkdir -p ~/qa/gazedrop-t12-<日期>/samples
   ./scripts/device-acceptance/sample-device.sh "$SERIAL" ~/qa/gazedrop-t12-<日期>/samples 10 1800
   adb -s "$SERIAL" logcat -v threadtime > ~/qa/gazedrop-t12-<日期>/logs/logcat-30min.txt
   ```
2. 期间按约每 2 分钟一个循环操作，覆盖：头显→Mac 小文件发送与接受/拒绝交替（≥8 单）、Mac→头显 ≥3 单、文字摘录 ≥2 单、设备列表刷新与切换 Tab、打开收件箱/已存摘录、空间注视选择 ≥5 次、一次系统分享入口、一次应用切后台再回前台。
3. 每 5 分钟在记录表手写一次主观流畅度（1–5）与任何卡顿/发热/掉帧观察。
4. 结束后：停止采样与 logcat；导出 `samples/samples-*.csv`、`gfxinfo-start/end`、`crash-buffer`、`exit-info`；统计：
   - 崩溃/ANR 次数（必须 0）；
   - PID 变化次数（必须 0，除非记录了主动重启）；
   - `total_pss_kb` 首/末/峰值与斜率；`fd_count` 首/末/峰值；
   - gfxinfo 中 janky frames 比例与 50/90/99 百分位帧时（PICO 6 空间合成口径，仅作趋势证据）。
5. 若出现内存/句柄持续增长或卡顿，保留完整日志与采样，按缺陷回流并在修复后重跑完整 30 分钟（不得只补跑失败片段）。

## 5. 缺陷回流记录模板

| 缺陷号 | 发现 AC | 分区 | 严重度（阻断/重要/一般） | 现象与复现步骤 | 证据路径 | 修复提交 | 重跑 AC 与结果 |
|---|---|---|---|---|---|---|---|
| GD-<日期>-01 |  | A/B/C/D/F |  |  |  |  |  |

跨区接口问题先在 `docs/iterate/contracts/` 写 `F-<任务号>.md` 或对应分区契约，再由集成分支按第三节接缝规则合并；F 不直接改 A–E 范围内文件。

## 6. 证据归档与脱敏

- 证据目录在仓外 QA 根（本机 Downloads 下既有 QA 证据目录或 `~/qa/gazedrop-t12-<日期>/`），不提交进公开仓库；本仓只登记相对清单与 SHA-256。
- 脱敏：截图/日志中的设备序列号、局域网/公网 IP、主机名、真实姓名/组织名、账号、Token、Cookie、密钥一律遮挡或删除；飞书等第三方内容不得进入证据。
- 每个证据文件计算 SHA-256 并写入 `MANIFEST.txt`；截图保留原始分辨率，关键步骤可附 10–30 秒录屏（同样脱敏）。
- 最终商店素材（T11）所需真头显画面从本战役证据中选取，按 E 区规格重制。

## 7. 证据清单与结论（战役结束填写）

| 证据编号 | 文件（仓外相对路径） | 类型 | SHA-256 | 对应 AC |
|---|---|---|---|---|
|  |  | 截图/日志/采样/录屏/落盘文件 |  |  |

验收结论：通过 / 有条件通过（列遗留项与期限）/ 不通过（列阻断缺陷）。

验收人签字：　　　　　日期：　　　　　F 集成负责人复核：

## 8. 本轮（分区 F 第一轮）已完成的非真机部分

- 本清单与记录模板（本文件）、采样脚本 `scripts/device-acceptance/sample-device.sh` 与契约测试 `scripts/tests/test_device_acceptance_doc.py`。
- T08 正式签名链（Gradle 开关 + example + CI release 作业 + 校验脚本），真机安装与正式证书核验待 U3 keystore 与本战役 AC-01。
- T10 macOS 伴侣打包与 `verify-package.sh` 自动化 Mac 侧证据（`PACKAGING VERIFY OK`），审核员复现文档 `docs/iterate/gazedrop-review-notes.md`。
- T12 本身的真机执行、30 分钟采样与签字结论必须由用户约机后完成（U8），代理不运行 adb、不安装到设备。
