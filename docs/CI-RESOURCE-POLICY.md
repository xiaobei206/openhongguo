# GitHub Actions resource policy

The repository uses two CI tiers so ordinary atomic commits do not repeatedly
start every language toolchain, an Android emulator, and a macOS runner.

## Routine CI

`.github/workflows/ci.yml` runs on pushes to `main` and pull requests only
when shared Go, Node.js binding, protocol test data, or the nested mobile Go
core changes. It runs:

- SDK generation, Go formatting, vet, and unit tests;
- the nested mobile Go module's vet and unit tests;
- Node.js 22 build, tests, and package dry-run.

It intentionally does not launch the Android emulator, Xcode/macOS build,
Flutter toolchain, or React Native dependency install on every shared-core
commit.

## Extended validation

Use the **full validation** workflow manually before a release, after changes
to the corresponding binding, or when investigating a platform regression.
It checks Node.js 20/22, React Native, Flutter, and the nested mobile Go core.
The `mobile_platforms` input defaults to false; enable it only when Android
emulator and iOS/macOS builds are needed.

The release preparation workflow remains the release gate. It intentionally
builds the native Android/iOS artifacts and runs the release test suite before
creating a tag and GitHub Release. This expensive work should happen once per
release, not once per small commit.

## Live contract

The live external-service contract check now runs weekly instead of daily.
Use its manual dispatch only for an explicitly authorized verification after
a relevant upstream protocol change. Keep the test's request scope narrow and
avoid using it as a high-frequency polling job.

## Commit cadence

The routine CI workflow cancels an older in-progress run for the same ref.
This saves runner time, but repeatedly pushing one tiny commit at a time can
still create many short-lived workflow runs. Batch related atomic code edits
into a small number of logical pushes while preserving reviewable commits.
