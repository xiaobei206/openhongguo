## 1.1.5

- Accept hot-search `lynx_data` as the existing JSON string/array format, a single cell object, or a common object wrapper.
- Preserve hot-search board/topic extraction when a ranking board is returned directly instead of nested in `cell_data`.
- Add regression coverage for object containers, direct boards, and wrapped cell lists; no public SDK API or mobile binding ABI changes.

## 1.1.4

- Accept numeric and string-encoded `followed_cnt` values in series details; clamp negative values and treat missing, null, or invalid optional counts as zero instead of failing the entire response parse.
- Add regression coverage for numeric, numeric-string, negative, invalid-string, null, and missing count forms.
- No public SDK API/ABI, signature, playback-route, or protected-media key-handling changes.

## 1.1.3

- Fix false-positive DRM detection for clear video_tab renditions that carry legacy `gear_des_key` or `check_info` metadata without explicit encryption markers.
- Add a regression test; explicit encryption markers and protected-media key handling remain unchanged.

## 1.1.2

- Improve tolerance for JSON-encoded playback model/group objects and metadata, including string-encoded `video_meta` and numeric fields.
- Parse array/object forms of `video_list` and URL candidate lists, and retain the existing primary/backup URL contract.
- Add regression tests for wrapped episode responses and backup URL list variants. Existing protected-media key handling is unchanged.

## 1.1.1

- 见 [v1.1.1 的发布说明](https://github.com/xiaobei206/openhongguo/releases/tag/v1.1.1)。

## 1.1.0

- 见 [v1.1.0 的发布说明](https://github.com/xiaobei206/openhongguo/releases/tag/v1.1.0)。

## 1.0.9

- Add `SuggestRich`, which merges native signed search suggestions with public website short-drama cards, de-duplicates results, and uses bounded timeout/circuit-breaker/cache behavior; the existing `Suggest` API remains compatible.
- Align recommendation feed pagination with recent-impression filtering: optional `FilterIDs`, `filter_ids` / `force_filter_ids` / `recent_impr_gid`, refresh-versus-load-more request type, and cursor-persisted exclusion IDs.
- Preserve backwards compatibility for old discovery cursors and retain the independently implemented HEVC DPB fix from 1.0.8.

## 1.0.8

- Respect the HEVC VPS decoded-picture-buffer requirement when normalizing MP4 levels. Choose a level that satisfies both picture size/frame-rate limits and the stream's declared DPB capacity, avoiding an invalid downgrade of 1080p streams that require eight reference frames.
- Parse VPS data from the hvcC parameter-set arrays, use a conservative fallback when the VPS is absent or malformed, and patch VPS/SPS level bytes with an emulation-prevention-aware scanner without changing MP4 box or sample sizes.
- Add regression coverage for six- versus eight-frame 1080p requirements, seven-frame 720p requirements, VPS Exp-Golomb parsing, malformed VPS input, and RBSP emulation-prevention bytes.
- No public SDK API, binding ABI, signing, or playback-route changes.

## 1.0.7

- Add an independent MiniReel playback identity with a dedicated Passport-style registration request, response envelope parsing, and best-effort activation; keep the catalog device profile and persistence untouched.
- Cache the playback identity for two hours and serialize refreshes by identity generation so concurrent playback failures do not register duplicate identities.
- On an empty playback response or playback business code 110001, refresh the MiniReel identity and retry the current route once before using the existing bounded shared-device fallback.
- Invalidate the cached playback identity after a successful shared-device reset, so the next playback attempt cannot silently reuse the identity that just failed.
- Add fake-server coverage for TTL and catalog isolation, concurrent refresh, route-local empty-response retry, 110001 retry, and the final bounded shared-device reset path. Dynamic remains ahead of the original Multi and Legacy compatibility fallbacks.

## 1.0.6

- Align series-detail, short-ranking, and danmaku requests with the mapped native V5 signing and request metadata. Keep V3 signing scoped to the verified suggest route.
- Prefer the VideoTab playback route and apply bounded fallback for transient transport/server failures and unavailable routes. Re-sign each host attempt, and do not switch hosts on authentication, rate-limit, invalid-parameter, or cancelled requests.
- Preserve HTTP status in typed errors and add structured, privacy-safe diagnostics for playback attempts, route selection, and API/business error classifications without logging raw server messages or sensitive request values.
- Expand regression coverage for request-body/query/header parity, route ordering and failover, authentication/rate-limit boundaries, cancellation, and diagnostic privacy.

## 1.0.5

- Serialize lazy anonymous-profile initialization so concurrent first requests share one registration instead of racing to overwrite the persisted profile.
- Make manual and automatic profile replacement failure-safe: if registering or saving a replacement profile fails, restore the previous usable profile rather than leaving storage empty or broken.
- Preserve the existing bounded recovery behavior controlled by `deviceResets`, including playback-only handling of business code `110001`.
- Add regression coverage for failed manual reset preserving the previous profile and for the profile-loading/reset synchronization.

## 1.0.4

- Treat playback business code 110001 (HTTP 200, “未知异常” / “unknown error”) as an anonymous-profile rejection for playback only; rotate the persisted anonymous profile and retry within the existing `deviceResets` limit.
- Keep 110001 on non-playback catalogue APIs unchanged, avoiding broad code-based identity resets across unrelated endpoints.
- Add regression coverage for a blocked first profile, bounded identity rotation, disabled recovery, and non-playback code 110001.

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

- Establish the first independently maintained v1.0 release line for this repository. This tag is the fork's own baseline and does not correspond to, or follow, the upstream project's release numbering.
- Ship the shared Go SDK core and bindings for Node.js, Android/Kotlin, Swift (iOS/macOS), React Native, and Flutter, together with the `ohg` command-line tool.
- Provide anonymous catalogue discovery and search, series and episode details, playback resolution, danmaku, and content-key APIs, with typed errors, pagination, retry/timeout controls, and configurable anonymous-profile storage.
- Publish this repository's platform assets through GitHub Releases, including the Android AAR, Swift XCFramework, native binding libraries, CLI archives, and SHA-256 checksums.
- Upgrade guidance: point Swift Package Manager clients to `https://github.com/xiaobei206/openhongguo` and use the Android AAR attached to this repository's Release. Go clients retain the existing `github.com/beilunyang/openhongguo` import path; use a `replace` directive to select this fork's release. Third-party package registries remain separate and are not automatically updated by this GitHub Release.

## 0.4.0

- 新增选项 `signerUrl` 和 `signerToken`（Go 是 `SignerURL`、`SignerToken`），可以把请求签名交给 openhongguo-signer 签名服务。不设时仍用内置的签名。签名服务不可用时返回 `SIGNER_UNAVAILABLE`，错误信息带有签名服务给出的原因，不会回退到内置签名。命令行工具用环境变量 `OHG_SIGNER_URL` 和 `OHG_SIGNER_TOKEN`。
- 新增签名服务 openhongguo-signer（仓库的 `signer/` 目录）：在 unidbg 里运行 App 自带的签名库，通过 HTTP 提供签名。镜像发布在 Docker Hub 的 `beilunyang/openhongguo-signer`。
