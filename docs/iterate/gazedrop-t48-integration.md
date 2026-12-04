# T48 六区合流全量门禁与集成验证记录（GazeDrop XR 第 2 轮 · F 牵头）

- 日期：2026-12-04（本机时区）；认证快照截止 20:52。
- 集成分支：`claude/gd-xr-iterate`（专用集成 worktree），基线 `b716a64`（工作流创建 worktree 时 `ux/consent-first-sharing` 分支头，已包含 `b716a64`「Retain verified file delivery after receipt access ends」；待办文档基线 `2693df6` 已被该前进提交覆盖，按任务要求以现状为准）。
- 认证 head：`efefa00`（T48 刷新合并提交）。本记录与根 `.gitignore` 接缝修改在其后的 T48 归档提交中；二者只新增/修改文档与忽略规则，不影响任何构建与测试结果。
- 本轮约束：所有提交仅留本地，不推送、不加远程、不建标签、不运行 adb、不安装设备；不做 E 区任务（T05 改名待用户定名 U1；T09/T11/T46 属 E 波次）。

## 1. 合流拓扑与任务覆盖

五个分区分支全部合入集成分支，合并过程 **0 冲突**（各分区文件范围按待办第三节互不重叠；各分区契约文件分别落在 `docs/iterate/contracts/`，文件名不重叠）。

| 分区 | 合入时分支头 | 纳入的任务（提交主题编号） | T48 合并提交 |
|---|---|---|---|
| A（Android UI/空间/资源） | `0a22e61` | T06、T15、T20、T23、T24、T27、T28、T33（第 1 批）；T18、T16、T47、T30（T48 执行期间第 2 轮落地，已纳入认证 head） | `f5e02b9`、`efefa00` |
| B（Android 传输核心/状态/密码） | `36f1de5` | T03、T14、T22、T37、T40 | `c321e4a` |
| C（Go 守护进程/协议/MCP） | `53b2fff` | T01、T02、T04、T41、T42 | `29c5f15` |
| D（Web 伴侣） | `a7d02ce` | T07、T17、T19、T25、T39 | `22a8103` |
| F（发布工程/签名/打包/CI/脚本/验收编排） | `2046dd6` | T08、T10、T12（清单+模板+采样器）、T44（阻塞交接契约提交）、T45 | `2904156` |
| E（品牌改名/文档/素材/隐私） | 无分支提交 | 本轮工作流不做；T05 依赖 U1 定名，T09/T11/T46 不在本轮 | — |

认证 head 相对基线共含 32 个任务编号提交（去重编号：T01、T02、T03、T04、T06、T07、T08、T10、T12、T14、T15、T16、T17、T18、T19、T20、T22、T23、T24、T25、T27、T28、T30、T33、T37、T39、T40、T41、T42、T44、T45、T47）。全部 P0 代码门禁（T01–T04、T06–T08、T10）均在合并 head 上有对应实现与测试。

## 2. 接缝与契约处理

1. **F-T08 契约请求的 `.gitignore` 加固已在集成环节落地**：根 `.gitignore` 的 Secrets 段新增 `keystore.properties` 模式（不带斜杠，同时匹配 `android/keystore.properties` 与根目录同名文件；不影响 `keystore.properties.example`）。这是 F-T08 交接中明确留给 T48 集成的唯一枚举外改动；未生成、未引用任何真实 keystore 或密码。
2. **命名接缝按 A-T06 契约选项 2 保持三端同构**：`android/vibelab.yaml` 商店字段为全名 `GazeDrop XR`；Web `app.webmanifest` 为 `name: "GazeDrop XR"` + `short_name: "GazeDrop"`（D-T07）；Android 默认与简中 `strings.xml` 的 `app_name` 均为短名 `GazeDrop`，Manifest `android:label="@string/app_name"`，由 A 区 `AppNameContractTest` 锁定。最终定名与跨层机械改名归 T05/U1，本轮不自行改名、不改 JSON 键/HTTP 路径/proto 字段编号。
3. **跨层语义接缝由合并后全量测试与编译验证**：T02（Go 收据查询与配对 TTL 解耦、24h 保留、HMAC 不变）与 T03（Android 会话过期保留已决回执）测试同 head 全绿；T04 的 beam/file 收敛、环回控制面 token、CORS 白名单与 D 区 Web 既有「先 lock 再 multipart 带 session_id」调用形状一致（Web 契约测试通过）；T37 的取消句柄 `GazeDropController.cancelActiveTransfer()` 与 A 区 T20 卡内动作回调、以及认证 head 内 A 区既有 UI 编译链接通过（T38 卡内停止按钮在快照截止后才提交，见第 5 节）。
4. **留给 E 区的文档同步未越界修改**：C-T04 契约指出 `docs/PROTOCOL.md`、`skills/gazedrop/SKILL.md` 需同步 beam/file 新契约与 `--control-token` 说明，属 E 区文件范围；本轮 E 不做，保持现状并在本记录与 T44 准备清单中登记。

## 3. 聚合门禁结果（认证 head `efefa00`）

环境：JDK Temurin 21.0.13（`JAVA_HOME` 钉版）、Go 1.27.4、Node v26.13.1/npm 11.20.0、Python 3.13、Android SDK platform-35 与 build-tools 35.0.0；Gradle 一律 `--offline --max-workers=2`；Go 测试使用短 `TMPDIR`。Web `node_modules` 以符号链接复用主检出目录已安装依赖（五个合入分支均未改 `web/package.json`/lock，未重新安装）。

`scripts/run-all-checks.sh --keep-going`（T45 一键门禁，与 CI 同命令顺序）结果：**ALL CHECKS PASSED，退出码 0**（完成时间 2026-12-04T12:51:39Z）。

| 阶段 | 命令 | 结果 |
|---|---|---|
| 工具链 | `scripts/check-toolchain.sh` | OK：JDK21/Go≥1.26/Node≥20/Python≥3.9/Android SDK 35/build-tools 35/adb/web 依赖全部检出，0 失败 0 警告 |
| Python 脚本测试 | `python3 -m unittest discover -s scripts/tests` | **Ran 29 tests … OK**（含 T08 签名链、T10 打包契约、T12 文档守护、T45 工具链门禁测试；输出中的负例 FAIL/INVALID 为夹具预期输出） |
| 零泄漏审计 | `python3 scripts/zero-leak-audit.py` | **AUDIT CLEAN: 301 files scanned, 0 leaks found** |
| Go | `go vet ./...`；`go test -race -count=1 ./...` | vet 无输出；9 个包全部 `ok`（capsule/discovery/events/handshake/mcp/notify/scan/server/transfer）。另以 `-json` 计数：**239 个测试用例（含子测试，106 个顶层 Test 函数）通过、0 失败** |
| Web | `npm run typecheck`；`npm test`（vitest run）；`npm run build` | typecheck 通过；**Test Files 8 passed (8)，Tests 77 passed (77)**；生产构建成功（2165 模块，CSS 15.04 kB、JS 288.89 kB） |
| Android 签名状态 | `./gradlew releaseSigningStatus --no-daemon --offline --max-workers=2`（无真实 keystore 环境，debug 回退） | BUILD SUCCESSFUL，按 T08 设计报告 debug 回退配置 |
| Android 单测/lint/调试包 | `./gradlew testDebugUnitTest lintDebug assembleDebug --no-daemon --offline --max-workers=2` | **BUILD SUCCESSFUL**；JUnit XML 汇总 **36 个测试类 / 128 tests / 0 failures / 0 errors / 0 skipped**（基线 51；新增 A/B 区契约与回归测试，含 T16 `PairingSymbolTilesTest` 5、T47 `BrandMarkContractTest` 2、T30 `SavedExcerptListPresentationTest` 5、B 区 TrustStore/容量预算/回执保留/取消等）；`lintDebug` 成功并产出 HTML 报告；`app-debug.apk` 约 33 MB |

### CI 其余作业的本地同命令复跑（T48 额外证据）

- **图标像素作业**：`uv run --no-project scripts/test_icon.py`（脚本 PEP 723 钉 `Pillow==13.0.0`，与 CI 一致）→ **Ran 3 tests … OK**（PICO 三层 1024 图标/SDF 与 mipmap 合成逐字节一致、Android 前景安全圆、Web maskable 图标不透明与留白）。
- **Android 16KB/ABI 校验**：`zipalign -c -P 16 4 app-debug.apk` 通过；CI 同款 Python ELF 检查通过——1 个原生库，ABI 仅 `arm64-v8a`，所有 `PT_LOAD` 的 `p_align` ≥16384 且为 16384 整数倍。
- **android-release 作业全链（认证 head 重跑）**：在临时目录生成一次性 ephemeral keystore（主体 `CN=GazeDrop T48 CI Ephemeral, O=GazeDrop, C=US`，仅存于临时目录、未入库），经 `GAZEDROP_KEYSTORE_*` 环境变量驱动：`releaseSigningStatus` 退出 0 → `assembleRelease` BUILD SUCCESSFUL（`app-release.apk` 约 26 MB）→ `scripts/verify-release-signature.sh <apk> --require-non-debug` 退出 0，签名者为非 Android Debug 主体（脚本输出 `[release/other]`）→ release APK `zipalign -c -P 16` 通过。真实发行 keystore 仍由 U3 本人生成保管，本记录不包含任何密码或密钥材料。
- **Go 四目标交叉编译**：`CGO_ENABLED=0 go build` 对 `gazedropd` 与 `gazedrop` 分别构建 `darwin/arm64`、`linux/arm64`、`linux/amd64` 共 6 个二进制全部成功（CI 作业要求 4 个，全覆盖）。
- **审计作业入库卫生**：`git ls-files` 无 `*.pem/*.key/*.p12/*.jks/*.keystore/*.apk/*.mp4/*.mov`；无被跟踪的 `keystore.properties`（仅 `keystore.properties.example`）。

## 4. 关于「CI 全绿」的边界

按本轮硬性约束不推送、不操作远程，集成分支 `claude/gd-xr-iterate` 仅存在于本地，GitHub Actions 未在该 head 上触发。上文第 3 节已在本机用钉版工具链逐条复跑 `.github/workflows/ci.yml` 全部作业的命令（daemon、web、android、android-release、audit 与图标步骤），并由 T45 聚合门禁一次跑通。待 U10 授权推送/开 PR 或更新 PR #1 后，以 GitHub 实际 checks 为准；若远程环境与本机有差异，按 T45 脚本参数与本文命令复现。

## 5. 并发快照边界与下一次刷新建议

T48 执行期间，A/C 等分区第 2 轮代理仍在同一 worktree 群并行提交。认证 head `efefa00` 冻结于 20:52 前的分区已提交状态（A=`0a22e61`）。截止本记录写作时：

- A 分支已前进到 `91f1374`（T38 传输中卡内停止按钮，接线 B-T37 的 `cancelActiveTransfer()`），**未纳入** `efefa00` 认证结果；A 区第 2 轮仍在推进的 P1 还包括 T13、T21、T26、T29、T31、T32、T34、T35、T36 等（T49–T52 为 P2，本轮按规则跳过）。
- C 区 T43（胶囊 Bundle v2）尚未见提交；B、D、F 分支头与合入时一致。
- D 工作区有未跟踪的 `docs/iterate/contracts/D-T17.md`、`D-T25.md` 契约草稿（未提交，不影响合入）。

建议编排在各分区第 2 轮收尾后执行**最后一次 T48 刷新**：在集成 worktree 依次 `git merge --no-ff claude/gd-xr-{A,B,C,D,F}`（文件范围仍互不重叠），重跑 `GRADLE_ARGS='--offline --max-workers=2' bash scripts/run-all-checks.sh --keep-going`、`uv run --no-project scripts/test_icon.py` 与 release 链；热缓存下全量门禁约 1–2 分钟。最终 head 的确切计数用于 T44 PR 正文统一口径。若刷新后某分区新提交自身测试失败，按接缝规则回流该分区代理修复，不在集成侧改写其分区文件。

## 6. T44 与真机验收状态

- **T44 本轮仍为 skipped（阻塞于 U10 对外写授权）**：PR #1 标题/正文更新、数十条机器人评论线程的回复/解决均为 GitHub 对外写，且本轮约束禁止任何远程操作；F-T44 契约（提交 `2e69377`）已列授权后清单。本记录已备齐 T44 第 1 步所需的统一测试计数（Go 239 用例/106 顶层函数且 `-race` 全绿、Web 77、Android 128、Python 29、零泄漏 301 文件 0 命中），可直接写入 PR 正文；评论线程中涉及代码修复的项，多数已由 T01–T04 与各分区 P1 提交闭环，授权后按提交号逐条标注。
- **T12 真机战役仍为「文档/模板/采样器已交付，真机待验」**：`docs/iterate/gazedrop-device-acceptance.md` 的 AC-01～AC-18 清单与 `scripts/device-acceptance/sample-device.sh` 已随 T12 提交并由 Python 守护测试覆盖；本记录的 Android/Release/图标证据均为 JVM 单测、lint、构建与像素级验证，不能替代佩戴头显的端到端与 30 分钟稳定性验收。真机战役须由用户约机（U8）并用 U3 生成的正式签名包执行。

## 7. 一键复现

```sh
# 在集成 worktree（分支 claude/gd-xr-iterate）根目录
export JAVA_HOME="$HOME/.local/share/mise/installs/java/temurin-21"
export ANDROID_HOME="$HOME/Library/Android/sdk"
# 若 web/node_modules 缺失，从主检出目录建符号链接（不要重新安装）：
#   ln -s <主检出目录>/web/node_modules web/node_modules
GRADLE_ARGS='--offline --max-workers=2' GD_GO_TMPDIR=/tmp/gazedrop-go-test \
  bash scripts/run-all-checks.sh --keep-going
uv run --no-project scripts/test_icon.py
```

release 链复现按 CI `android-release` 作业：临时目录 `keytool` 生成一次性 keystore，导出 `GAZEDROP_KEYSTORE_PATH/PASSWORD/KEY_ALIAS/KEY_PASSWORD` 后在 `android/` 运行 `./gradlew releaseSigningStatus assembleRelease --no-daemon --offline --max-workers=2`，再执行 `scripts/verify-release-signature.sh app/build/outputs/apk/release/app-release.apk --require-non-debug`。

## 8. 最终刷新（第 2 次 T48 刷新，2026-12-04 21:02 全绿）

第 1 轮认证 head `efefa00`/归档 `3b92ecf` 冻结后，A/C 分区第 2 轮收尾提交落地；本次集成按本记录第 5 节建议执行最后一次刷新，并完成契约实现、截图与 PR 说明。

### 8.1 增量合流（仍 0 冲突）

- `5df3f06` `merge zone A`：纳入 A 头 `91f1374`（T38 传输中卡内停止按钮 + `UploadStopActionPolicyTest` 3 例，接线 B-T37 `cancelActiveTransfer()`），并带入已跟踪契约 `docs/iterate/contracts/A-T38.md`。
- `534e2a9` `merge zone C`：纳入 C 头 `5368eb8`（T43 Bundle v2 全部 Go/MCP/CLI/relay 实现与测试，27 文件约 4.8k 行），带入 `C-T43.md`。
- B/D/F 分支头（`36f1de5`/`a7d02ce`/`2046dd6`）在此前合并中已是 HEAD 祖先，`git merge --no-ff` 均报告 Already up to date；五个分区头现在全部是集成分支祖先（`merge-base --is-ancestor` 逐一验证）。
- D 区 `docs/iterate/contracts/D-T17.md`、`D-T25.md` 在 D worktree 未跟踪、未随合并进入，已由 `c3c6fb5` 归档到集成分支 `docs/iterate/contracts/`；至此 12 份分区契约齐全。

### 8.2 契约实现提交（一个契约一个提交）

| 提交 | 契约 | 落地 |
|---|---|---|
| `2513129` | C-T42 | Web/Android 拒绝原因默认改语言中性空串；Web fetch 契约测试 + Android `RejectReasonContractTest`（环回原始 Socket HTTP，2 例） |
| `5924b54` | C-T43 | Web `BundleRequest.tsx` Bundle v2 收件卡（manifest 摘要/脱敏 chips/文件/预览/四码/决定）、Bundle 类型与 pack/sessions/beam 客户端面、`bundleInbox.test.tsx` 3 例 |
| `822eab7` | A-T06 | `scripts/tests/test_cross_end_name_contract.py`（3 例）锁三端名称同构 |
| `ceeb0d2` | A-T16/D-T17 | `scripts/tests/test_cross_end_sigil_contract.py`（5 例）三端 16 符号 id/glyph/色/矢量与黄金向量守护 |
| `8601d45` | C-T04 | `gazedrop-up.sh` control-token 透传注释 + `test_c_t04_control_contract.py`（3 例） |
| `d85a9af` | F-T08 | `test_f_t08_keystore_ignore.py`（3 例）锁 `.gitignore` 规则与 `git check-ignore` 行为 |

C-T04 的 `docs/PROTOCOL.md`/`skills/gazedrop/SKILL.md` 同步、C-T43 契约中 E 区文档项、A-T06/T05 改名均属 E 区或待 U1，本轮未越界；C-T43 的 Android Bundle 收件（T49，P2）与 Web pack/beam 向导 UI 列为后续波次。

### 8.3 最终门禁计数（head 含上述契约提交；`run-all-checks.sh --keep-going` 退出 0，2026-12-04T13:02:15Z）

- Python 脚本测试：**Ran 43 tests … OK**（第 1 轮 29 + 本轮 14 个新契约用例）；零泄漏审计 **333 files scanned, 0 leaks**。
- Go：`go vet` 无输出；`go test -race -count=1 ./...` **10 个包全部 ok**（新增 `internal/contextbundle`）；`-json` 计数 **259 个测试/子测试用例、126 个顶层 Test 函数、0 失败**。
- Web：typecheck 通过；vitest **9 文件 / 81 用例全过**（第 1 轮 8 文件/77 + Bundle 3 + client 1）；`npm run build` 成功。
- Android：`releaseSigningStatus` BUILD SUCCESSFUL（debug 回退）；`testDebugUnitTest lintDebug assembleDebug` BUILD SUCCESSFUL，JUnit 汇总 **38 测试类 / 133 tests / 0 failures / 0 errors / 0 skipped**（第 1 轮认证口径 36 类/128 + T38 3 + C-T42 2）；`scripts/test_icon.py` **Ran 3 tests … OK**。
- 本轮新增提交不触及签名链、CI 工作流与 Go 生产代码；第 1 轮的 ephemeral keystore release 链、四目标交叉编译、16KB 对齐证据继续有效。

### 8.4 截图与 PR 说明

- 最新夹具截图 6 张在 `docs/iterate/shots/`（`01-send-home-zh-1280`、`02-inbox-zh-1280`、`03-inbox-en-1280`、`04-inbox-zh-390`、`05-pairing-symbols-zh-1280`、`06-symbol-pool-16-1280`），由无头 Chromium CDP 驱动真实 Vite/React 应用、API 与 WebSocket 桩为合成夹具生成，无真实账号数据；生成脚本在 `/tmp/gazedrop-shots/capture.mjs`（仓库外），临时符号池 harness 已删除。
- 中英双语 PR 说明：`docs/iterate/PR_DESCRIPTION.zh-en.md`，含做了什么、用户诉求映射、最终计数、截图清单、已知限制与真机待验、风险与复现命令；T44 授权后可直接作为 PR #1 正文底稿。
- 看板仓 `pico-space-pro-kit-claude/docs/iterate/` 的 T48 记录副本停留在第 1 轮提交 `298d798`；按本轮「只在 gazedrop integrate worktree 工作」的约束，第 8 节与 PR 说明的看板仓同步留给编排/用户环节。
