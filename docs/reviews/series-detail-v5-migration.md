# Player detail V5 migration

Date: 2026-12-04

## Scope

Move `GetSeries`, `ListEpisodes` (through `GetSeries`'s internal detail path), and `GetSeriesBatch` to the mobile V5 request signer already used by the playback model routes.

This is an endpoint-specific change. The generic `SignGET` / `SignPOST` implementation remains unchanged for catalogue and other non-player APIs.

## Wire contract

- Single detail: `POST /novel/player/video_detail/v1/`.
- Batch detail: `POST /novel/player/multi_video_detail/player/v1`.
- The request body remains the existing uncompressed JSON from `SeriesBody` / `SeriesBatchBody`; it is signed as the exact transmitted byte sequence. The single body retains `series_id` and the existing detail `biz_param`; the batch body retains comma-joined `series_id`, `dr_scene=player`, and its existing `biz_param`.
- The signed query reuses `PlaybackV5Pairs`, including the registered anonymous profile's device IDs, channel, device model, OS fields, ROM version and optional `klink_egdi`.
- The request uses the matching 7.4.3.32 playback User-Agent and the complete V5 header set from `PlaybackV5Signer`. It does not set `Content-Encoding: gzip`.

## Host and compatibility policy

- The configured/default primary API origin is tried first.
- Only when using the built-in production origin, eligible transient failures may try `api3-normal-sinfonlinea.fqnovel.com` second. A custom `APIOrigin` remains isolated to that origin.
- Host failover is bounded to one backup attempt and is limited to empty responses, transport/5xx failures, and service code 101116. Authentication and rate-limit failures are not retried against another host.
- The previous generic request signature is retained only as a compatibility fallback after an empty response, unsupported route (404/405), or service code 101116. It is no longer the default detail request.

## Regression coverage

- Verify V5 query profile, parameter ordering, native User-Agent, security headers, exact body bytes, and the absence of gzip on single and batch details.
- Verify primary-first host failover and custom-origin isolation.
- Verify that the legacy signature is only used after empty V5 responses.

The SDK CI result is recorded after the commit's workflow completes. Real upstream availability and live detail responses still require an application-side check; deterministic tests cannot prove the upstream service currently accepts every anonymous profile.
