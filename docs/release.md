# 发布

本仓库的正式产物统一发布到 **[xiaobei206/openhongguo Releases](https://github.com/xiaobei206/openhongguo/releases)**。iOS 和 Android 客户端只从这个仓库取 SDK 二进制，不再依赖上游仓库的 Release。

## GitHub Release 资产

| 资产 | 用途 |
|---|---|
| `OpenhongguoCore.xcframework.zip` | Swift Package Manager 下载的 iOS / macOS Go 核心 |
| `openhongguo-android.aar` | Android 项目直接引用的完整 AAR |
| `natives.tgz` | React Native、Flutter 等绑定构建所需的原生库 |
| `SHA256SUMS.txt` | 上述 SDK 资产的 SHA-256 校验值 |
| `openhongguo-cli_*` | 命令行工具的各平台压缩包，由独立 CLI workflow 上传 |

Swift Package 根目录的 `Package.swift` 固定指向本仓库对应 tag 的 XCFramework，并记录该 ZIP 的 SwiftPM checksum。不要手工更换下载 URL 或猜测 checksum。

## 发布流程

## 独立版本线

本仓库虽然从上游 fork 起步，但从 **v1.0.0** 起按自己的产品需求和发布节奏独立维护：

- 不自动同步上游，不跟随上游 tag、版本号或发布周期。
- 上游及其他 Git 仓库只作为研究、对照和选择性借鉴的来源。
- 任何外部改动都必须先对照本仓库现有实现、接口契约和测试，再决定是否吸收；不直接合并上游主线。
- v1.0.0 是本仓库自己的首个正式基线，不表示与上游 v1.0.0 存在版本对应关系。

版本规则：补丁版本修复兼容性问题；次版本增加向后兼容能力；主版本用于不兼容的 SDK 契约或重大架构调整。

### 日常发布

1. 在 `main` 更新根目录的 `.release-version`，只写一个版本号，首个独立发行版本为 `1.0.0`，之后按语义化版本递增。
2. 把这个改动提交并推送到 `main`。
3. `prepare release` 自动构建 Go 核心、Android AAR、iOS XCFramework，运行测试，计算 checksum。
4. 构建成功后，workflow 自动提交所有平台版本号和 `Package.swift` checksum，推送 `vX.Y.Z` tag，并创建 GitHub Release。

更新 `.release-version` 是明确的正式发布动作；不要为了普通开发提交而改动它。首发目标目前设为 `1.0.0`，workflow 成功后将生成 Git tag `v1.0.0`。

### 先试构建，不发布

在 GitHub Actions 手动运行 **prepare release**，分支选择 `main`，填入版本号（不带 `v`），保持 `dry_run=true`。该模式只构建、测试并保存构建产物，不提交、不打 tag、不创建 Release。

验证通过后，可再次手动运行同一版本并取消 `dry_run`，完成正式发布。

## 第一次启用

这是一个 GitHub fork。首次运行前，在仓库 **Settings → Actions → General → Actions permissions** 中启用 GitHub Actions，并允许仓库工作流运行。workflow 使用仓库自动提供的 `GITHUB_TOKEN`，只需要授予本仓库 `Contents: read and write`；不需要把个人 PAT 写进源码或普通 Secrets。

如果 Actions 页面没有出现构建记录，先检查 fork 的 Actions 是否已启用，而不是重复提交源码。

## SDK 来源约定

- **Swift / iOS / macOS：** `https://github.com/xiaobei206/openhongguo.git`，二进制来自同一仓库的 GitHub Release。
- **Android：** 下载本仓库 Release 的 `openhongguo-android.aar`。应用开发不再从上游 Maven Central 拉取同名但不同源码的 AAR。
- **Go：** 为兼容现有导入路径，模块名暂时保留 `github.com/beilunyang/openhongguo`。使用本 fork 的项目通过 `replace` 指向 `github.com/xiaobei206/openhongguo`。
- **npm / pub.dev / Maven Central：** 这些包名或坐标沿用上游发布身份；本仓库的 GitHub Release 不会自动冒用上游身份发布。只有确认发布命名空间和凭据归属后，才手动运行对应的外部 registry 发布 workflow。

## 验证

| 平台 | 检查方法 |
|---|---|
| Swift | 新建 Swift Package，依赖本仓库，验证能下载本仓库 Release 的 XCFramework |
| Android | 将 `openhongguo-android.aar` 放进 `app/libs`，确认能编译、运行 |
| Go | 在项目中使用 `replace github.com/beilunyang/openhongguo => github.com/xiaobei206/openhongguo vX.Y.Z`，运行项目测试 |
| GitHub | Releases 页面应同时出现 tag、XCFramework、AAR、原生库压缩包和校验文件 |

发布资产必须来自同一次构建。尤其是 XCFramework ZIP：重新压缩会改变 checksum，SwiftPM 会拒绝下载。
