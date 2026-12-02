## 1.0.3

- Add the single-episode `video_tab/video_model/v1/` endpoint as a compatibility fallback after the native single and multi-model POST routes, retaining the legacy fallback.
- Reuse one persisted device profile across video_tab and POST playback requests instead of mixing one anonymous identity with hard-coded handset metadata; keep the verified V5 signature implementation unchanged.
- Read `fallback_api` from V5 playback models and retry the upstream's four compatible-codec query variants plus the unmodified fallback URL, preferring H.264 over HEVC for matching definitions; reject ByteVC2/VVC-only models so route fallback can continue instead of returning an audio-only stream. Add `Playback.SelectCompatible` for callers that want to prefer AVC/H.264.
- Normalize over-declared HEVC level metadata in decrypted MP4 files, synchronizing `hvcC`, VPS and SPS without changing atom sizes or media sample bytes.
- Add regression tests for route profile consistency, AVC selection, and HEVC metadata patching.

## 1.0.2

- Match the captured native single-episode playback request: include `content_type` and the complete `biz_param` fields, using the episode type learned from series detail.
- Align V5 signatures with the latest verified clean-device profile: clear X-Gorgon and X-Medusa risk flags, use the matching SDK code, and populate the Argus device block from the active device model.
- Unify playback request metadata with the captured App flow: native `tt-ok` User-Agent, `rom_version`, request-ticket and SDK headers, plus server-issued store-region headers.
- Keep playback content-type and device-level overrides available through `PlaybackOptions`, while retaining conservative compatibility settings on the multi-model fallback.
- Add regression tests for the captured request body, content-type propagation, device profile and clean V5 signature flags.

## 1.0.1

- Use real X-Argus and X-Ladon envelopes in the V5 mobile playback signer instead of four-byte timestamp placeholders.
- Prefer the single-episode `/novel/player/video_model/v1/` request with the matching `video_id` body and mobile defaults.
- Keep the existing multi-model, `video_tab`, and legacy routes as fallbacks; retry empty responses without immediately replacing the anonymous device identity.
- Add regression tests for signature envelope structure, single-route request shape, and playback fallback behavior.

## 1.0.0

- 见 [v1.0.0 的发布说明](https://github.com/xiaobei206/openhongguo/releases/tag/v1.0.0)。

## 0.4.0

- 新增选项 `signerUrl` 和 `signerToken`（Go 是 `SignerURL`、`SignerToken`），可以把请求签名交给 openhongguo-signer 签名服务。不设时仍用内置签名。签名服务不可用时返回 `SIGNER_UNAVAILABLE`，错误信息带有签名服务给出的原因，不会回退到内置签名。命令行工具用环境变量 `OHG_SIGNER_URL` 和 `OHG_SIGNER_TOKEN`。
- 新增签名服务 openhongguo-signer（仓库的 `signer/` 目录）：在 unidbg 里运行 App 自带的签名库，通过 HTTP 提供签名。镜像发布在 Docker Hub 的 `beilunyang/openhongguo-signer`。

## 0.3.1

- 播放改走 V5 取址接口，请求参数和签名与 7.4.3.32 版客户端一致。0.3.0 取播放模型失败的问题在这一版修复。
- 读取演员作品时先取作品页的 tab 列表，再按「剧作」tab 请求。不同设备的 tab 编号不同，0.3.0 在部分设备上会得到空列表。
- 搜索联想的关键词参数改为 `q`，与客户端一致。

## 0.3.0

- 播放请求带上真正的 Argus/Ladon 签名。服务端从 2026-11-10 起校验这两个签名，0.2.0 取播放模型会得到空结果。
- 新增 `listDanmaku`，按播放时间分页读取一集的弹幕；可以用 `startMs` 从指定的播放位置读起。

## 0.2.0

- 设备被拒或播放返回空结果时，客户端自动换一台新的匿名设备并重试这次调用。新选项 `deviceResets` 设置一次调用最多换几台设备，默认 2，0 表示关闭。

## 0.1.0

- 第一个版本。
