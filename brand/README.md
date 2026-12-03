# GazeDrop 图标

“收件槽”由一张带折角的蓝色文件和一条敞开的浅色收件槽组成。图形是 GazeDrop 的原创设计，随项目以 MIT 许可发布。[SVG 原稿](gazedrop.svg)

## 图层与输出

| 使用位置 | 资源 |
| --- | --- |
| PICO 空间启动器 | 按底板、文件、槽面绘制三个 1024 × 1024 平面。清单按前、中、后顺序注册平面和对应的距离图。底板全不透明，另两层轮廓使用二值透明度。 |
| Android 启动器和系统分享 | 自适应图标含 432 × 432 的背景与前景。前景位于 108 dp 画布中央的 66 dp 安全圆内。Android 13 及以上另有单色图，槽口和折角留空以保留轮廓。 |
| 浏览器标签和网页页眉 | `web/public/favicon.svg` 保留文档和槽口，以圆角底板在明暗标签栏中显示。 |
| 安装到桌面的网页伴侣 | `web/public/gazedrop-192.png` 与 `gazedrop-512.png` 具有不透明底色，主体位于可遮罩图标的安全圆内。 |

SVG 中的 `base`、`middle`、`front` 分组控制成品几何和配色。`data-mono` 标出单色轮廓和须镂空的部分。PICO 手工分层插件根据图层的透明度生成距离场。PICO 输出使用官方导出器，系统可在悬停时添加光照。[PICO 空间图标规范](https://developer.picoxr.com/document/spatial-design/app-icon/) · [Android 自适应图标规范](https://developer.android.com/develop/ui/compose/system/icon_design_adaptive)

## 从原稿导出

需要 Python 3.12、uv、JDK 21、PICO Spatial (Global) 6.3.0 插件的 JAR 和 Kotlin 2.1.20 标准库。下载并解开 PICO 官方插件后，在其 `lib` 目录找到包含 `SdfGenerator.class` 的 JAR。Kotlin JAR 可复用 Android 项目的 Gradle 缓存。[PICO 官方插件下载](https://plugins.jetbrains.com/files/30402/1229247/SpatialPlugin-release-public-global-6.3.0-4cbdb74.zip) · [Kotlin 标准库](https://repo.maven.apache.org/maven2/org/jetbrains/kotlin/kotlin-stdlib/2.1.20/kotlin-stdlib-2.1.20.jar)

| 导出依赖 | SHA-256 |
| --- | --- |
| PICO 插件 JAR | `d41c8a93775027cac245ffb78c706f4db034319d1efd64561963e778fc9dc3c5` |
| Kotlin JAR | `1bcc74e8ce84e2c25eaafde10f1248349cce3062b6e36978cbeec610db1e930a` |

在仓库根目录执行下列命令，将路径换成已解压的本地文件。

```sh
uv run --python 3.12 scripts/derive_icon.py \
  --spatial-plugin /path/to/pico-plugin.jar \
  --kotlin-stdlib /path/to/kotlin-stdlib-2.1.20.jar
(cd android && ./gradlew :app:testDebugUnitTest --tests '*LauncherIconTest')
uv run --python 3.12 scripts/test_icon.py
```

可以添加 `--output /path/to/empty-dir` 将同一批资源导出到独立目录。导出器使用固定版本的 resvg 和 Pillow。图标测试验证启动器实际引用、PICO 图层顺序、距离图通道、兼容图标及 Android 裁切安全圆。
