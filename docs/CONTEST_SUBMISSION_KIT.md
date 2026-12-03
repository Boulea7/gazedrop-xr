# GazeDrop XR · PICO Space Program 2026 参赛材料

**中国区展示标题**　【PICO Space Program 参赛作品】GazeDrop XR · 在头显和 Mac 之间分享文件

**English submission title**　GazeDrop XR — File sharing between PICO Space Pro and Mac

在头显上截了一张图，可以从系统分享菜单把它发给附近的 Mac。要把电脑上的文件送回头显，则在 Mac 的网页伴侣里选择或拖入文件。双方先核对四个配对符号。文件送达后，接收方查看文件名和大小，再决定保存或拒绝。

On PICO Space Pro, choose GazeDrop from the Android share sheet. On Mac, open the local web companion. Compare the four symbols on both screens, then send a file. Once it arrives, the recipient can save it to Downloads/GazeDrop or decline it.

## 评审可验证的体验

| 操作 | 现场观察 |
| --- | --- |
| 选择附近设备并配对 | 两台设备显示相同顺序的四个符号。可用中文或英文读屏逐项核对，然后在发送端点「配对码一致」。 |
| 选择文件并发送 | 用系统选择器选一张照片，核对预览、名称和大小。发送过程按实际字节更新进度。 |
| 在文件到达后停留几秒 | 发送端显示「已送达，等待对方保存」。旧版接收端只回报送达时，网页显示「已送达，对方保存状态未知」。 |
| 接收或拒绝 | 在接收端的「收件箱」决定是否保存。新版设备会把决定回传，发送方能看到「对方已保存」或「已拒绝」。保存的文件可从系统下载目录的 GazeDrop 文件夹打开。 |

## 2 分 45 秒演示脚本

| 时间 | 画面与操作 |
| --- | --- |
| 0:00–0:20 | 并排展示头显启动器和 Mac 网页页眉。两端的原创「收件槽」图标都是一张带折角的蓝色文件滑入浅色槽口。 |
| 0:20–0:50 | 在头显系统文件管理器中选一张允许公开的照片，点「分享」进入 GazeDrop。选择 Mac，在两端核对四个符号及顺序，拍下确认动作。 |
| 0:50–1:25 | 从头显点发送。让画面依次停在字节进度与送达状态，Mac 此时保留待接收请求。 |
| 1:25–2:00 | 在 Mac 的「收件箱」检查文件名、大小和配对码，点「确认保存」。打开下载目录里的照片，再切回头显拍下保存回执。 |
| 2:00–2:45 | 换方向演示。Mac 选择头显并重新核对配对码，选另一份公开样本发送。在头显的「收件箱」点「拒绝」，以 Mac 收到拒绝回执结束。 |

## 配套素材与核验

- 编辑图标或制作封面可使用原创「收件槽」的 SVG。头显启动器的底板、文件和槽面分别成层。[图标原稿](../brand/gazedrop.svg) · [导出和图层说明](../brand/README.md)
- 现有进度截图来自 `64842fc` 的两个本机隔离伴侣，传输的是 21.3 MB 公开测试照片，使用当时的图标。[实际传输截图](media/transfer-progress.png) · [公开照片来源](https://npgallery.nps.gov/AssetDetail/F44FF828-155D-4519-3E8CDA6F43338416)
- 核验当前版本时可对照原件与下载件的 SHA-256。搭建与操作步骤见项目首页，v0.1.0 的旧版录像和海报归档在历史发行页。[构建与实机步骤](../README.md) · [历史发行素材](https://github.com/Boulea7/gazedrop-xr/releases/tag/v0.1.0)
- 项目采用 MIT 许可。网页随构建提供所用组件及图标的署名和许可原文。[项目许可](../LICENSE) · [Web 组件许可](../web/public/third-party-LICENSE.txt) · [Lucide 和 Feather 许可](../web/public/lucide-LICENSE.txt)
