# PR 说明 / Pull Request Description

> 建议标题 / Suggested title:
> `feat(xr): integrate six-zone iteration — receipt semantics, Bundle v2, cross-end contracts and full offline gate`
>
> 本文件是集成分支 `claude/gd-xr-iterate`（本地分支，未推送）的中英双语 PR 说明草稿，供用户授权 U10 后更新 PR #1 使用。所有提交均在本地，不含 Co-Authored-By 或其他尾注。
> This is the bilingual PR body draft for the local integration branch `claude/gd-xr-iterate` (not pushed). It is ready for the user to apply to PR #1 after granting external-write authorization (U10). All commits are local and carry no co-author trailers.

---

## 中文

### 1. 这次集成是什么

GazeDrop XR 第二轮按 A–F 六个分区并行开发（Android UI/空间、Android 传输核心、Go 守护进程/协议/MCP、Web 伴侣、品牌/文档 E 区本轮不做、发布工程/签名/CI/验收编排）。本集成代理在专用 worktree 中把五个分区分支依次合入 `claude/gd-xr-iterate`，解决接缝契约，跑通与 CI 同命令的全量离线门禁，并补齐契约要求的集成分支实现与最新夹具截图。

合流分两轮，合并过程 **0 冲突**（各分区文件范围按看板第三节互不重叠，契约文件名也不重叠）：

- 第一轮（T48 门禁记录提交 `3b92ecf` 及其合并提交）：A 区首批 `f5e02b9`、B `c321e4a`、C `29c5f15`、D `22a8103`、F `2904156`，以及 A 区第 2 轮刷新 `efefa00`（T16/T30/T47）。
- 本轮最终刷新：`merge zone A`（`5df3f06`）纳入 A 区 T38（`91f1374`，传输中卡内停止按钮，接线 B 区 T37 取消句柄）；`merge zone C`（`534e2a9`）纳入 C 区 T43（`5368eb8`，Agent 上下文 Bundle v2，约 4.8k 行新增，含 `internal/contextbundle` 包、L3 PII 脱敏、MCP/CLI/relay 接线）。B/D/F 分支头在此前合并中已全部为 HEAD 祖先，重复合并报告 Already up to date。
- 补齐 D 区未跟踪的契约文档 `D-T17.md`、`D-T25.md`（提交 `c3c6fb5`）。

基线为 `ux/consent-first-sharing` 分支头 `b716a64`（已包含待办文档基线 `2693df6` 之后的「Retain verified file delivery after receipt access ends」），按任务要求以现状为准。

### 2. 契约在集成分支上的实现（一个契约一个提交）

| 提交 | 契约 | 内容 |
|---|---|---|
| `2513129` | C-T42 | Web `rejectInbox` 与 Android `rejectInboxItem` 的默认拒绝原因从硬编码英文（`Rejected in WebSpatial UI` / `Rejected on Space Pro HUD`）改为语言中性空串 `""`，调用方可传本地化原因；新增 Web fetch 契约测试与 Android JVM 环回 HTTP 契约测试 `RejectReasonContractTest`（2 例，原始 Socket HTTP 服务，无新依赖）。 |
| `5924b54` | C-T43 | Web 收件箱新增 `kind=context_bundle` 卡片 `BundleRequest.tsx`：渲染 Bundle v2 manifest（会话标题、runtime/仓库/分支、消息数、L1/L3 脱敏计数 chips、接收端二次脱敏标记、摘要/意图可展开预览、改动/打开文件清单、rules version）、同一套四符号矢量瓦片与既有 approve/save、reject 决定边界；新增 Bundle/SessionRef 类型与 `listAgentSessions/packContextBundle/beamContextBundle` 客户端面；新增 `bundleInbox.test.tsx`（3 例：中文渲染与决定、英文本地化与确认、manifest 缺失兜底）。 |
| `822eab7` | A-T06 | 新增 `scripts/tests/test_cross_end_name_contract.py`，锁定 A-T06 选项 2 的三端同构：两语言 `app_name=GazeDrop`、Manifest `@string/app_name`、`vibelab.yaml` 与 PWA `name=GazeDrop XR`、PWA `short_name=GazeDrop`。T05 跨层改名仍等用户定名（U1），本守护是未来改名组的漂移检测器。 |
| `ceeb0d2` | A-T16 / D-T17 | 新增 `scripts/tests/test_cross_end_sigil_contract.py`，静态比对 Go `SigilPalette/SigilNames`、Web `PAIRING_SYMBOLS`、Android `PairingSymbolTiles` 注册表与 16 个 `gd_sigil_*.xml` 矢量：16 个 id/glyph/顺序/稳定色完全一致，每个 drawable 使用契约色，附录 A 黄金向量 `◆ ⌘ △ ⬡`（solid_diamond/command/triangle/hex）三端稳定。 |
| `8601d45` | C-T04 | 验证并文档化环回控制面 token 接缝：`gazedrop-up.sh` 本就转发 `"$@"` 并继承 `GAZEDROP_CONTROL_TOKEN`，补充使用注释；新增 `test_c_t04_control_contract.py` 钉住 daemon flag/env 接线、`requireLocalControl` 常量时间 401、health 探针不鉴权、CORS 允许 `X-GazeDrop-Control-Token`、启动脚本透传且不写默认密钥。`docs/PROTOCOL.md` 与 `skills/gazedrop/SKILL.md` 的文档同步属 E 区范围，本轮不越界。 |
| `d85a9af` | F-T08 | 为第一轮已落地的根 `.gitignore` `keystore.properties` 规则补回归测试 `test_f_t08_keystore_ignore.py`：模式存在、`git check-ignore` 同时覆盖 `android/keystore.properties` 与根副本但不忽略 `.example`、无真实 `keystore.properties` 被跟踪。不生成、不引用任何真实 keystore 或密码。 |

F-T10（macOS 打包与复现文档）、F-T12（真机验收清单与采样器）的仓内交付已随 F 分区合并，文档副本此前已归档到看板仓 `pico-space-pro-kit-claude/docs/iterate/`（看板仓提交 `298d798`）；F-T44（PR #1 评论处置与正文更新）全部是 GitHub 对外写，按约束本轮 skipped，授权清单见 `docs/iterate/contracts/F-T44.md` 与 `docs/iterate/gazedrop-t48-integration.md` 第 6 节。

### 3. 对应的用户诉求

- 对标 AirDrop/NameDrop 的可靠互传：T01 修复 senderLabel 截断非幂等导致的确定性失败；T02/T03 把接收决定/回执持久化与配对 TTL 解耦（24h 保留、HMAC 不变），慢决策可复查；T40 锁定入站暂存 64 条/2GiB 预算与 507 治理；T14 持久 TrustStore + TOFU 钉扎与篡改检测；T22 无效分享保留草稿；T37/T38/T39 三端取消（Android Job+OkHttp 中止并回到可重试、Web AbortSignal XHR）。
- 配对可核对、高区分度：T16/T17 三端同一 16 符号矢量池 + 形状/颜色双编码；T15 设备行菜单与离线记住设备；T27 命中区与间距；T28 刷新跟随扫描态；T24/T25 双端设计令牌与 WCAG AA、1024 单位进制统一；T18/T19 等待/拒绝/未知状态语义；T20 卡内重试/查询；T23 窄窗英文不折行；T30 摘录列表行与圆形计数 badge；T33 锚点 UUID 回收修复空间流程锁死；T47 页眉收件槽品牌标。
- Agent 上下文交接：T43 交付 Bundle v2（真实最近会话消息、git 状态/diff、打开文件、12 条 L1 密钥正则 + L3 PII 脱敏、接收端二次脱敏、同意后落盘/staged dispatch、MCP 六工具与 CLI `sessions/pack/beam-context`、peer-relay 白名单）；本集成补齐 Web 收件卡。
- 安全与发布：T04 环回控制 token、CORS 收紧、beam/file 拒绝任意 `file_path` 且先锁后传；T41 握手限流与默认设备名脱敏；T42 通知中英本地化与最小信息；T08 release 签名链（keystore.properties/环境变量 + debug 回退 + CI android-release 作业）；T10 universal2 macOS 伴侣打包与隔离验收；T45 钉版工具链与一键门禁；T12 AC-01～AC-18 真机战役清单与 30 分钟采样器。

本轮集成分支相对基线共含 35 个任务编号提交（去重编号 35 个，含 T44 阻塞记录与 T48 集成记录），覆盖 A 区 13 项、B 区 5 项、C 区 6 项、D 区 5 项、F 区 5 项（T08/T10/T12/T45 及 T44 交接）。A 区剩余 9 个 P1（T13、T21、T26、T29、T31、T32、T34、T35、T36）与 P2（T49–T52）、E 区（T05 改名待 U1 定名、T09 隐私政策、T11 商店素材、T46 品牌源）、C 区 T53 载荷加密（P2，待裁决）不在本轮集成范围。

### 4. 测试结果（集成分支最终 head，本机钉版工具链）

环境：JDK Temurin 21（`JAVA_HOME` 钉版）、Go 1.27、Node v26/npm 11、Python 3.13、Android SDK platform-35/build-tools 35；Gradle 一律 `--offline --max-workers=2`；Go 测试使用短 `TMPDIR`；Web `node_modules` 以符号链接复用主检出目录依赖，未重新安装。

| 阶段 | 命令 | 结果 |
|---|---|---|
| 工具链 | `scripts/check-toolchain.sh` | OK（JDK21/Go/Node/Python/Android SDK/adb/web 依赖） |
| Python 脚本 | `python3 -m unittest discover -s scripts/tests` | **Ran 43 tests … OK**（含本轮新增 14 个跨端契约用例） |
| 零泄漏审计 | `python3 scripts/zero-leak-audit.py` | **AUDIT CLEAN: 333 files scanned, 0 leaks found** |
| Go | `go vet ./...`；`go test -race -count=1 ./...` | vet 无输出；**10 个包全部 ok**（含新增 `internal/contextbundle`）；`-json` 计数 **259 个测试/子测试用例、126 个顶层 Test 函数、0 失败** |
| Web | `npm run typecheck`；`npm test`；`npm run build` | typecheck 通过；**Test Files 9 passed (9)，Tests 81 passed (81)**；生产构建成功 |
| Android 签名状态 | `./gradlew releaseSigningStatus --offline --max-workers=2` | BUILD SUCCESSFUL（无真实 keystore 时按 T08 设计回退 debug） |
| Android 单测/lint/调试包 | `./gradlew testDebugUnitTest lintDebug assembleDebug --offline --max-workers=2` | **BUILD SUCCESSFUL**；JUnit 汇总 **38 个测试类 / 133 tests / 0 failures / 0 errors / 0 skipped**（含 T38 `UploadStopActionPolicyTest` 3 例与本轮 `RejectReasonContractTest` 2 例）；lintDebug 通过；`app-debug.apk` 产出并通过 16KB 对齐校验 |
| 图标像素 | `uv run --no-project scripts/test_icon.py` | 见下方「截图与附加证据」更新 |

聚合门禁：`GRADLE_ARGS='--offline --max-workers=2' GD_GO_TMPDIR=/tmp/gazedrop-go-test bash scripts/run-all-checks.sh --keep-going` 退出码 0、**ALL CHECKS PASSED**（最终 head 复跑）。第一轮认证 head `efefa00` 的完整证据（含 ephemeral keystore 的 release 链、四目标 Go 交叉编译、zipalign/ELF 16KB 校验）记录在 `docs/iterate/gazedrop-t48-integration.md`；本轮新增提交不触及签名/CI/Go 生产代码，Android release 链结论不变。

### 5. 截图清单（`docs/iterate/shots/`，均为测试夹具渲染）

截图由无头 Chromium（Ego Lite，专用临时 profile、`--headless=new --use-mock-keychain`）经 CDP 驱动真实 Vite/React 应用生成：`fetch`/WebSocket 在页面脚本前被桩替换为合成夹具数据（虚构设备名、合成仓库与会话、公开测试照片文件名），**不含任何真实账号、消息、IP、序列号或凭据**。

| 文件 | 画面 |
|---|---|
| `01-send-home-zh-1280.png` | 中文发送页：品牌标、三 Tab 与收件计数、本机状态、附近设备列表（Mac/头显图标与配对按钮） |
| `02-inbox-zh-1280.png` | 中文收件箱全页：新增 Context Bundle v2 卡片（摘要/意图/文件/脱敏 chips/黄金四码瓦片/保存 Bundle）、文件卡（21.3 MB、SHA 已核对、等待保存进度）、文字摘录卡（折叠正文与「展开全文」） |
| `03-inbox-en-1280.png` | 同一收件箱英文本地化（Save bundle/Decline、Secret/PII hits 等） |
| `04-inbox-zh-390.png` | 390px 窄栏（deviceScaleFactor 2）：无横向溢出，chips/文件路径/按钮正常换行 |
| `05-pairing-symbols-zh-1280.png` | 配对弹窗黄金四码 `◆ ⌘ △ ⬡` 的真实矢量瓦片与契约颜色 |
| `06-symbol-pool-16-1280.png` | 用真实 `PairingSymbols` 组件渲染的 16 符号池（id、字形、中文朗读名、hex 色值） |

Android 侧仓库无 Robolectric 依赖，UI 策略一律走纯 JVM 契约/策略测试与资源编译；本轮未生成 Android 离屏截图，头显 Spatial Compose 下 28–32dp 瓦片可辨度、停止按钮实际 socket 中止与所有佩戴交互并入 T12 真机战役。

### 6. 已知限制与真机/用户待办

- **真机验收（T12，需 U8 约机 + U3 正式 keystore）**：AC-01～AC-18 端到端、四符号同次会话逐码比对、眼动/空间标记、系统分享、冷启恢复、通知、取消、30 分钟采样稳定性与双头显可选互传，均只能由用户佩戴头显执行；本 PR 的 Android 证据为 JVM 单测、lint、构建与像素级校验。
- **品牌改名 T05（E 区 Wave 0）**：等待 U1 拍板定名后单独成组执行；本轮未改名、未改 JSON 键/HTTP 路径/proto 字段编号。T09 隐私政策、T11 商店素材、T46 图标小尺寸源与 README 重拍同属 E 区，未做。
- **PR #1 收尾 T44**：标题/正文更新、数十条机器人评论线程回复/解决、推送与远程 CI 均为对外写，需 U10 明确授权；本分支仅存本地，未推送、未加远程、未建标签。授权后按 `F-T44` 契约清单与本文件统一计数执行。
- **签名与发布**：真实发行 keystore 由 U3 生成并保管（`android/keystore.properties` 不入库，已有 `.example` 与忽略守护）；macOS 伴侣包未做 Apple 公证/签名，Gatekeeper 说明在 `packaging/macos/README.md`；公开下载发布属 U9。
- **Bundle v2 后续波次**：Android 端 `POST /api/v1/context-bundles` 收件路由与胶囊卡（T49，P2）未实现；Web 的 pack/beam 所有者向导 UI 未做（客户端方法与收件卡已就绪，所有者路径由 CLI/MCP 覆盖）；第 3 档原生会话导入、workspace-map、detach dispatch 未做；T53 数据面加密为 P2，待用户裁决威胁模型。
- **A 区 9 个 P1 体验任务**（凝视配对 T13、多选分享 T21、玻璃材质 T26、优雅进度 T29、多窗口 T31、空间标记强化 T32、音频触感 T34、前台服务 T35、同意门预览 T36）不在本轮分区交付内，建议随 T12 缺陷回流与第 3 波推进。
- 远程 GitHub Actions 未在本本地 head 触发；本地已逐条复跑 `.github/workflows/ci.yml` 的命令（含此前轮次的 release 链与图标作业），最终以推送后的实际 checks 为准。

### 7. 风险

- 合并为多分区增量合流，文件范围契约保证零重叠且零冲突；合并后全量门禁在最终 head 全绿，跨端契约有新增静态守护防漂移。主要残余风险在真机与远程环境差异（签名证书、PICO Spatial 渲染、网络拓扑），均已列入 T12/U3/U10 待办。
- 新增 Web Bundle 卡的浏览器渲染证据来自 API 桩夹具；守护进程 Bundle 收发/脱敏/决定路径由 Go 端到端测试覆盖（`server/context_bundle_test.go` 等），两者接缝字段以 C-T43 冻结契约为准并有 Python 池/名称守护之外的类型与测试约束。
- 所有截图为合成夹具画面，不构成真实设备验收证据。

### 8. 一键复现

```sh
cd gazedrop-xr   # repository root (in the local integration worktree)
export JAVA_HOME="$HOME/.local/share/mise/installs/java/temurin-21"
export ANDROID_HOME="$HOME/Library/Android/sdk"
GRADLE_ARGS='--offline --max-workers=2' GD_GO_TMPDIR=/tmp/gazedrop-go-test \
  bash scripts/run-all-checks.sh --keep-going
uv run --no-project scripts/test_icon.py
```

---

## English

### 1. What this integration does

GazeDrop XR's second iteration was built in six parallel zones (A: Android UI/spatial; B: Android transfer core/state/crypto; C: Go daemon/protocol/MCP; D: Web companion; E: brand rename/docs/creatives — excluded this round; F: release engineering/signing/CI/acceptance). The integration agent merged the five zone branches into `claude/gd-xr-iterate` in the dedicated worktree, resolved cross-zone contract seams, ran the full CI-parity offline gate, implemented the contract items that belong on the integration branch, and produced fresh fixture screenshots.

Both merge passes completed with **zero conflicts** because zone file ranges are disjoint by the board's contract rules and contract filenames do not overlap:

- The first T48 pass produced merges `f5e02b9` (A batch 1), `c321e4a` (B), `29c5f15` (C), `22a8103` (D), `2904156` (F), the A round-2 refresh `efefa00` (T16/T30/T47), and the gate-record commit `3b92ecf`.
- The final refresh adds `merge zone A` (`5df3f06`) with A's T38 (`91f1374`, in-card stop action wired to B's T37 cancel handle) and `merge zone C` (`534e2a9`) with C's T43 (`5368eb8`, Agent Context Bundle v2, ~4.8k added lines including `internal/contextbundle`, L3 PII redaction, MCP/CLI/relay wiring). B/D/F tips were already ancestors of HEAD. The untracked D contracts `D-T17.md`/`D-T25.md` were archived in `c3c6fb5`.

The base is `ux/consent-first-sharing` at `b716a64` (which already advances the backlog baseline `2693df6`); per instructions the current branch state is authoritative.

### 2. Contract implementations on the integration branch (one commit per contract)

- `2513129` **C-T42**: Web and Android reject APIs no longer default to hardcoded English reasons; they send the locale-neutral empty string unless a localized reason is supplied. Adds a Web fetch contract test and a JVM loopback HTTP contract test (`RejectReasonContractTest`, 2 cases, raw sockets, no new dependencies).
- `5924b54` **C-T43**: the Web inbox renders `kind=context_bundle` items with a new `BundleRequest` card (session title, runtime/repo/branch, message count, L1/L3 redaction chips with receiver-appended marker, expandable summary/intent, changed/open files, rules version), the shared four-symbol vector tiles and the existing approve/save vs reject boundary; adds typed Bundle models and `listAgentSessions/packContextBundle/beamContextBundle` client methods; adds `bundleInbox.test.tsx` (3 cases).
- `822eab7` **A-T06**: `scripts/tests/test_cross_end_name_contract.py` pins the three-end name isomorphism (both Android locales `app_name=GazeDrop`, manifest `@string/app_name`; `vibelab.yaml` and PWA `name` = `GazeDrop XR`; PWA `short_name` = `GazeDrop`). The T05 rename still waits for the user's final name decision (U1).
- `ceeb0d2` **A-T16/D-T17**: `scripts/tests/test_cross_end_sigil_contract.py` statically verifies identical 16 ids/glyphs/order/colors across Go `SigilPalette/SigilNames`, Web `PAIRING_SYMBOLS`, the Android `PairingSymbolTiles` registry and the 16 `gd_sigil_*.xml` vectors, plus the Appendix A golden vector `◆ ⌘ △ ⬡` on every end.
- `8601d45` **C-T04**: documents and guards the loopback control-token seam in `scripts/gazedrop-up.sh` (it already forwards `"$@"` and inherits `GAZEDROP_CONTROL_TOKEN`) with `test_c_t04_control_contract.py`; `docs/PROTOCOL.md`/`SKILL.md` updates remain zone E scope.
- `d85a9af` **F-T08**: regression test for the root `.gitignore` `keystore.properties` pattern and the example-template tracking rule; no real keystore or secret is created or referenced.

F-T10/F-T12 deliverables are merged and their docs were archived to the kanban repo (`pico-space-pro-kit-claude/docs/iterate/`, kanban commit `298d798`). F-T44 (PR #1 comment/title updates) is external-write work and stays skipped pending U10 authorization; the checklist is in `docs/iterate/contracts/F-T44.md`.

### 3. User needs covered

Reliable AirDrop-like transfer (T01–T03 receipt/TTL decoupling, T40 staging budgets/507, T14 TOFU TrustStore, T22 draft retention, T37/T38/T39 cancellation on all three clients); verifiable pairing (T16/T17 shared vector pool with shape+color encoding, T15/T27/T28/T24/T25/T18/T19/T20/T23/T30/T33/T47); Agent context handoff (T43 Bundle v2 with session messages, git workspace, 12 L1 secret rules plus L3 PII scrubbing, receiver re-redaction, consent-gated staging/dispatch, six MCP tools and CLI, relay allowlist; plus the new Web card); security and release engineering (T04 control token/CORS/beam convergence, T41 rate limiting/name masking, T42 localized minimal notifications, T08 signing chain and CI release job, T10 macOS packaging, T45 one-command gate, T12 real-device acceptance campaign).

Since the baseline the branch contains 35 task-number commits covering 13 A tasks, 5 B tasks, 6 C tasks, 5 D tasks and 5 F items. The 9 remaining A P1 tasks (T13/T21/T26/T29/T31/T32/T34/T35/T36), A P2 (T49–T52), zone E (T05/T09/T11/T46) and C T53 (P2 encryption) are out of this integration round's scope.

### 4. Test results (final integration head, pinned local toolchain)

JDK Temurin 21, Go 1.27, Node v26/npm 11, Python 3.13, Android SDK 35/build-tools 35; Gradle always `--offline --max-workers=2`; short `TMPDIR` for Go; Web `node_modules` symlinked from the main checkout.

| Stage | Command | Result |
|---|---|---|
| Toolchain | `scripts/check-toolchain.sh` | OK |
| Python scripts | `python3 -m unittest discover -s scripts/tests` | **Ran 43 tests … OK** (14 new cross-end contract cases) |
| Leak audit | `python3 scripts/zero-leak-audit.py` | **AUDIT CLEAN: 333 files scanned, 0 leaks** |
| Go | `go vet ./...`; `go test -race -count=1 ./...` | vet clean; **all 10 packages ok**; JSON count **259 test/subtest cases, 126 top-level Test functions, 0 failures** |
| Web | `npm run typecheck`; `npm test`; `npm run build` | typecheck OK; **9 files / 81 tests passed**; production build OK |
| Android signing | `./gradlew releaseSigningStatus` | BUILD SUCCESSFUL (debug fallback without a real keystore) |
| Android tests/lint/APK | `./gradlew testDebugUnitTest lintDebug assembleDebug` | **BUILD SUCCESSFUL**; JUnit totals **38 classes / 133 tests / 0 failures / 0 errors / 0 skipped** (incl. T38's 3 and the new C-T42 2); lintDebug OK; debug APK built and 16 KB-aligned |
| Icon pixels | `uv run --no-project scripts/test_icon.py` | See screenshot/evidence update below |

The aggregate gate `scripts/run-all-checks.sh --keep-going` exits 0 with **ALL CHECKS PASSED** on the final head. The earlier certified head `efefa00` additionally ran the ephemeral-keystore release chain, four-target Go cross-compiles and zipalign/ELF 16 KB checks (recorded in `docs/iterate/gazedrop-t48-integration.md`); this round's commits do not touch signing/CI/Go production code.

### 5. Screenshots (`docs/iterate/shots/`, fixture renders only)

Captured with headless Chromium via raw CDP driving the real Vite/React app; `fetch`/WebSocket were stubbed before app code with synthetic fixtures (fictional device names, synthetic repo/session, a public-test photo filename). No real account data, messages, IPs, serials or credentials appear.

- `01-send-home-zh-1280.png` — Chinese send tab with brand mark, tabs/count badge, local status and nearby-device rows.
- `02-inbox-zh-1280.png` — full Chinese inbox: new Bundle v2 card, file card (21.3 MB, SHA verified), text-excerpt card with expandable body.
- `03-inbox-en-1280.png` — same inbox in English.
- `04-inbox-zh-390.png` — 390 px narrow layout (DSF 2) without horizontal overflow.
- `05-pairing-symbols-zh-1280.png` — pairing sheet with the golden four vector tiles and contract colors.
- `06-symbol-pool-16-1280.png` — all 16 real `PairingSymbols` tiles with ids, glyphs, spoken names and hex colors.

The Android project has no Robolectric dependency; UI verification is pure JVM contract/policy tests plus resource compilation. Headset rendering and all wearable interactions remain part of the T12 campaign.

### 6. Known limitations and real-device/user items

- **T12 real-device campaign (U8 scheduling + U3 release keystore)**: AC-01–AC-18 end-to-end checks, same-session symbol comparison, eye/spatial interaction, system share, cold-start recovery, notifications, cancel and the 30-minute stability sample require the user's headset; Android evidence here is JVM/lint/build/pixel only.
- **T05 rename (zone E Wave 0)**: waits for the user's name decision (U1) and will be a separate commit group; no rename and no JSON-key/HTTP-path/proto-field-number changes were made. T09 privacy policy, T11 store creatives and T46 brand-source/README reshoots remain zone E.
- **T44 PR #1 closeout**: PR title/body edits, comment threads, push and remote CI require U10 authorization; this branch is local-only (no push, no remote added, no tags).
- **Signing/release**: the real keystore is generated and kept by U3; the macOS package is not Apple-notarized (Gatekeeper notes in `packaging/macos/README.md`); public download is U9.
- **Bundle v2 follow-ups**: the Android P2P bundle receiver and capsule card (T49, P2) are not implemented; the Web pack/beam wizard UI is not built (client methods and inbox card ship; owner flow is covered by CLI/MCP); tier-3 native session import, workspace-map and detach dispatch are not done; T53 payload encryption is P2 pending a threat-model decision.
- The nine remaining A P1 tasks are deferred to later waves / T12 defect回流.
- Remote GitHub Actions have not run on this local head; CI commands were reproduced locally; actual checks after an authorized push are authoritative.

### 7. Risks

The multi-zone integration merged without conflicts under disjoint file ranges and the full gate is green on the final head, with new static guards against cross-end drift. Residual risk is concentrated in real-device/remote-environment differences (release certificate, PICO Spatial rendering, network topology), all tracked under T12/U3/U10. The new Web Bundle card was screenshotted against API stubs; the daemon Bundle path is covered by Go end-to-end tests and the seam fields are frozen by the C-T43 contract. Screenshots are fixture renders, not device acceptance evidence.

### 8. Reproduce

```sh
cd gazedrop-xr   # repository root (in the local integration worktree)
export JAVA_HOME="$HOME/.local/share/mise/installs/java/temurin-21"
export ANDROID_HOME="$HOME/Library/Android/sdk"
GRADLE_ARGS='--offline --max-workers=2' GD_GO_TMPDIR=/tmp/gazedrop-go-test \
  bash scripts/run-all-checks.sh --keep-going
uv run --no-project scripts/test_icon.py
```
