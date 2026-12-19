# LVGUO Core 上游技术成果审计与跨项目交接记录

> **审计日期：** 2026-12-04  
> **本次目标仓库：** `xiaobei206/openhongguo`  
> **审计时 openhongguo main：** `557d0070aa7dc537a179cfd178e668ce6c15081f`  
> **上游参考仓库：** `Amor5207/lvguo-core`  
> **上游审计基线：** `lvguo-core main`，当前可见 HEAD 为 `d9cf9b510e34c74f2ef2c17338d36f3ffc277a9b`；Core 最新版本为 1.1.10（提交 `870e8f7bd479dec711bc9fe689fc00b3e03398af`）。  
> **记录性质：** 第一轮定向审计 / 部分源码对照，不代表所有接口、所有差异已经审计完成。

## 1. 目的与后续用途

本记录不是单次 BUG 复盘，而是把绿果已经公开的逆向和协议成果沉淀为长期技术情报。

当前阶段只在 `openhongguo` 中研究、验证和吸收；`beixiaoguo-core` 暂不作为本轮开发目标。等新 Core 继续推进时，应把本文件作为迁移输入，避免重新翻阅同一批上游提交、重复做已经完成的差异分析。

核心原则：

1. 优先研究上游最新提交，不等自己的线上故障出现后才回头寻找修复。
2. 以具体接口和请求路径为单位判定签名方式，不把一种签名全局套给所有请求。
3. 吸收可验证的协议行为和修复结论，在本项目自己的架构中独立实现。
4. 对每项差异标记事实、推断、验证状态；上游提交说明或本地单测本身不等于红果线上验证。
5. 保留本记录和后续增补记录，供未来 `beixiaoguo-core` 逐项复用。

## 2. 本次审查的绿果提交

按提交时间顺序检查以下 Core 相关更新：

| Core 版本 / 提交 | 日期（UTC） | 上游变更摘要 | 对本项目的意义 |
|---|---|---|---|
| 1.1.7 — [`59c02cc`](https://github.com/Amor5207/lvguo-core/commit/59c02cc19c07a6aa740c02cd7a64e213ef75e6c8) | 2026-12-02 | 移植真实 X-Argus / X-Ladon；将其用于播放签名；新增 mini-reel single 播放路由 | 需要区分播放签名与普通 App API 签名；关注单集播放路线 |
| 1.1.8 — [`1b02b38`](https://github.com/Amor5207/lvguo-core/commit/1b02b38efa2c49045174a863134c60c0ec9d6dbf) | 2026-12-02 | 调整播放路由，优先 videotab，其次 single、dynamic、legacy；增加失败原因聚合 | 关注路线可用性、优先级和失败分类 |
| 1.1.9 — [`98e13a6`](https://github.com/Amor5207/lvguo-core/commit/98e13a601012d70a87ef0aaf409e4c25f727148d) | 2026-12-02 | V5 签名风险标记调整；设备画像统一；Gorgon/Medusa 标记清零；Argus 设备型号字段改为读取请求画像 | 与匿名身份、设备参数一致性及 V5 稳定性直接相关 |
| 1.1.10 — [`870e8f7`](https://github.com/Amor5207/lvguo-core/commit/870e8f7bd479dec711bc9fe689fc00b3e03398af) | 2026-12-03 | 将真实 X-Argus / X-Ladon 接入 `sign_v3`；进一步统一 7.4.3.32 设备画像和 UA | 不只是播放；普通 App API 的签名路径也需要逐接口对照 |

上游当前 HEAD 后续还有 v3.1.12 等客户端层提交，但本次检查到的 Core 最新版本仍为 1.1.10；本次聚焦协议相关的 1.1.7–1.1.10，没有把纯 TV 搜索键盘 UI 变更纳入协议吸收范围。后续审查必须重新读取上游 main，不可将本记录的 HEAD 当作永久最新值。

## 3. 关键发现：sign_v3 是另一条签名路径，不是 V5 的替代品

### 3.1 绿果实际结构

对当前绿果源码的调用位置进行检查后，能确认至少存在以下不同签名路径：

| 路径 | 已观察到的用途 | 备注 |
|---|---|---|
| Mobile V5 | 播放模型、单集/批量详情等播放器接口 | 不能因为存在 sign_v3 就替换为 sign_v3 |
| `sign_v3` | `Account::signed` 发出的部分账号/收藏/预约请求，以及 `Content` 的搜索 Tab、搜索建议请求 | 生成真实 Argus/Ladon，并同时生成 Gorgon、Helios、Medusa 等请求头 |
| Passport 签名 | 部分账号进度/历史更新请求（如 `account_post`） | 与 sign_v3 不同，不能合并处理 |
| 普通未签名 / 其他签名 | 取决于各个接口 | 必须逐接口确认 |

关键源码位置：

- [绿果 sign_v3 实现：`core/src/sign/mod.rs`](https://github.com/Amor5207/lvguo-core/blob/870e8f7bd479dec711bc9fe689fc00b3e03398af/core/src/sign/mod.rs)
- [绿果账号请求：`core/src/upstream/account.rs`](https://github.com/Amor5207/lvguo-core/blob/870e8f7bd479dec711bc9fe689fc00b3e03398af/core/src/upstream/account.rs)
- [绿果内容请求：`core/src/upstream/content.rs`](https://github.com/Amor5207/lvguo-core/blob/870e8f7bd479dec711bc9fe689fc00b3e03398af/core/src/upstream/content.rs)
- [绿果 Passport 签名：`core/src/sign/passport.rs`](https://github.com/Amor5207/lvguo-core/blob/870e8f7bd479dec711bc9fe689fc00b3e03398af/core/src/sign/passport.rs)
- [绿果 V5 签名：`core/src/sign/v5.rs`](https://github.com/Amor5207/lvguo-core/blob/870e8f7bd479dec711bc9fe689fc00b3e03398af/core/src/sign/v5.rs)

### 3.2 openhongguo 当前情况

当前 `openhongguo` 中可见的实现：

- `internal/protocol/sign/request.go` 的通用 `SignGET` / `SignPOST` 仍使用时间戳形式的 X-Argus / X-Ladon 占位值，并生成通用 Gorgon、Helios、Medusa。
- `internal/protocol/sign/playback.go` 已实现真实 Argus 551 / Ladon 计算，并用于旧播放模型请求；该实现说明项目并非完全没有真实 Argus/Ladon。
- `internal/protocol/sign/playback_v5.go` 的 V5 请求也已生成真实 Argus/Ladon，V5 Gorgon 使用零标记，并在 Medusa 消息中使用清零的 8 字节 flags。
- 2026-12-04 的提交 `6c06cb0`、`e01c35d`、`557d007` 已将单集和批量详情接口切换到 Mobile V5 签名；具体请求约定见 [series-detail-v5-migration.md](reviews/series-detail-v5-migration.md)。

因此，目前最值得继续审查的差异不是“给详情页换成 sign_v3”，而是：

**openhongguo 通用非播放 `SignGET` / `SignPOST` 与绿果 `sign_v3` 之间是否存在需要吸收的差异。**

已观察到的差异包括 X-Argus/X-Ladon 是否为真实签名、Gorgon 风险标记、时间戳和 ticket 的分支选择、Medusa 内容、请求头集合以及各接口的调用范围。但不能仅凭代码差异就认定所有通用接口都必须升级：openhongguo 的历史源码注释记录，2026-11-10 当时搜索、详情等读取路径仍接受旧占位头；这属于当时的观察，不能代替 2026-12-04 的实时验证。应按接口优先级建立 live contract 检查，再决定是否迁移。

## 4. V5 与设备画像：已具备基础，仍需逐字段复核

### 4.1 已吸收 / 当前已有

- openhongguo 播放签名路径已经有真实 Argus 551 和 Ladon，不再只是 4 字节时间戳占位值。
- V5 请求已经包含真实 Argus/Ladon。
- V5 的 Gorgon flags 使用零值；V5 Medusa 消息的 8 字节风险标记也是零值。
- V5 的 Argus 设备子消息会从签名 query 读取 `device_type`，不应无条件写死为单一机型。
- 详情接口已经改为复用现有 Mobile V5 signer。

### 4.2 仍需比较和验证

需要把 openhongguo 与绿果 1.1.10 的 V5 输入、序列化和签名输出逐字段对照，而不是只看请求头名称：

- query 参数顺序、缺省值、`_rticket` 生成和分支选择；
- Argus protobuf 各字段、设备子消息、license、nonce 生命周期；
- Ladon nonce、时间戳、AID 和字节序；
- Gorgon 的 flags 与 SDK code；
- Medusa flags、SDK code、设备子消息、环境字段和进程生命周期字段；
- User-Agent 与 query 中 version/device/os/channel/ROM 参数的一致性；
- 详情请求与 gzip 播放请求在 body 签名方式上的差别。

不得把两个项目的 header 名称相同理解成签名输入或字节输出完全相同。

### 4.3 设备画像原则

绿果 1.1.10 使用统一的 7.4.3.32 设备画像（包括其默认 HONOR/PGT-AN10 画像）。openhongguo 则以自身匿名设备档案和配置为基础（README 当前默认机型为小米 14）。

后续吸收时必须保证一份请求中的以下信息自洽：

- query 中的 device_brand / device_type / os_version / os_api / version / channel / rom_version；
- User-Agent；
- Argus、Medusa 所序列化的设备子消息；
- 注册/激活阶段所使用的设备画像。

不能只因为绿果默认 HONOR PGT-AN10 就把 openhongguo 所有用户档案强制改成 HONOR；也不能出现 query 报小米、UA 报 HONOR、Argus 又使用第三种型号的混合画像。是否保留动态画像、采用固定画像或按接口使用 profile，应由实测结果决定。

## 5. 播放路线的上游情报

绿果 1.1.7 引入 mini-reel single 路由；1.1.8 又将 videotab 路由调到优先位置，后续保留 single、dynamic、legacy 等回退路线。

绿果当前默认端点定义可见于 `core/src/config.rs`：

- `/reading/bookapi/video_tab/video_model/v1/`（videotab）
- `/novel/player/video_model/v1/`（single）
- `/novel/player/multi_video_model...`（dynamic）
- `/novel/player/multi_video_model/v1/`（legacy）

本次没有完成这些路线与 openhongguo 当前播放协调逻辑的全量逐接口对照，故状态为 **待审计**，不能宣称已吸收或必须迁移。后续应记录每条路线的请求参数、body 压缩方式、签名方案、响应解析、成功率、空响应/错误分类和回退顺序。不要仅复制绿果的路线顺序；应根据本项目自己的匿名身份和 live contract 证据决定。

## 6. 当前差异台账

| ID | 主题 | openhongguo 当前状态 | 本轮结论 | 下一步 |
|---|---|---|---|---|
| SIGN-01 | 播放 V5 的真实 Argus/Ladon | 已实现 | 已具备基础实现 | 与绿果 1.1.10 逐字段对照并做向量/线上验证 |
| SIGN-02 | V5 Gorgon / Medusa 风险标记 | V5 路径已经清零 | 部分对齐 | 对比全部输入字段及最终字节，不只比较 flags |
| SIGN-03 | 通用 SignGET/SignPOST 对照 sign_v3 | 已新增独立 SignV3GET；目前仅 `/reading/bookapi/search/suggest/v1/` 使用 | 部分吸收，尚未线上验证 | 旧 `/v` 的书城/搜索路径与 Green `/v1/` 不同，不直接替换；逐 endpoint 验证后再扩展 |
| SIGN-04 | Passport 与 sign_v3 的边界 | openhongguo 现有通用签名路径未按绿果拆出此分类 | 待审计 | 逐项对照账号/历史/收藏/预约接口；当前匿名产品不必然需要全部账号能力 |
| DEVICE-01 | 设备画像统一 | openhongguo 使用自身匿名 Profile | 需要比较 | 审核 query、UA、Argus、Medusa、ROM 的一致性，不盲目替换默认机型 |
| PLAY-01 | videotab / single / dynamic / legacy 路线 | Open 已调整为 `videotab → single → multi → legacy`；Green 顺序为 `videotab → single → dynamic → legacy` | 已吸收首选路线顺序；multi 路线契约仍不同 | 对齐 Open multi 与 Green dynamic/legacy 的 path/body/identity、VideoTab 空 body 哈希和 Host，并完成 live 验证 |
| DETAIL-01 | 单集和批量详情 V5 | 已于 2026-12-04 切换 V5 | 已实现代码变更，待实测 | 确认线上详情响应和备用 Host 行为 |
| RANK-01 | 短剧榜 `/cell/change/v1/` | `ShortRank` 已使用 PlaybackV5Pairs + Mobile V5；旧业务分页字段保留 | 已吸收签名族，query schema 非逐字复制 | 完成线上 V5 GET 接受验证；继续审查 `RankRows`、`RankGroups` 的独立契约 |
| DANMAKU-01 | 弹幕列表 `/comment/list/{ep}/v1/` | 已改用 Mobile V5，按实际未压缩 JSON body 签名 | 与 Green `danmaku_list` V5 path/method/body family 对齐 | 完成线上 V5 POST 接受验证；确认分页请求及空窗口行为仍正常 |
| HOST-01 | V5 主备 Host | 已抽出 `v5RequestWithBackup`；短剧榜、弹幕和详情 V5 请求均使用 api5 主站、api3 备用站 | Green rank/danmaku/detail configs 明确使用同一主备 Host；每次切换 Host 重新生成签名 | 观察实际 Host 触发、APIStatus 101116 与瞬时失败回退；自定义 APIOrigin 必须保持隔离 |

## 7. 后续 openhongguo 开发顺序

本轮之后建议按以下顺序继续，不要把审计和修改混成一次大改：

1. **SIGN-03：** 继续按确切 endpoint/version 审查通用签名调用；目前只迁移了与 Green 路径完全匹配的 Suggest V1，不外推到旧 `/v` 接口。
2. **RANK-01：** 验证 ShortRank 的 V5 GET 请求，继续映射 RankRows、RankGroups 和其他榜单接口的请求契约。
3. **SIGN-01/02 + DEVICE-01：** 完成 V5 全字段、nonce 生命周期、UA/profile、Argus/Medusa 设备画像的一致性审查。
4. **PLAY-01：** 逐条核对 VideoTab、single、multi/dynamic、legacy 的路径、body、host、回退错误分类及 bodyless signing 输入。
5. 对有证据支持的差异逐项在 openhongguo main 原子提交；完整 CI 和最终 live / 实机验证完成后再判断 v1.0.6 是否具备发布条件。

每个修复需要记录源 commit、目标文件、改动理由、测试、CI 和 live 验证状态。未经验证的项必须保留为 Open / Pending，不得写成已完成。

## 8. 给未来 beixiaoguo-core 的迁移说明

当 `beixiaoguo-core` 重新进入开发范围时，先读取本文件和届时最新的绿果提交，不要直接照搬本文件中的“当前状态”（那只是 2026-12-04 的快照）。

建议迁移到新 Core 的知识：

1. **签名方式必须按 endpoint 选择。** 至少把 Mobile V5、普通 App API 的 sign_v3 类签名、Passport 签名视为不同协议候选；不能用一个全局 Signer 覆盖全部接口。
2. **把签名方案与 endpoint 请求契约绑定。** endpoint 的 method/path/query/body、签名方案、UA/profile、主备 host 应可审计并有独立测试。
3. **设备画像作为完整一致的输入。** 画像来源、生命周期、默认值和 query/UA/Argus/Medusa 的映射都必须明确；不要把 Green 的静态默认画像当成协议强制值。
4. **签名器纯函数化。** 输入请求快照、profile、timestamp/ticket 和 entropy，输出 query 与 headers；随机数/时钟可注入，便于确定性测试。签名器不隐藏网络调用。
5. **按最小差异吸收。** 先建 fixture/签名向量，再实现 adapter；保持旧行为回归测试，必要时按接口灰度切换。
6. **路线调度与签名分离。** videotab/single/dynamic/legacy 是播放路由策略，V5/sign_v3/Passport 是签名协议，两者不要混为一个开关。
7. **许可证和来源边界先审查。** 本记录描述上游行为，不是授权复制源码。绿果仓库标注 GPL-3.0，openhongguo 是 Apache-2.0；未来新 Core 若要直接移植代码，必须先审查源文件版权、许可证兼容性、NOTICE/归属和目标仓库自身许可。默认优先独立实现可观察的行为，不直接复制实现。

建议新 Core 重新进入开发时，在其 `docs/compatibility/` 下创建新的迁移执行记录，引用本文件及当时最新的上游 SHA，逐项把上面的差异台账转为 Core 的适配状态。不要直接修改本文件来冒充新 Core 已完成。

## 9. 上游来源与可追溯代码位置

### lvguo-core

- [1.1.7：真实 Argus/Ladon 与 single route](https://github.com/Amor5207/lvguo-core/commit/59c02cc19c07a6aa740c02cd7a64e213ef75e6c8)
- [1.1.8：videotab 优先](https://github.com/Amor5207/lvguo-core/commit/1b02b38efa2c49045174a863134c60c0ec9d6dbf)
- [1.1.9：V5 标记与统一画像](https://github.com/Amor5207/lvguo-core/commit/98e13a601012d70a87ef0aaf409e4c25f727148d)
- [1.1.10：sign_v3 接入真实 Argus/Ladon](https://github.com/Amor5207/lvguo-core/commit/870e8f7bd479dec711bc9fe689fc00b3e03398af)
- [当前 Core 配置与播放路线](https://github.com/Amor5207/lvguo-core/blob/d9cf9b510e34c74f2ef2c17338d36f3ffc277a9b/core/src/config.rs)
- [当前 sign_v3](https://github.com/Amor5207/lvguo-core/blob/d9cf9b510e34c74f2ef2c17338d36f3ffc277a9b/core/src/sign/mod.rs)

### openhongguo

- [通用请求签名：`internal/protocol/sign/request.go`](https://github.com/xiaobei206/openhongguo/blob/557d0070aa7dc537a179cfd178e668ce6c15081f/internal/protocol/sign/request.go)
- [旧播放请求真实 Argus/Ladon：`internal/protocol/sign/playback.go`](https://github.com/xiaobei206/openhongguo/blob/557d0070aa7dc537a179cfd178e668ce6c15081f/internal/protocol/sign/playback.go)
- [Mobile V5：`internal/protocol/sign/playback_v5.go`](https://github.com/xiaobei206/openhongguo/blob/557d0070aa7dc537a179cfd178e668ce6c15081f/internal/protocol/sign/playback_v5.go)
- [详情 V5 迁移记录](reviews/series-detail-v5-migration.md)

---

**本记录的状态：** 已完成首轮重点提交审阅与局部源码对照；SIGN-03、DEVICE-01、PLAY-01 和 V5 全字段核验仍未完成。未来 Core 迁移尚未开始。


## 10. 2026-12-04 增量复核与实际吸收

本节在后续源码对照后补充，修正首轮中“按功能名称映射”的过宽判断。**签名迁移必须同时匹配 endpoint path/version 和上游实际调用方式；只因为语义相似或使用同一个 path family，不足以证明签名方案相同。**

### 10.1 sign_v3：仅迁移证据最直接的 Suggest V1

已在 openhongguo 新增独立 `internal/protocol/sign/request_v3.go`：（包含特殊字符编码回归）

- 使用 `ts`、`_rticket` 选择 branch 0；
- 使用与 Green `enc_component` 一致的 V3 专用 URL 编码器；`!`、单引号和括号等不复用旧通用 signer 的宽松 unreserved 集合。
- V3 与 Mobile V5 共用与 Green `encode_params` 对齐的严格 query percent-encoder；旧通用 `SignGET/SignPOST` 编码规则保持不变。特殊字符回归覆盖 `! ' ( )`、空格、中文和百分号。
- 生成真实 X-Argus / X-Ladon；
- Gorgon flags 为 `00 00`；
- Medusa 使用零风险标记；
- X-Gorgon 与 X-Helios 共享同一请求随机值；
- Argus/Ladon nonce 采用奇数值；
- 完整保留 V3 请求头集合，GET 不添加 body-only Content-Type / X-SS-STUB。

同时将 Medusa 的标记选择抽为独立 helper，旧 `SignGET/SignPOST` 的旧标记行为不被全局改变。

**当前唯一迁移到 SignV3GET 的公开 SDK endpoint：**

- `GET /reading/bookapi/search/suggest/v1/`（`sdk.Suggest`）。Green 1.1.10 的 `Content::app_suggest` 经 `Account::signed` 对该路径使用 sign_v3。

**上游分歧提醒：** Green `core/src/config.rs` 的配置表也为 `search_suggest` 同一路径标注 `sign: "v5"`，但 `Content::app_suggest` 的直接调用使用 `Account::signed` / sign_v3。可能代表不同调用通道。Open 当前采用 Green 高层 `suggest()` 实际执行的 sign_v3 路径；尚无 live contract 证据证明所有该 URL 的调用都必须使用 V3。未来若改走配置化 API，必须重新验证。

**Medusa 内嵌画像观察：** Green 1.1.10 的 `core/src/sign/mod.rs::device_proto` 仍硬编码 Redmi / Android 16 类字段及固定环境值；同一版 `Account.params()` 和 `APP_UA` 默认却是 HONOR / Android 14 / 7.4.3.32。其 `sign_v3` 因而并不是所有层都来自同一份运行时画像。Open 的 `assembleMedusaV3` 保留了这一上游 Medusa 子消息结构，而 query 与外层 UA 仍按本项目的匿名 DeviceProfile 生成。此差异已知但未做线上 A/B；后续若重构，应优先用实际请求/响应证据决定 Medusa 子画像是否应动态化，不能只照搬“统一画像”文字说明。

**明确没有迁移的 endpoint：**

- Open `PathDiscover`：`/reading/bookapi/bookmall/tab/v`；Green 对应 feed `sign_v3` 调用使用 `/reading/bookapi/bookmall/tab/v1/`。
- Open `PathCellChange`：`/reading/bookapi/bookmall/cell/change/v`；Green 对应 feed `sign_v3` 调用使用 `/reading/bookapi/bookmall/cell/change/v1/`。
- Open `PathSearch`：`/reading/bookapi/search/tab/v`；Green 对应 `sign_v3` 使用 `/reading/bookapi/search/tab/v1/`。
- 不因路径名称包含 `cell/change` 就把所有请求改成 sign_v3。Green 当前短剧榜 `rank` 经 `call_dynamic_api` 使用配置的 `sign: "v5"`，与 feed 的 sign_v3 `cell/change` 调用不同。

因此，发现、翻页、搜索旧 `/v` 路径暂时保留原签名；需要后续获取这些版本的独立证据，不能把 v1 路径的结论直接外推到旧 v endpoint。

### 10.2 ShortRank：按 Green rank 配置迁移到 Mobile V5

Green 当前 `default_api_configs()["rank"]` 将 `/reading/bookapi/bookmall/cell/change/v1/` 配置为 `sign: "v5"`。其短剧榜 page 调用使用 `tab_type=26` 和对应分页参数。

Open 的 `ShortRank` 使用同一个 `/reading/bookapi/bookmall/cell/change/v1/` endpoint 和 `tab_type=26`。据此新增 `PlaybackShortRankPairs`，保留 Open 已有短剧榜业务字段、游标和 filter_ids，但将设备 query 改用完整 V5 playback profile，并使用既有 `PlaybackV5Signer` 签名 GET。

这次迁移**没有**改动：
- 经典榜单 `RankRows`（其 query 使用 `tab_type=11`，不是 Green 当前 rank page 的同一请求形态）；
- 书城榜单分类 `RankGroups`（仍调用旧 `/bookmall/tab/v`）；
- ShortFilter POST（不同 endpoint / 请求体，需要单独映射）。

新测试检查 V5 profile（包括 ROM version）、Argus/Ladon、Gorgon 零标记、Medusa/Helios，以及 bodyless GET 不携带 Content-Type、X-SS-STUB 和 Content-Encoding。代码及 CI 状态按当前提交实时核验，未完成的移动平台 job 不得标成全绿。

### 10.3 V5 与 VideoTab 路由的待验证差异

- Green 当前播放路线顺序：`videotab → single → dynamic → legacy`；Open 已吸收首选路线顺序，当前为 `videotab → single → multi → legacy`。Open 的 multi 请求与 Green 的 dynamic/legacy 请求 path/body 仍不完全相同，不能宣称路线完全等价。
- Green `play_video_tab` 调用 `sign_mobile_v5(..., body=None)`，即签名 body hash 为 16 字节零值；Open `resolveVideoTab` 为签名传入空字节切片，得到 MD5(empty)，实际 HTTP 仍然不发送 body。两者的 body hash / Gorgon 输入有差异。Open 源码注释称这是刻意区分，故在获得 live contract 证据前不改变。
- Open `PathPlaybackSingle` 当前默认 `device_level=3`，Green 默认 single route 配置为 1；Green single route 的 payload 与 Open 的 `PlaybackSingleBodyFor` 也存在字段差异。不能只抄 Green 的路由顺序而不一并审查 body 和身份生命周期。
- Open V5 与 Green Mobile V5 共用相同的主要 V5 magic/key、process nonce 形态、零风险 flags 和 profile 驱动的设备子消息；仍需继续对照随机数消费顺序、请求 UA、完整 query 顺序及 bodyless GET 行为。
- Green `sign_mobile_v5` 内部即使 body 为 None 也会生成空 body stub / Content-Type，但 `call_dynamic_api_ext` 对 GET 在上网前删除这两个 body-only headers；Open bodyless Mobile V5 GET 直接不生成它们，两者最终 wire header 集合一致。

### 10.4 本次代码落点和验证状态

当前相关实现文件：

- `internal/protocol/sign/request_v3.go` / `request_v3_test.go`
- `internal/protocol/sign/medusa.go`（保留旧 Medusa，同时提供 V3 零标记路径）
- `internal/protocol/playback_v5.go` / `playback_v5_test.go`（ShortRank V5 参数构造）
- `sdk/catalog.go`（Suggest V3）
- `sdk/rank.go`（ShortRank V5）
- `sdk/v5_request.go`（通用 V5 primary/backup 请求器；每个 Host 重新生成签名；custom origin 隔离）
- `sdk/series.go`（统一 `v5BackupRetryable` / `v5RequestFailureClass` 错误分类）
- `sdk/series_v5_internal_test.go`（rank GET / danmaku POST 主备次序、body 和 headers、custom origin、auth non-retry 回归）
- `sdk/danmaku.go`（Danmaku list V5 POST）
- `sdk/danmaku_test.go`（V5 headers 与实际 body stub 回归断言）
- `sdk/catalog_test.go`（V3 Suggest、V5 ShortRank 和 VideoTab route-order wire assertions）
- `sdk/media.go`（VideoTab 首选，single/multi/legacy 保留回退）

本节对应的代码吸收提交包括：V3 初版 `038a823b529a2a5a953a54906a6864b146367173`；ShortRank V5 `4925d6eb1388dffd30c33194f74e0eb64abf6f1d`；VideoTab 优先级及测试 `dab0e95e6cf6a76c1e644f05b9b87aab5527eba3`、`3722d0942425b600a4c6b7655a8637a0167f785d`、`7019d6df5bc45b9fda1aabf32abd9e6fc1d03121`、`8743ba05265c1221c3852c8340a0d91268f65e48`；Danmaku V5 `37a5a9cec8b8715085f9b5350d76ed64a039746a` 与导入清理 `f9c881c0aee1a86d0d2ee362b8e9d64e105803a7`；V3/V5 mobile query 编码 `df90d063f29df1059a4bfab3fc62375efe4a191a`、`3058800f096382370004eded0f3cffb8569f8627`、`fbb499c056598646292cd99fbd953f16d7813426`；rank/danmaku bounded V5 host failover `edd88868e8012f8cf74bbce7acf94bc4001f9d87`、`2898a38b8baada43966469134385b408dc1c40f0`、`418e10cb969924e593f939a5838ae4bd12a4a151`、`74fde146c4050018da697a4fcaa3d49ac8cdf9f8`、`35f9e094d7f753fbfa4ccbecaf7f688a999e6abd`。**本节记录时的最新代码 SHA 为 `35f9e094d7f753fbfa4ccbecaf7f688a999e6abd`**；后续仅文档提交的 SHA 另计。上游依据仍为本文件前述 Green 1.1.7–1.1.10 的固定 commit.

**剩余工作：** 检查最终 HEAD 的 GitHub Actions 全部平台任务；补足 PLAY-01 multi/dynamic 路线矩阵、V5 全字段差异表，以及其他 SignGET/SignPOST endpoint 的逐项映射。ShortRank 与 Danmaku 的本地自动化测试和 CI 不等于红果线上接受；用户最终人工测试前，不发布 v1.0.6。


## 11. Openhongguo endpoint 签名调用清单（2026-12-04）

本清单按 Open 当前 main 的 SDK 调用点梳理。它用于以后新 Core 重新映射接口，不把功能名称相似误当作相同协议。Green 证据以 1.1.10 源码为主；“未找到同路径”只代表当前检查的 Green Core 配置/直接调用里没有匹配证据，不代表服务端永远不支持该接口。

| Open 操作 | Open endpoint / method | Open 当前签名 | Green 对应证据 | 当前决定 |
|---|---|---|---|---|
| Discover 首屏 | `/reading/bookapi/bookmall/tab/v` GET | 通用 SignGET | Feed 直接调用为 `/reading/bookapi/bookmall/tab/v1/` sign_v3 | 保留；路径版本不同 |
| Discover 翻页 | `/reading/bookapi/bookmall/cell/change/v` GET | 通用 SignGET | Feed 直接调用为 `/reading/bookapi/bookmall/cell/change/v1/` sign_v3 | 保留；路径版本不同 |
| Search 主搜索 | `/reading/bookapi/search/tab/v` GET | 通用 SignGET | `Content::app_search` 对 `/search/tab/v1/` 使用 sign_v3；配置表另有 search_tab V5 项 | 保留；路径和配置调用路径存在差异，不能只凭功能名称迁移 |
| Suggest 联想 | `/reading/bookapi/search/suggest/v1/` GET | SignV3GET | `Content::app_suggest` 直接调用使用 sign_v3；配置表同一路径另标 v5 | 已采用高层 suggest() 的 sign_v3 路径；配置化通道冲突仍需 live 验证 |
| ShortRank 短剧榜 | `/reading/bookapi/bookmall/cell/change/v1/` GET，`tab_type=26` | Mobile V5 | Green rank 配置 `sign=v5`，同一路径、同一 tab_type | 已迁移 Mobile V5 |
| RankRows 经典榜单 | `/reading/bookapi/bookmall/cell/change/v1/` GET，`tab_type=11` | 通用 SignGET | Green rank 配置为 V5，但当前配置的业务形态是 `tab_type=26` | 暂缓；同 path 不足以证明同一请求契约 |
| RankGroups 经典分类 | `/reading/bookapi/bookmall/tab/v` GET | 通用 SignGET | Green feed 对应 `/bookmall/tab/v1/` sign_v3 | 保留；路径版本不同 |
| Danmaku 弹幕列表 | `/novel/commentapi/comment/list/{ep}/v1/` POST JSON | Mobile V5 | Green `danmaku_list` 配置同一路径、POST、V5，基础 body 字段一致 | 已迁移 Mobile V5；保留 Open 分页扩展字段 |
| CategoryFront 分类页 | `/reading/bookapi/new_category/front/v1/` GET | 通用 SignGET | 当前 Green 默认配置中未找到同一 endpoint 的明确调用 | 暂缓；需要独立协议证据 |
| CategoryLanding 分类落地页 | `/reading/bookapi/new_category/landing/v1/` GET | 通用 SignGET | 当前 Green 默认配置中未找到同一 endpoint 的明确调用 | 暂缓 |
| SearchCues 搜索占位提示 | `/reading/bookapi/search/cue/v1/` GET | 通用 SignGET | 当前 Green 默认配置中未找到同一 endpoint 的明确调用 | 暂缓 |
| HotSearch 搜索热榜 | `/reading/bookapi/plan/v1/` GET | 通用 SignGET | Green 当前已检查源码中未找到同 path 的签名映射 | 暂缓 |
| NewReleases 新剧预约列表 | `/reading/user/subscribe/list/v1/` GET（Open apiOrigin） | 通用 SignGET | Green `Account::reservations` 使用同 path，但 host 为 `reading.snssdk.com`，query 为 online reservation 结构，并走 sign_v3 | 暂缓；host 与 query 语义不同，不直接套用 |
| Person 用户资料 | `/reading/user/profile/get/v1/` GET | 通用 SignGET | Green `Account::profile` 使用 `/reading/user/info/v1/` 普通 get | 不同 endpoint，保留 |
| Person 用户作品 | `/novel/commentapi/user/profile/{id}/v1` POST JSON | 通用 SignPOST | 当前 Green 默认配置中未找到同路径同 body 的明确调用 | 暂缓 |
| Album 专辑详情 | `/novel/player/album_detail/v1/` POST JSON | 通用 SignPOST | Green `album_videos` 是 `/api/novel/origin/album/get_video_list/v1/` V5，非同一路径 | 不同 endpoint，保留待审计 |
| Plan 推荐 / 系列季 | `/reading/bookapi/plan/v1/` GET | 通用 SignGET | 当前 Green 默认配置中未找到同路径同 query 的明确调用 | 暂缓 |
| ShortFilter 筛选页 | `/reading/distribution/category/landpage/v1/` POST JSON | 通用 SignPOST | 当前 Green 默认配置中未找到同路径同 body 的明确调用 | 暂缓 |
| Detail 单集/批量详情 | `/novel/player/video_detail/v1/`、`/multi_video_detail/player/v1` POST JSON | Mobile V5；窄范围 legacy fallback | Green detail / detail_batch 均配置 V5 | 已迁移 V5 |
| Playback 播放模型 | single / multi / video_tab / legacy | 各路线按其既有签名实现 | Green 1.1.8 起 videotab 优先；路线策略与签名协议分开 | 已将 VideoTab 提为首选；multi/dynamic 的完整契约仍待逐字段比较 |

### 11.1 本清单的解释规则

- **同 path + 同 method + 同请求体形态 + 同调用链**，才是强吸收依据；如果其中任何一项不同，先留在 Pending。
- Green 的 `default_api_configs` 和其高层 `Account::signed` / `call_dynamic_api` 可能提供同路径的不同执行通道（例如 search_suggest）。应把冲突作为发现记录，不能擅自选取对自己有利的一种说法。
- 路由策略和签名机制必须分列：VideoTab 优先是路线策略；V5/sign_v3/Passport 是签名协议。
- 当前已迁移的 Suggest、ShortRank、Danmaku 仍须通过完整 CI 和后续真实服务/客户端测试；自动化回归只证明代码契约与本地行为，不证明上游一定接受。

## 12. 2026-12-04 后续复审与诊断回归

### 上游快照更新

后续再次检查了 Amor5207/lvguo-core：

- 仓库最新提交为 faa878c3c781b830c0781114751e5bb0f8dbbcdc（客户端/宿主 v3.1.13 发布），提交范围是跨季自动连播和 Android TV 弹幕区域等宿主/UI 变更。
- 该提交的 README 仍标注内置 Core 为 1.1.10；本次检查没有从该发布提交发现新的 Core 签名/设备画像协议变更。
- Core 协议复核仍以既有相关提交 d9cf9b510e34c74f2ef2c17338d36f3ffc277a9b 及 1.1.10 的签名实现为基准。不得把 v3.1.13 宿主 UI 改动误记为 Core 协议升级。

### 本轮诊断缺陷与回归测试

复核新增的 V5 主备请求器时发现，sdk/v5_request.go 的请求日志格式包含 method/path/host/attempt/body_bytes，但实参漏掉了 path，使 host 和 attempt 字段错位并产生 %!s(int=...) / %!d(MISSING) 一类诊断噪声。已修正实参顺序，并增加以下自动化回归：

- TestV5RequestWithBackupLogsCorrectAttemptFields：确认 api5 首次请求和 api3 第二次请求分别记录正确的 path、host、attempt 及 body 字节数，且日志中无格式错误标记。
- TestV5RequestWithBackupDoesNotLogFailoverAfterCancellation：底层传输触发 context cancellation 后，只允许一次请求；返回取消错误，不记录无法执行的 failover。

随后也修正了取消时的错误处理：V5 请求在准备切换主机前再次检查 context；若调用已被取消，则直接返回 context 错误，不输出误导性的“准备 failover”日志。

### 验证状态与边界

- 此轮改动提交依次为 0f69681dd92817eb56f92ebca67911e37850d61b（修复日志字段）、f87841ca1f73733acbb27377645c1783fc228796（日志字段测试）、808577b0020544ba72cc1dbe4f498b4e6010e16b（取消后停止 failover）、c28b546c588191b0078a7183063b31de649fcad6（取消回归测试）。
- 截至写本文时，GitHub Checks / Actions 查询尚未返回这些新提交的 CI 记录；因此这些变更目前不能标注为远端 CI 已通过。之前最后一次已确认的全平台 CI 仍是代码 SHA 35f9e094d7f753fbfa4ccbecaf7f688a999e6abd，且当时通过的代码不含本轮日志回归改动。
- 这些测试验证本地 transport/logger 契约，不等于红果线上服务接受签名，也不代替用户最终的真实客户端人工验证。

继续工作时仍按第 11 节逐接口证据矩阵推进：优先补足 PLAY-01 的 multi/dynamic 路线字段对照，并只迁移能同时确认路径、method、请求体和调用链的端点；未有协议证据的旧 SignGET/SignPOST 接口保持待审计，不以猜测做全局替换。

### PLAY-01 路线字段对照的增量结果

复核 Green Core 的 play routes（上游 core source 中的 play_single、play_multi_model、play_video_tab）后，确认 VideoTab 的 signed query 已包含 Green 对应的基础设备画像与以下端点参数：video_id、video_id_type=0、device_level=1、need_all_video_definition=true、need_mp4_align=false、use_os_player=false、video_platform=1024、source=0、from_video_id 空值。

在 dynamic 路线中发现一个可直接对齐的请求体差异：Green 的 MGetVideoModelV2Request 在 biz_param 中额外携带 caller_scene="player"；Open 的 PlaybackV5BodyFor 原本缺少该字段。已将 caller_scene 添加到仅供动态 V5 路线使用的 PlaybackV5BodyFor，并加入 TestPlaybackV5BodyIncludesDynamicPlayerScene，覆盖 caller_scene、dr_scene、mixed_video_id_map、device_level 和 video_platform。旧 legacy 路线仍使用独立的 PlaybackBody 与旧签名，不会被这项修改改变。

对于 single 路线，当前 Open 的请求体与 Green 默认配置仍有差异：Green 的默认 device_level=1、video_platform=3，且 body 字段较少；Open 仍采用本项目既有 native capture 形状（默认 device_level=3，并带 content_type/source 等字段）。没有新的同版本真实请求捕获能消除这个证据冲突，因此保留现状、继续标记待验证，不为了表面对齐而直接改请求体。

本次 dynamic body 修复与测试提交：
- c1811fbc178fb57ff0f73f109c38563ff55dc800 — 补齐 dynamic V5 body 的 caller_scene。
- 762d126d1801bcc36c5d6872e5cb13742f5d4c83 — 增加 dynamic V5 body 字段回归测试。

写入本段时，GitHub Checks / Actions 尚未返回 762d126d1801bcc36c5d6872e5cb13742f5d4c83 的新 CI 记录；后续主线又增加了共享请求器与诊断修复，当前状态见第 12.3 节。

### 12.3 V5 请求器收敛、诊断语义与 GET 头部修复

后续检查在共享 V5 请求路径中继续发现并修正了几个实际问题：

1. **失败原因细分**：`v5RequestFailureClass` 现在区分空响应、调用取消、deadline、传输失败、V5 路由不可用、HTTP 5xx/4xx、认证、限流与业务码 101116；`TestV5RequestFailureClassDistinguishesFailureKinds` 覆盖这些分类。
2. **响应诊断**：共享请求器记录每次响应的 path、host、结果与响应字节数。失败时仅从 `APIError` / `CodeError` 读取真实状态码；成功时记录 `http_status=2xx`，因为当前 `doRaw` API 把第二返回值定义为 cookie map，而不是 HTTP 状态。未知网络错误的状态标为 `unknown`，不会猜造状态码。
3. **详情主备逻辑统一**：`seriesV5Request` 已委托给 `v5RequestWithBackup`。排名 GET、弹幕 POST、详情/批量详情 POST 共用“每个 host 新建 ticket 与签名、主机失败时按白名单条件切换、保留自定义 origin 隔离”的同一请求循环。详情接口旧通用签名 fallback 仍由 `seriesRequest` 在严格条件下单独控制，没有扩大 legacy 回退范围。
4. **无 body GET 的头部约束**：共享请求器仅在 `method=GET` 且 body 为 nil 时防御性移除 `Content-Type`、`x-ss-stub`、`Content-Encoding`。复核当前 `PlaybackV5Signer.Sign` 后确认它只在 body 非 nil 时生成 `Content-Type` / `x-ss-stub`，因此这项移除是未来兼容性保护，而不是本轮已证实的线上错误；回归测试锁定无 body GET 必须不带这些头，POST 仍保留原始 JSON body 与 body 头。

关联代码/测试提交按主线顺序包括：
- `654f33a4d191663b475cb0a0d89ee0448d77733d` — 细化 V5 失败分类。
- `633b448f9e6322c06161abfa55e9b49098ea3cb5` — 失败分类表驱动回归测试。
- `ad4faa2a6945c2175c00fd6d42d134a15002a77c` — 增加响应结果日志；后续修正确认状态来源。
- `1ec2145a19a0440542325eaae2b1e006b1a3e39c` — 扩展响应日志测试。
- `49e3306517bfdce29993f3199f34155ba6e2dbf9` — 详情主备请求委托共享 V5 请求器。
- `e81fe09425ba0b540d51ddce946f170fa8f1d153` — 去除无 body GET 的 body 专用头。
- `c764827d52d0d7dba00156dbb348feda7406e31d` — 从类型化错误读取实际失败状态，避免把 cookie map 当状态码。
- `33f9f60be35d7deebb25717d920e9fa53f9daf10` — 校准响应诊断的成功状态测试。

### 当前提交与 CI 状态

写入第 12.3 节时，最新已观察到的主线代码提交为 `33f9f60be35d7deebb25717d920e9fa53f9daf10`（V5 response diagnostic tests）；后续进展见第 12.4 节。当前 GitHub Actions 工作流是 active，但对这些经连接器写入的后续提交，Checks / Actions 查询仍未出现可核验的新运行。唯一已确认全平台成功的 CI 仍对应旧代码 SHA `35f9e094d7f753fbfa4ccbecaf7f688a999e6abd`，运行链接为 https://github.com/xiaobei206/openhongguo/actions/runs/47197319335。

因此：主线已保存上面代码和回归测试，但这些最新改动仍未被可见的远端 CI 实际执行；本轮不标记 CI PASS，也没有对真实红果 API 或最终客户端做人工验证。继续开发应保持此证据边界，并在可用的 CI 执行结果出现后补录 SHA/结果。

### 12.4 主备策略边界补测与头部约束说明

- 增加了 `TestV5RequestWithBackupDoesNotRetryRateLimit`，把“不因 HTTP 429 / 限流错误切换备用 Host”的规则实际锁进请求循环测试；同一主备测试也检查 bodyless GET 不带 `Content-Type`、`x-ss-stub` 和 `Content-Encoding`。
- 相关测试提交：`e6e534435fe4d4089ac53ce7d9d8e460eeaaa34b`。
- 头部清理的注释已改为防御性描述，明确当前签名器仅为非 nil body 添加 body 专用头：`66473b4423ca0d216a9188c91b9a4642c888921f`。这避免把契约保护误写成已经复现的实际错误。
- 截至本节更新，最新主线提交是 `66473b4423ca0d216a9188c91b9a4642c888921f`；最新一次已确认成功的全平台 CI 仍停留在 `35f9e094d7f753fbfa4ccbecaf7f688a999e6abd`。新提交仍没有可见的 Actions 执行记录，因此状态是“已提交、CI 未验证”，不是 PASS。

### 12.5 VideoTab 瞬时失败的主备回退

复核 `sdk/media.go:resolveVideoTab` 后发现，VideoTab 有自己的 host 顺序（`api5-normal-sinfonlineb` → `api5-normal-sinfonlinea`），但原逻辑只有空响应与 HTTP 404/405 会继续到下一个 host；HTTP 5xx、传输错误或业务码 101116 会提前返回。这与排名、弹幕和详情共享请求器的瞬时失败策略不一致。

已修改为沿用相同的 `v5BackupRetryable` 判定，同时保留 VideoTab 自己的 host 顺序与请求语义：
- 每个 host 都重新生成 V5 签名；签名输入仍是非 nil 的空字节切片（`MD5(empty)`），线上 GET 的 body 仍为 nil，不把两个概念合并。
- 空响应、传输失败、HTTP 5xx、业务码 101116 和 404/405 路由不可用会继续尝试备用 host；调用上下文取消则直接返回 context 错误；认证与限流不触发 host failover。
- 新增 `playback video_tab failover` 诊断行，包含 from/to host 和分类后的失败原因；成功时记录响应字节数，不记录签名头或查询参数。
- 新增 `TestVideoTabRetriesTransientFailureOnBackup`：模拟主机 B 的 502 与主机 A 的 200，检查实际 host 顺序、GET/no-body、episode query、V5 头、备份重新签名，以及 `reason=http_5xx` 日志。

相关原子提交：
- `f44e8dbba6e3b85d5c855022f84726b4528d33f0` — 让 VideoTab 对可重试瞬时故障执行 host failover，并补充诊断。
- `4edc520f7cb31cee1e31a5a782d32ef6d1041f1c` — 补充 502 → 备用 host 成功的自动化回归。

本节更新时，最新主线代码提交为 `4edc520f7cb31cee1e31a5a782d32ef6d1041f1c`。截至查询时，Actions 列表仍只显示最后一次成功运行在 `35f9e094d7f753fbfa4ccbecaf7f688a999e6abd`，没有这些后续提交对应的运行；本轮改动仍标注为“已提交，CI 未验证”。此处只根据源码默认端点和本地模拟 transport 验证回退契约，没有真实红果服务的在线确认。

### 12.6 诊断状态码保真与 VideoTab 回退边界测试

为避免路径级 V5 日志在认证与限流响应上丢失可用的 HTTP 状态，`sdk/client.go:readAnonymous` 现将 HTTP 401/403/429 映射为携带真实 `HTTPStatus` 与通用错误文本的 `APIError`。其 `errors.Is` 行为仍分别对应原来的 `ErrAuthenticationRequired` / `ErrRateLimited`，没有把服务端原文写入该错误的 `Error()` 输出。对业务 JSON 错误，`CodeError.HTTPStatus` 现记录实际 HTTP 状态；字符串形式的认证业务码也返回安全文本的类型化错误并保留状态，因此 HTTP 200 + 业务认证失败不会被误记成未知网络状态。

- `8580404e0e954dec4ea1bc6a0bfb03ef4af5018a` — 认证、限流与业务错误补齐 HTTP 状态。
- `8caf77e989dfb0a0d296e91f88be4e971f041d19` — 更新 `CodeError` 的字段文档。
- `6509bd884eb8f68651163608d438ba8507e4c816` — 覆盖 401/403/429 与 HTTP 200 业务错误的状态码保真和哨兵兼容。
- `f5e159360e60085410f836439d1005364bfb2a98` — 让字符串形式的认证业务码也保留真实状态。
- `e6c78db1835c29960089ade93643cdb2ad420ab5` — 增加字符串认证业务码回归并确认错误文本不回显服务端消息。
- `efac77cdc78c6fc44e1120bf0367c9e9e94e2904` — 认证/限流主备测试断言路径级日志分别显示 HTTP 401/429。
- `d6f5673558c5bbe256bd3655c01277231134a44a` — VideoTab 在 401/429 时不切换 host 的回归测试。

这些提交补充的是可诊断性和回退行为，不改匿名注册标识、签名头内容或业务请求体。最后一次在 GitHub Actions 中可见的完整通过仍是旧代码 SHA `35f9e094d7f753fbfa4ccbecaf7f688a999e6abd`；GitHub Actions 当前没有这些后续提交对应的 run。执行环境不能直接访问 GitHub 源码仓库，因此本轮未声称本地 `go test` / `go vet` 已运行；所有新测试仍须在 CI 实际执行后才能标记通过。

### 12.7 V5 业务错误日志的结构化字段与消息隐私

共享 V5 请求器的失败响应诊断进一步增加了以下字段：`error_class`、`api_code`、`business_code` 和 `business_name`。其中业务名称只来自本地静态映射；日志仍不输出 `CodeError.Message`、请求查询参数或任何签名头。这使 HTTP 200 携带业务码失败时能同时看到实际 HTTP 状态与业务失败分类，而不把服务端文案直接写入日志。

- `8e5ca101a865201416d145e344b7b9e6d08d296c` — 增加安全的 HTTP/API 码与业务码诊断字段。
- `081b198149d571082d86fecfdea40c1029864881` — 增加 HTTP 200 + 业务码 101116 的主备回退日志测试，检查分类、静态名称和不回显服务端消息。
- 这项测试模拟的响应只证明本地错误解析与日志边界；不证明线上会返回相同错误码。

本节写入时，最新已观察到的代码提交为 `081b198149d571082d86fecfdea40c1029864881`；当前可见的 GitHub Actions 仍没有执行这一批后续代码的完整工作流。最近一次通过的全平台测试仍是 `35f9e094d7f753fbfa4ccbecaf7f688a999e6abd`，其后所有新改动保持“已提交、未由 CI 验证”的状态。

### 12.8 当前主线状态复核

- 当前主线 HEAD 为 `532f6daf26ae295c4c3303df034407e97b75efcb`。最近的行为改动仍以第 12.5–12.7 节所列 VideoTab 回退、HTTP 状态保真和结构化错误日志为准；`8c6199c317b903ce9acf64e27c76fbb1b17b9a5e` 只让 VideoTab 的注释准确反映回退边界，`532f6daf26ae295c4c3303df034407e97b75efcb` 则确保业务码日志回归测试在文件中只定义一次。
- 主备请求器与 VideoTab 请求路径现在都把认证/限流视为不切换 host 的错误；只在空响应、传输错误、HTTP 5xx、指定临时业务码或路由不存在时尝试备用 host。各路径的 host 顺序并不相同，尤其 VideoTab 使用 B → A；不应为“复用”而把 VideoTab 改成通用 api5 → api3 路线。
- `sdk/client.go` 对 HTTP 错误与业务 JSON 错误均保留可用的 `HTTPStatus`；诊断日志仅记录错误类型/分类、状态和业务码，不记录 `CodeError.Message`、查询串或签名值。
- 当前最新代码仍没有可见的全平台 CI 运行。唯一确认通过的运行是 [Actions #47197319335](https://github.com/xiaobei206/openhongguo/actions/runs/47197319335)，其代码 SHA 为 `35f9e094d7f753fbfa4ccbecaf7f688a999e6abd`；它不包含本节之后的代码与测试。
- 执行环境不能直接连接 GitHub 克隆仓库，因此本轮没有本地执行 `go test ./...`、`go vet ./...` 或 `gofmt`。不要把源码静态复核等同于编译通过；后续应先让 CI 实际执行当前 SHA，再据结果修复。

### 12.9 本轮最新提交复核（2026-12-04）

截至本次文档同步前，最新代码提交为 `dc467bd851cd0bb224b3cb14ffb10f97f38204d2`；随后本次只更新本审计文件，不改代码。

最近几笔代码提交：
- `6ad79573bfb2feef006562e8e9d52080c38887a4` — 统一 VideoTab attempt 日志里的 host 格式。
- `90d426dacb728c32c8bf84438f519e20348f81fd` — 测试 VideoTab 的 attempt / failover / success 日志顺序。
- `dc467bd851cd0bb224b3cb14ffb10f97f38204d2` — 把 VideoTab 不切换 host 的边界扩展到 HTTP 401/429，以及 HTTP 200 返回业务认证码/限流码四种情况。

静态复核结果：
- `sdk/series_v5_internal_test.go` 当前含 13 个测试函数，文件内未发现重名函数定义。
- HTTP 401、403、429 与业务 JSON 失败现在可通过类型化错误读取 `HTTPStatus`；V5 错误日志记录静态错误分类、API/业务码和本地已知业务名称，不打印原始错误消息。
- VideoTab 继续使用自己的 B → A host 顺序与 `MD5(empty)` 签名输入，实际 GET 不发送 body；瞬时故障会切换，认证/限流不会切换。
- 以上为源码静态复核，不等于 Go 编译成功。

最新 CI 证据没有变化：GitHub Actions 仍只可见代码 SHA `35f9e094d7f753fbfa4ccbecaf7f688a999e6abd` 的完整成功运行；对 `dc467bd851cd0bb224b3cb14ffb10f97f38204d2` 的 combined status 为空，也没有相应新 Actions run。因此不要把最近的代码/测试标成 CI PASS。后续应先解决为什么新 main 提交没有可见 CI 运行，再继续以实际运行结果修复。

### 12.10 错误分类兼容性测试与 CI 当前阻塞

- `96d60fdacbf08822e8389523dbd481a12b7f73b9` 新增断言：HTTP 401/403 仍是不可重试的认证错误；HTTP 429 仍通过原有 `Retryable` 机制标为可重试限流。该测试针对上轮把 HTTP 状态保存在 `APIError` 后可能改变调用方行为的风险。
- `64121efd4eea48f87e5cbf207a7aa950329f055b` 只修正文档注释：`APIError.Code` 也可能是本地规范化的 `auth_required` / `rate_limited` 分类码，不总是直接来自服务端。
- 本次文档同步前最新代码提交为 `96d60fdacbf08822e8389523dbd481a12b7f73b9`。该 SHA 的 combined status 为空；Actions 列表未出现新运行，最新完整成功仍是 `35f9e094d7f753fbfa4ccbecaf7f688a999e6abd`。
- 已确认 `.github/workflows/ci.yml` 状态为 active，且 `main` 未启用分支保护；这不能解释为何最近的提交没有 Actions run。当前可用的 GitHub 连接器只提供工作流读取和部分重跑能力，没有启动新 `workflow_dispatch` 的写接口，所以我无法从此连接器直接为当前 SHA 触发完整工作流。源码通过静态复核，但未编译、未执行本地 Go 测试；最新提交应保持 **CI 未验证** 标记。

### 12.11 VideoTab 错误日志与请求契约收敛

本轮后续把共享 V5 错误日志抽成 `logV5ResponseFailure`，并接入 VideoTab 自己的 B → A host 路线。两处日志现在共享 HTTP 状态、错误类型、错误分类、规范化 API 码、业务码及静态业务名的格式；日志仍不写入服务端原始消息、签名值或请求查询串。记录字段额外带 `route=mobile_v5` 或 `route=video_tab`，便于在聚合日志中区分调用路径。

- `65469924012c1fa802ed786617235bfa66954947` — 抽取共享 V5 结构化错误日志函数。
- `43e21c5d88803b26fee908f2fc51664648c8e298` — VideoTab 接入结构化失败日志。
- `362569a35673fb312951389a1deae73e02e51474` — 测试 VideoTab 502 响应的状态、分类和 route 标签。
- `d0b17edaf927ea70d7dff67e011682c2ce7148d6` — 为 VideoTab 的 HTTP 401/429 与 HTTP 200 业务认证/限流码增加日志分类与隐私断言。
- `e87494e6e9bd3e2d8078848aaaa1700ee348d02c` — 收紧 VideoTab 回退测试：请求必须传 nil body，并校验 playback User-Agent 与 Accept。
- `4575626031c1a87554a0d86d62839555fc22de7c` — 修正诊断测试的换行转义。

最新代码 SHA 为 `4575626031c1a87554a0d86d62839555fc22de7c`。静态复核确认 `sdk/series_v5_internal_test.go` 的 13 个测试函数没有重复定义，且新增 VideoTab 测试锁定了无 body、V5 头、两 host 的重签以及失败诊断顺序。

CI 状态仍未改变：该 SHA 的 combined status 为空，Actions 最新可见完整成功仍是代码 SHA `35f9e094d7f753fbfa4ccbecaf7f688a999e6abd`。工作流 active、当前连接器无法 dispatch；在有实际运行结果之前不标记当前提交通过。

### 12.12 VideoTab 取消与完整 query 字段回归

后续对 VideoTab 的主备测试又补上两个专门断言：
- `e31d4e55c472a2d43250ecbb47575e7eac828d95` — 请求期间取消 context 时只允许一次 transport 调用，返回 `context.Canceled`，不记录 host failover。
- `143893be5aa616e048e5190bd0f2bca614241995` — 修整取消测试的换行转义。
- `9a01a13fe443d3a791f4076fcee80e7bccbe7f2a` — 逐字段校验 VideoTab query：当前 App 版本、共享注册身份、ROM/设备类型、集 ID、`device_level=1`、`need_all_video_definition=true`、`need_mp4_align=false`、`use_os_player=false`、`video_platform=1024`、`source=0`；还特别断言 `from_video_id=` 是显式存在的空 query 项，而非意外省略。

本节更新时，最新代码提交为 `9a01a13fe443d3a791f4076fcee80e7bccbe7f2a`；`sdk/series_v5_internal_test.go` 当前有 14 个测试函数，静态检索未发现重名。测试锁定的是本地请求契约和错误回退，不是上游真实 API 接受签名的证明。

GitHub Checks 对该代码 SHA 仍无状态；最近的全平台成功运行仍对应 `35f9e094d7f753fbfa4ccbecaf7f688a999e6abd`。本地没有仓库 clone 运行环境，所以还未执行本地 `go test ./...` / `go vet ./...`。最新提交保持“已提交、CI 未验证”。

### 12.13 V5 / VideoTab 回退边界继续扩充

- `cac5fe742038d38df66ce252eabb4396f3531de7` 与 `68e2a586ccb31af1b51551132030cf08c558682a` — 成功响应日志也追加 route 标签；共享 V5 记录 `route=mobile_v5`，VideoTab 记录 `route=video_tab`，并统一为 method/path/host/`http_status=2xx`/result/response_bytes。
- `a13a4fd68e440a6a3bc5ac72ea2f631a16f60074`、`f1db530ecb6eb8af7047ab0c2c46346a5ef57311` — 分别补足 VideoTab 与共享 V5 成功日志 route 标签断言。
- `e01fe24ca7d33bd760cbde40291ff9cf657eb48b` — 新增主站传输错误、备用站成功的回归，检查 host 顺序、`transport_error` 分类以及不记录底层原始错误文本。
- `f519b0dae4265e3900b62392053ce113e5a739b8` — 增加 HTTP 400 与业务码 100103 两种参数错误案例，确保不触发 host failover。
- `d1bb3e3c1237944cd1b1d858f6ede50d706f990a` 与 `0221066e9bfd61173052fd57769a6dad22bf29b0` — 覆盖 VideoTab 在 HTTP 404/405 时切到备用 host，并整理测试诊断换行。
- `3f1eb0ced04c480277c0bf1566b2a58e9cf4fc2e` — 断言 404/405 时真实请求顺序为 VideoTab B → A，不仅依靠日志推断。

截至本节更新前，最新代码 SHA 为 `3f1eb0ced04c480277c0bf1566b2a58e9cf4fc2e`；`sdk/series_v5_internal_test.go` 当前有 17 个测试函数，未发现重名。它们分别覆盖 V5 主备的 502/传输错误/空响应/自定义 host 隔离/认证/限流/参数失败/取消，以及 VideoTab 的 502/404/405/认证/限流/取消、完整 query/headers 和诊断边界。

Actions 仍没有当前代码提交的执行记录，最近的全平台成功 SHA 仍为 `35f9e094d7f753fbfa4ccbecaf7f688a999e6abd`。由于当前连接器无法触发工作流且本地无法 clone，新的测试保持“待 CI 实际执行”，不能称为已通过。



### 12.14 v1.0.6 发布闸门与当前阻塞（2026-12-04）

- 提交 `024e1d54fb0af8284ce3cf7a5a614b815f032a2f` 已将根目录 `.release-version` 从 `1.0.5` 改为 `1.0.6`，作为正式发布请求。核验时，Git tag `v1.0.6` 与对应 GitHub Release 均不存在；因此不能把版本号变更描述成已经发布。
- `.github/workflows/prepare-release.yml` 仍存在且状态为 active。正常情况下，`.release-version` 的 main push 会触发发布构建；工作流负责 `make gen`、移动端构建、`make test`、Swift 测试、校验 SwiftPM checksum，并且只有 build job 成功后才会提交各端版本、推送 tag 和创建 Release。
- 当前 GitHub 连接器在该提交之后查询 `workflow_dispatch` / push 运行结果为空；同样没有看到最新代码提交 `3f1eb0ced04c480277c0bf1566b2a58e9cf4fc2e` 的 CI 运行。最近一次确认完整 CI 成功仍为 `35f9e094d7f753fbfa4ccbecaf7f688a999e6abd`（[Actions run #47197319335](https://github.com/xiaobei206/openhongguo/actions/runs/47197319335)）。因此，后续新增测试虽已提交，但不能标记为 CI PASS。
- 本次连接器公开的 GitHub Actions 工具只有读取与重跑已有作业能力，没有启动新的 `workflow_dispatch` 的写操作；本地执行环境也无法解析 `github.com`，不能据此声称本地 Go/多端测试通过。剩余的发布阻塞是：从 GitHub Actions 页面手动运行 **prepare release**，分支选 `main`、版本填 `1.0.6`，并将 `dry_run` 设为 `false`。只有工作流实际构建和测试成功，才会自动生成正式 `v1.0.6` Release。不要只复用 v1.0.5 的资产，也不要将外部 registry 发布视为本次 GitHub Release 的默认步骤。

## 2026-12-04 — Dynamic playback route (implementation checkpoint)

- Reference: `Amor5207/lvguo-core` main `faa878c3c781b830c0781114751e5bb0f8dbbcdc`; see `core/src/upstream/content.rs` (`Content::play`, `play_multi_model`) and `core/src/config.rs` (`default_playback_config`).
- Dynamic route contract: `POST /novel/player/multi_video_model/player/v1/`; gzip body; Mobile V5 digest inputs are the ordered query parameters and the exact compressed body bytes. The path selects the Dynamic endpoint but is not itself included in the V5 digest. Body has `dr_scene=player`, `biz_param.caller_scene=player`, `mixed_video_id_map["1"]=[vid]`; it deliberately omits top-level `video_id` and `content_type`.
- Dynamic response lookup accepts the `data["1"][vid]` group before the established `data["1004"][vid]`, `data["video_model_data"]`, and direct `data[vid]` forms.
- Current OpenHongguo order: `VideoTab → Single → Dynamic → existing Multi compatibility route → Legacy`. The prior Multi route remains intact as a later compatibility attempt and has not been silently redirected to Dynamic.
- Code commits: `b978dad` (request contract), `8a2d0f8` (parser group), `a71e69f` (route coordinator), `310bc46` / `7f4db3e` / `2fe1e19` (request, parser and signing regression tests).
- Verification status at time of writing: source and test commits are on main; exact-SHA Actions verification is pending and must be rechecked from GitHub before claiming CI success. No live service or physical-device playback was performed by this change.
- Licensing: this is an independent implementation of the observed wire contract. No GPL source file was copied and lvguo-core was not added as a runtime dependency.
- Beixiaoguo Core migration checklist: implement Dynamic as an explicit protocol route targeting `/player/v1/`; build the `{"1":[vid]}` mixed map; compute Mobile V5 signatures from the ordered query parameters plus the exact gzipped body (the path is the request target, not a V5 digest input); unwrap `data["1"][vid]`; preserve the failure classifier and total request budget, and keep per-stream KeyMaterial attached to its own stream (do not merge protected results merely because the response envelope matches). Add fake-transport tests for exact URL path, query ordering, gzip/body bytes, Dynamic group parsing, route order, auth/rate-limit terminal errors, cancellation, empty response, malformed model and fallback to legacy. Maintain the platform-neutral API; do not expose Dynamic as a separate public API unless a consumer needs it.
- Core handoff index: `https://github.com/xiaobei206/beixiaoguo-core/blob/main/docs/compatibility/2026-12-04-lvguo-dynamic-playback.md`.

### Dynamic 精确 SHA CI 收口（2026-12-04）

- 最终 Dynamic 代码 SHA：`a79fe13238cbbb1c7a85fca815c6b78c13d1816b`（`style: fix final Dynamic parser test formatting`）。
- GitHub Actions [run #47266167683](https://github.com/xiaobei206/openhongguo/actions/runs/47266167683)：**success**。Go job #144817193424 success；Node job #144817193324 success。该 run 对应精确 SHA `a79fe13`，不把先前失败 run 的状态混为通过。
- 失败/修复历史：#47265405791 gofmt failure → `b77982b`；#47265580752 parser fixture 无可播放 rendition → `3dede0d`；#47265703671 nested fixture gofmt → `a52dee7`；#47265939240 第二个测试 fixture gofmt → `a79fe13`。中间代码差异均在随后的 commits 中修复，最终证据以 #47266167683 为准。
- 当前 OpenHongguo main 文档 HEAD 后续有文档更新；Dynamic code verification remains bound to `a79fe13`, not documentation-only descendants.

- Identity lifecycle difference (follow-up audit): lvguo caches a dedicated `MiniReelDevice` playback identity and can force-refresh/re-register it when a playback route returns an empty response, then retry that route. OpenHongguo currently uses the same persisted anonymous `DeviceProfile` for catalog and playback; its bounded `withFreshDevice` handling rotates the profile on playback `ErrAnonymousLimited` or business code `110001` after the current route sequence has exhausted its fallback attempts. This is an intentional architecture difference in the current release line, not a proven cause of the reported 110001. Do not silently claim identity parity or force lvguo's distinct registration protocol into Open's shared profile model. Core should evaluate a separate playback-identity abstraction only after capturing the exact registration contract and defining bounded lifetime, persistence, invalidation and concurrency semantics.

- V5 signing clarification: both OpenHongguo Go and lvguo Rust signer digest the ordered query string and compressed request body bytes. The Dynamic URL path selects the request endpoint but is not itself included in the V5 digest. Tests/documentation must assert the actual URL path separately from query/body signing inputs.
### Dynamic route integration regression — final code checkpoint

- 新增 `TestResolvePlaybackUsesDynamicAfterSingleRouteUnavailable`，通过假服务器覆盖 `VideoTab 404 → Single 404 → Dynamic success`，断言返回 Dynamic 分组中的可播放 H.264 stream，且 Multi/Legacy 不再被调用。
- Final tested code SHA `baf1f9525033d1828c0c555cbb19cd6e6e446112`；GitHub Actions [run #47266548019](https://github.com/xiaobei206/openhongguo/actions/runs/47266548019) **success**。Go job steps（gofmt、vet、`go test ./...`、nested mobile module tests、WASM vet）全部通过；Node job success。
- 因此，Dynamic request contract/parser 初版 SHA `a79fe13` 的 run #47266167683 和包含完整 resolver route-order fake-server regression 的 SHA `baf1f95` 的 run #47266548019 均通过。OpenHongguo 后续文档提交不改变已验证代码。
- Route identity policy remains distinct from Green: Open's bounded generic anonymous profile rotation happens after the route sequence exhausts on empty playback response (or immediately after playback 110001); Green's dedicated MiniReelDevice can be refreshed at an individual playback route. This is documented as a separate compatibility task, not claimed as fully migrated.

## 2026-12-04 — MiniReel 独立播放身份实现进展与长期吸收清单

- lvguo 参考版本仍以本文件前文记录的 `faa878c3c781b830c0781114751e5bb0f8dbbcdc` 为基准；MiniReel 注册实现参考 `core/src/upstream/content.rs`、`core/src/upstream/device.rs`、`core/src/sign/passport.rs`。
- OpenHongguo Dynamic 路线已有完整请求/解析/路线顺序 fake-server regression，精确代码 SHA `baf1f9525033d1828c0c555cbb19cd6e6e446112` 的 Go/Node CI [#47266548019](https://github.com/xiaobei206/openhongguo/actions/runs/47266548019) 通过。此证据只覆盖 Dynamic，不覆盖之后的 MiniReel 变更。
- MiniReel 新实现已进入 main，当前代码 SHA `a699dc3cb3bab4122cf36d42d9b41de93c7fbbff` 的 Actions [#47281138792](https://github.com/xiaobei206/openhongguo/actions/runs/47281138792) 已通过 Go 与 Node。此前中间 SHA 的失败是格式门禁、测试 endpoint 隔离与测试 fixture 初始化问题；这些修复已在当前成功 SHA 验证。
- 新增独立 `protocol.MiniReelIdentity`、Passport TT envelope、Passport Gorgon、注册响应解包、客户端 2h TTL 缓存与 generation-aware 强制刷新；普通目录仍使用原始持久化 `DeviceProfile`。在空响应/播放业务码 110001 后，当前实现会对播放身份刷新一次并重跑现有播放路线；失败时保留旧 MiniReel identity/共享身份回退，并保留原有 bounded shared-profile reset。
- 为隔离测试环境，`Options.MiniReelRegisterOrigin` 可以显式指定 fake endpoint；当调用方自定义 API/普通注册/激活 origin 且未配置 MiniReel origin 时，不访问生产 MiniReel 主机。这是测试隔离策略，不改变默认生产 origin。
- `ParseRegister` 兼容注册响应的 `device_id_str/install_id_str` 与 `device_id/install_id` 字段，避免 MiniReel 兼容响应因字段别名而被误判为空身份。

### MiniReel 当前成熟度

| 层级 | 状态 |
|---|---|
| 独立协议构造、加密/解密、Gorgon 与响应字段 fixtures | 已写入；`a699dc3` Go/Node CI 通过 |
| Client 注册/激活与播放身份隔离 | 已实现初版；`a699dc3` Go/Node CI 通过 |
| generation-aware TTL/refresh | 已实现初版；TTL、并发刷新和目录隔离专用测试已通过 `a699dc3` Go CI |
| empty body route-local refresh | 当前是播放路线整体 refresh/retry，并非 Green 的严格 route-local retry；后续可在有界预算下改进 |
| 110001 专门刷新 | 已在播放链捕获后刷新 MiniReel 一次；根因未被证明，失败后仍走旧有全局轮换 |
| 真实服务端接受/授权媒体播放 | 未验证 |
| 正式 Release | 尚未发布；正在启动 `v1.0.7` 全平台构建/测试工作流 |

### 进一步值得吸收/持续观察的能力

1. **Endpoint-specific signing/header profile**：VideoTab、Single、Dynamic、Legacy 与 MiniReel 的请求合同必须分开；不能因共用 V5 算法而共用全部 header、query 或 fallback 策略。
2. **错误分类与 host fallback 边界**：认证/限流/取消/签名错误终止；只对已知可恢复的空响应、路由不可用或模型错误回退。VideoTab 自己的 B→A host 顺序不得被泛化覆盖。
3. **播放身份与目录身份分离**：MiniReel 的注册、TTL、EGDI 与刷新不应写回 catalog profile。Green 的强制刷新在并发下可能重复注册，Open 采用 generation-aware 方式改善；需要真实并发测试验证。
4. **Legacy Multi 的独立合同**：Green Legacy Multi 与 Open 现有 Multi compatibility route 不是简单 URL 别名；先有精确 fixture 才决定是否新增 route。
5. **动态 representation / DRM-KeyMaterial 关联**：任何新路线都需保证 stream 与自己的 KeyMaterial 保持绑定，禁止跨 route/representation 错误合并。
6. **统一有界预算**：MiniReel registration、activation、刷新、路线重试与既有 fallback 应有明确总预算/超时，避免每个 helper 各自有界但总调用无界。
7. **结构化隐私诊断**：记录静态 route、HTTP 状态、错误分类与响应长度，不记录设备标识、Cookie、seed、签名值或上游任意消息。
8. **设备/应用 profile drift**：持续检查 App version、OS/device fields、UA、query 与 body 是否一致；协议版本变化应作为 profile 更新，不要散落硬编码。
9. **服务端响应的宽容解析与安全边界**：字段别名、字符串/数值编码、data envelope 与空模型可以兼容；设备 ID 必须严格拒绝空值和零值。
10. **证据分级与 release provenance**：源代码对照、fixture、CI、真实服务与实机分开记录；新机制通过单元测试不等于上游已接受。

下一步门槛：先让最新 MiniReel SHA 的 Go + Node CI 全绿，再增加缓存 TTL/并发刷新、注册/激活 fake-server、110001/empty-body 路线重试和普通目录身份不变的专项测试；随后才评估是否达到下一个 Release 的质量门槛。不得把 MiniReel 目前的初版实现描述成已解决 110001。


## 2026-12-04 follow-up — MiniReel route-local retry completed (release candidate)

- Latest source commit: `d229629f187f47d6e8160d664ee81b3d0b9d175a`. The exact-SHA GitHub Actions run [#47287183240](https://github.com/xiaobei206/openhongguo/actions/runs/47287183240) passed Go and Node. The documentation-only descendant `d3adf12673d5f933ffdfa5324174cd834a8de928` also passed [#47287252060](https://github.com/xiaobei206/openhongguo/actions/runs/47287252060).
- The prior initial integration only refreshed after the entire playback route chain had failed. That gap is now closed: each route (VideoTab, Single, Dynamic, Multi compatibility, and Legacy) can refresh the independent MiniReel identity and retry that same route once after an empty success response or playback business code `110001`. Other errors do not rotate the MiniReel identity.
- V5 routes use one request per attempt while a MiniReel identity is active; the route coordinator owns the one refresh/retry. Shared-profile playback retains its existing bounded same-identity retry. The existing route order remains `VideoTab → Single → Dynamic → Multi compatibility → Legacy`.
- A successful global shared-profile reset now invalidates the independent MiniReel cache. Without that invalidation, the next outer retry could have re-used the same rejected MiniReel identity even after rotating the catalog profile.
- Added integration tests in `sdk/mini_reel_route_test.go`: empty response refreshes and retries Single in place, `110001` refreshes and retries VideoTab in place, and the bounded global rotation path registers a new MiniReel identity after invalidation. Together with the existing TTL, catalog-isolation and concurrent-refresh tests, these passed in Go CI. The tests use a fake API server and a separate fake MiniReel registration server; they are not evidence of live service acceptance.
- The `v1.0.7` changelog is prepared, but `.release-version` remains `1.0.6` until the release workflow is launched. The full macOS build/test, mobile asset packaging, version/tag commit and actual GitHub Release have not yet completed.
- Service-side MiniReel registration acceptance, actual playback success against current upstream, authorized-media continuity, and physical Android/iOS/TV acceptance remain unverified. Do not describe MiniReel as a proven fix for every occurrence of `110001`; it is a bounded recovery layer with the existing shared-device reset as final fallback.

### Updated behavior matrix

| Behavior | State after route-local change |
|---|---|
| Dedicated TT/Passport registration and activation | Implemented independently; fixture/Go tests pass |
| Catalog vs playback identity | Isolated; no playback identity is persisted into catalog profile |
| 2-hour TTL and generation-aware refresh | Implemented and tested |
| Concurrent refresh | Serialized; concurrent test asserts one refresh registration per failed generation |
| Empty response | Refresh MiniReel then retry the same current route once |
| Playback `110001` | Refresh MiniReel then retry the same current route once; if still rejected, existing bounded shared-profile rotation remains |
| Shared reset invalidation | Implemented; integration test covers new MiniReel ID after shared rotation |
| Current upstream/live playback | Pending; fake-server CI does not prove it |


## 2026-12-07 — lvguo-core 1.2.0–1.2.3 增量审计与 HEVC DPB 吸收

### 上游快照

- `Amor5207/lvguo-core` `main` 当前 HEAD：`16355d593d1ee5499a9350c48a579ca4d6950fce`（客户端 v3.2.3）。
- 12 月 6 日 Core 1.2.0（`e554cb4`）：创作者资料与主页、多设备弹幕优选合并、新弹幕处理、DNS/CDN 节点优选、HEVC 元数据兼容等。
- 12 月 7 日 Core 1.2.1（`acc7406`）：推荐流分页去重和曝光过滤参数、Android SDK 等。
- 12 月 7 日 Core 1.2.2（`74a4345`）：详情首集预热默认清晰度改为 1080p，以及 PC/Web 播放卡顿和 GPU 绘制优化。
- 12 月 7 日 Core 1.2.3（`2a976d4`）：HEVC 等级选择增加 VPS DPB 约束，并修复其 Rust CENC MediaServer 对流式分片边界处带内 VPS/SPS 参数集的处理。

### 与 openhongguo 的差异判断

本轮只有 Core 1.2.3 的 DPB 判断与本项目当前实现直接重叠。

此前 `internal/media/hevc.go` 的 `hevcLevelIDFor(width, height)` 只按画面尺寸及保守 60fps 估算选择等级，没有读取 VPS 的 `vps_max_dec_pic_buffering_minus1`。例如 1080p、需要 8 帧 DPB 的片源，不能被降成仅满足 6 帧 DPB 的 Level 4.1；应继续选择可满足 DPB 容量的等级（该例为 Level 5.0）。

本轮在 openhongguo 中独立实现了对应逻辑：

- 根据 HEVC Table A.8 计算候选等级对应的 `MaxDpbSize`，选等级时同时检查像素数、估算像素速率和 VPS 声明的 DPB 帧数。
- 从 `hvcC` 参数集数组提取 VPS，按 RBSP 位流解析 sub-layer ordering 信息和 Exp-Golomb 编码的 DPB 数值；缺少或无法解析 VPS 时按 8 帧作保守处理。
- VPS/SPS 等级字节统一使用逐字节、识别 emulation-prevention byte 的扫描器修正；不改变 MP4 box 长度或媒体样本数据。
- 增加 1080p 6/8 帧、720p 7 帧、VPS 解析和防竞争字节扫描的回归测试。

调用范围已经核实：`internal/media/media.go` 中 `Launcher.Decrypt` 在 FFmpeg 把 CENC MP4 解密到完整文件后调用 `NormalizeHEVCLevelFile`。因此本次修复覆盖 CLI 的解密落盘与元数据归一化路径，不代表实时网络播放管线的流式 chunk 修复。

**未吸收的上游改动：**

- Core 1.2.3 的 `hevc_trailing_split` / pending-chunk 暂存属于上游 Rust MediaServer 在 CENC 流式响应中跨 TCP 分片处理带内参数集的逻辑；本项目当前归一化函数面对的是 FFmpeg 输出的完整 MP4 文件，两者的数据路径不同，不能机械移植。
- Core 1.2.1 推荐流去重参数面向绿果自己的 feed/Home RPC，不等于 openhongguo 现有目录、搜索、榜单接口契约。
- Core 1.2.0 的创作者 API、多设备弹幕、DNS/CDN 调度，以及 1.2.2 的客户端 UI/GPU/预热行为，不属于本次必须同步的 SDK 修复范围。
- 绿果仓库标注 GPL-3.0，而 openhongguo 采用 Apache-2.0。本轮只根据公开协议与 H.265 标准独立实现所需行为，没有把上游 Rust 实现复制进本仓库。

### 本轮提交与发布门禁

- HEVC 实现提交：`a9f7b42d0594550f800a1dd328c9f26cdf29b332`。
- 回归测试提交：`28019e44d7c2649b42380d0faa450ddd6e409e51`。
- 精确测试 SHA 的 CI run：[#47843019235](https://github.com/xiaobei206/openhongguo/actions/runs/47843019235)。记录本节时该 run 仍为 pending；较早实现提交的 run 因后续测试提交触发同组 CI 而未形成最终验收证据。
- release note 已预备在 `bindings/flutter/CHANGELOG.md` 的 `1.0.8` 小节；正式发布开关 `.release-version` 仍为 `1.0.7`。在精确 SHA CI 成功并确认全平台 prepare-release 构建前，不得把 `v1.0.8` 描述为已发布。
- 本轮不改变公开 SDK API、绑定 ABI、签名方案或播放路由；代码 CI、全平台打包、真实上游媒体验收及实际设备播放验收须分别记录，不能互相替代。


## 2026-12-11 — lvguo-core 1.2.4 增量审计与 openhongguo 1.0.9 吸收

### 上游能力与适配边界

- 上游公开 Release `core-v1.2.4`（2026-12-09）增加 App 签名联想与官网公开联想并发融合；官网请求采用 1.5 秒超时、连续失败熔断，结果包含去重后的联想词和短剧卡片。
- Core 1.2.1 的推荐分页协议包括 `client_req_type`、`filter_ids`、`force_filter_ids` 与 `recent_impr_gid`。本项目书城翻页也使用 `/reading/bookapi/bookmall/cell/change/v1/`，因此选择性增加兼容字段、最近曝光过滤和游标持久化，而不是整套合并上游 RPC 或 UI。
- 1.0.8 已独立实现 HEVC VPS DPB 等级修复，本轮不重复移植。PC/Web GPU、电视端 UI、DNS/CDN 调度和 CENC 流式分片处理没有作为本轮 SDK 改动，因为它们对应不同的宿主或媒体数据路径。
- 绿果仓库标注 GPL-3.0，本项目发布线为 Apache-2.0。本轮独立依据公开协议行为及响应形状实现，没有复制上游 Rust 实现。自定义 API origins 的测试/集成默认关闭官网联想源；需要时可以显式设置 `WebSuggestOrigin`。

### 1.0.9 变更记录

- 增加兼容原 `Suggest` 的 `SuggestRich`，融合 App 联想和官网直达短剧卡片；官网请求不发送 SDK 账号凭据，并有 1.5 秒超时、连续失败 3 次后熔断 60 秒、非空结果缓存 120 秒与最多 64 个缓存项。
- 推荐分页支持最近曝光 ID 去重，过滤 ID 数字校验、去重与最多 60 项限制；游标包含过滤 ID，旧 `d1.` 游标因新增字段为可选而继续可读。
- 全平台生成类型、Go 单元测试、Node/React Native/Flutter 测试、移动核心及 Release 构建分别按实际工作流结果验收；源码 CI 不替代真实线上服务行为验收。


## 2026-12-19 — lvguo-core v1.5.0 增量审计与 openhongguo v1.1.4

### 上游基线与核对范围

- 核对时的上游最新发布提交：[`18444f5b9a846f058a4264af429eec64abcd9b70`](https://github.com/Amor5207/lvguo-core/commit/18444f5b9a846f058a4264af429eec64abcd9b70)，发布说明为 `v3.3.6 / core-v1.5.0`，日期为 2026-12-18（UTC）。
- 收藏/追剧人数的上游实现：[`688b71764c7d4c76fc00d89f9557ce9baaa34173`](https://github.com/Amor5207/lvguo-core/commit/688b71764c7d4c76fc00d89f9557ce9baaa34173)。从 `video_data.followed_cnt` 读取数字或数字字符串，缺失、无效或负值归零。
- 红果号作品列表：[`c7f5b307239315b3aa6981c47c36c9421fbe2228`](https://github.com/Amor5207/lvguo-core/commit/c7f5b307239315b3aa6981c47c36c9421fbe2228)；播放路线排序参考：[Core 1.1.8 `1b02b38`](https://github.com/Amor5207/lvguo-core/commit/1b02b38efa2c49045174a863134c60c0ec9d6dbf)。
- 本轮直接对照 `sdk/media.go`、`internal/protocol/parse.go`、`internal/protocol/parse_test.go`、`sdk/model/catalog.go`、`sdk/catalog.go`、`internal/protocol/request.go` 及发布/CI workflow。

### 差异矩阵与处理决定

| 上游能力 | openhongguo 核对结果 | 本轮决定 |
|---|---|---|
| 播放路线优先级 `video_tab → single → dynamic → multi → legacy`，空结果重试及受控回退 | `sdk/media.go` 已有相同路线顺序、主备 host、重试和按错误类型回退；`ParsePlayback` 已支持分组/直接 rendition、dynamic 音视频与备用 URL。最近 v1.1.3 已修复 clear `video_tab` 被旧 `gear_des_key/check_info` 误判为受保护内容。 | 已吸收；不重复改路线。 |
| `detail.collectCount`（`followed_cnt`） | 公共模型已有 `Series.FollowCount` 并映射同一上游字段；差异在 wire 层此前使用严格的 `int64`，数字字符串可能导致整份详情 JSON 解码失败，且未统一钳制负值。 | 在 Go wire parser 中改用现有 `flexInt64` 并将负值归零；加入数字、数字字符串、负值、无效字符串、null、缺失 6 种回归用例。未新增重复的公共字段。 |
| `user.works` 与 `cast.userId` | 已有 `Person` / `WorkPage` / `Work` 模型、主页/作品响应解析及对应请求体和 SDK 接口。 | 已吸收；本轮不重复实现。 |
| `videoTypePreferences`（`home` / `foryou`） | 上游该选项面向 Core 的账号级推荐首页/推荐流与初始化配置。当前 `openhongguo.Discover` 是匿名书城 `bookmall/tab` 流程，并非同一路由或账户会话。 | 当前不迁移，避免把未知参数塞入不匹配的 endpoint；须先确认本项目确实实现相应首页推荐接口及上游参数契约。 |
| 原生 MP4 无损合并、`+faststart`、低内存流式重封装与合并进度 | 这是上游下载器及本地文件任务的 Core 能力；本项目的对应核心职责是 SDK 片库读取、播放地址解析及绑定，没有同等的多集本地下载/合并任务接口。上游仓库标注 GPL-3.0，本仓库为 Apache-2.0。 | 本轮不移植 Rust 实现，也不凭空引入下载器子系统；若未来加入本地多集 MP4 合并，应另立接口、测试和许可证审查。 |
| 电视端续播、详情 UI、海报角标及弹幕设置 | 属于上游宿主应用 UI，而非 Go SDK 协议核心。 | 不适用于本仓库本轮。 |

### 实现与验证记录

- 本轮修改 `internal/protocol/parse.go`：`wireSeriesData.FollowCnt` 改用既有宽容整数解析类型，`parseSeriesPayload` 将负计数钳制为 0；未改变 DRM/内容密钥、签名算法、请求身份或播放路由。
- 本轮在 `internal/protocol/parse_test.go` 增加 6 种 `followed_cnt` JSON 形态的解析回归测试。
- 源码变更：[`68dce5d309d0d4f157c426c0093e22667d587687`](https://github.com/xiaobei206/openhongguo/commit/68dce5d309d0d4f157c426c0093e22667d587687)；回归测试变更：[`3aaf5ebf68eff9c0088283cfd3168b215e1815a8`](https://github.com/xiaobei206/openhongguo/commit/3aaf5ebf68eff9c0088283cfd3168b215e1815a8)；格式修正：[`40f4ce4d39363862a61a58214d05f211ad419648`](https://github.com/xiaobei206/openhongguo/commit/40f4ce4d39363862a61a58214d05f211ad419648)。
- GitHub Actions `ci` run [#249](https://github.com/xiaobei206/openhongguo/actions/runs/50501120533) 已成功：生成的 SDK 类型/文档检查、Go 格式检查、`go vet ./...`、`go test ./...`、嵌套移动端 Go 模块测试、WASM `vet`、Node build/test/pack 及 signer 编译均通过。
- 该 CI 是源码与自动化测试证据，不代表真实上游服务、特定媒体或实机播放已验证成功；v1.1.4 的全平台 Release workflow 仍是正式发布门禁。
