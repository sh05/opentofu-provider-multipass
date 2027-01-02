# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Fixed
- Instances are saved to state right after launch, so a later failure during creation (e.g. an invalid mount source) no longer leaves an untracked VM behind
- The first apply after `import` no longer replaces the instance: launch-time attributes are recorded with a warning, and `cpu`/`memory`/`disk` are only changed if they differ from the actual values
- Resizing a `Suspended` instance, or changing it to `Stopped`, now resumes it first instead of failing
- A failed resize now restores the previous power state instead of leaving the instance stopped

### Changed
- The mount example uses a directory under the home directory, because Multipass on macOS may deny access to directories under `/tmp`

## [0.1.0] - 2027-01-02

### Added
- `multipass_instance` resource supporting CRUD, `ImportState`, `timeouts` block, `release`, and `image_hash`
- Inline cloud-init user-data support via `cloud_init_content` (`--cloud-init -` stdin)
- Volume mounts (`mounts`) with in-place add/modify/remove via `multipass mount`/`umount` and drift detection
- Network configuration (`networks` and `bridged`) on instance launch
- `multipass_networks` data source listing available host network interfaces
- Power state management (`desired_state`: `Running`, `Stopped`, `Suspended`)
- In-place CPU/memory updates and disk expansion via `multipass set local.<name>.<key>=<value>`
- `multipass_instance` data source for querying a single instance or listing all instances
- Plugin Framework schema validators matching Multipass CLI constraints
- Mocked unit test suite using injectable `CommandRunner` and `TF_ACC=1` isolation for acceptance tests
- GitHub Actions CI (`ci.yml`), GoReleaser v2 release workflow (`release.yml`), `.golangci.yml` v2, `terraform-registry-manifest.json`, and generated `docs/`

### Fixed
- Eliminated stdout pollution (`fmt.Printf` replaced with `tflog`), propagated `context.Context` to CLI calls, surfaced stderr with `ErrInstanceNotFound` drift detection, backfilled `GetInstance` name, switched purge deletion to scoped `multipass delete --purge <name>`, and rejected non-positive launch timeouts
- Fixed `Optional` vs `Computed` unknown-value crashes, empty `ipv4` list handling, `timeouts` block syntax, `Update` unknown state handling, and `ImportState` attribute restoration
- Removed accidentally committed arm64 binary and aligned OpenTofu plugin binary/archive/mirror naming (`terraform-provider-multipass` and `~/.terraform.d/plugins/...`)

[Unreleased]: https://github.com/sh05/terraform-provider-multipass/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/sh05/terraform-provider-multipass/releases/tag/v0.1.0
