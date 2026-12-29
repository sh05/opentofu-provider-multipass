# OpenTofu Provider for Multipass

An OpenTofu provider for managing Ubuntu virtual machines using [Canonical Multipass](https://multipass.run/).

Multipass is a lightweight VM manager for Linux, Windows and macOS that allows you to quickly create and manage Ubuntu instances.

## ⚠️ Important Notice

**This project was primarily generated using Claude Code AI assistance. The maintainer (sh05) has not been able to conduct sufficient review of all generated code. Please use this provider at your own risk and thoroughly test it in your environment before using in production. The maintainer cannot take responsibility for any issues or problems that may arise from using this provider.**

## Features

✅ **Implemented**
- 🚀 Create, read, update, delete Multipass instances
- 📊 Query existing instances, list all instances, and list host networks (`data.multipass_networks`)
- ⚙️ Configure CPU, memory, disk, and Ubuntu image versions (in-place CPU/memory resize and disk expansion)
- 🔧 Cloud-init support via file/URL (`cloud_init`) or inline YAML stdin (`cloud_init_content`)
- 💾 Volume mounting (`mounts`) with in-place add/modify/remove and unmount drift detection
- 🌐 Network configuration (`networks` and `bridged`)
- 🔋 Power state management (`desired_state`: `Running`, `Stopped`, `Suspended`)
- 📋 Import existing instances into OpenTofu state
- 🧪 Mocked unit tests and `TF_ACC=1` acceptance test suite

🔄 **Future Enhancements** (see [Roadmap](#roadmap))
- Port forwarding management
- Snapshot management
- Exec operations for running commands

## Installation

### From OpenTofu Registry (Coming Soon)

Once published to the OpenTofu Registry, you can use the provider directly in your OpenTofu configuration:

```hcl
terraform {
  required_providers {
    multipass = {
      source  = "registry.opentofu.org/sh05/multipass"
      version = "~> 0.1.0"
    }
  }
}
```

### Local Development

1. Clone the repository:
```bash
git clone https://github.com/sh05/terraform-provider-multipass
cd terraform-provider-multipass
```

2. Build and install the provider locally:
```bash
make install-local
```

This installs the provider binary (`terraform-provider-multipass`) to `~/.terraform.d/plugins/registry.opentofu.org/sh05/multipass/0.1.0/<os>_<arch>/`, which OpenTofu automatically discovers as a local filesystem mirror.

For active development without reinstalling on every change, you can also configure `dev_overrides` in `~/.tofurc`:

```hcl
provider_installation {
  dev_overrides {
    "registry.opentofu.org/sh05/multipass" = "/path/to/repo"
  }
  direct {}
}
```

## Usage

### Basic Example

```hcl
terraform {
  required_providers {
    multipass = {
      source  = "registry.opentofu.org/sh05/multipass"
      version = "~> 0.1.0"
    }
  }
}

provider "multipass" {
  # Optional: specify path to multipass binary if not in PATH
  # binary_path = "/usr/local/bin/multipass"
}

# Create a basic Ubuntu instance
resource "multipass_instance" "example" {
  name   = "my-ubuntu-vm"
  image  = "22.04"
  cpu    = "2"
  memory = "2G"
  disk   = "10G"
  
  # Optional: Configure timeouts
  timeouts {
    create = "20m"  # Allow up to 20 minutes for instance creation
    delete = "5m"   # Allow up to 5 minutes for deletion
  }
}

# Get information about the instance
data "multipass_instance" "example" {
  name = multipass_instance.example.name
}

# List all instances
data "multipass_instance" "all" {}

# Output instance information
output "instance_ip" {
  value = data.multipass_instance.example.instance.ipv4
}

output "instance_state" {
  value = data.multipass_instance.example.instance.state
}
```

### Advanced Example with Cloud-Init

```hcl
resource "multipass_instance" "web_server" {
  name       = "web-server"
  image      = "22.04"
  cpu        = "2"
  memory     = "4G"
  disk       = "20G"
  cloud_init = "./cloud-init.yaml"
}
```

Create a `cloud-init.yaml` file:
```yaml
#cloud-config
packages:
  - nginx
  - git

runcmd:
  - systemctl enable nginx
  - systemctl start nginx
```

## Resources and Data Sources

### Resources

#### `multipass_instance`

Manages a Multipass Ubuntu instance.

**Arguments:**
- `name` (Required) - Instance name (1-63 chars, starts with a letter, ends with alphanumeric, letters/digits/hyphens only)
- `image` (Optional) - Ubuntu image (e.g., "22.04", "24.04"; defaults to latest LTS via Multipass)
- `cpu` (Optional) - Number of CPUs (positive integer, minimum: 1; updated in place, stops/restores VM if needed)
- `memory` (Optional) - Memory allocation (e.g., "1G", "512M", "1.5G"; minimum: 512M; updated in place, stops/restores VM if needed)
- `disk` (Optional) - Disk space (e.g., "5G", "10G"; minimum: 1G; expansions applied in place, shrinking replaces VM)
- `cloud_init` (Optional) - Path or URL to cloud-init configuration file (conflicts with `cloud_init_content`)
- `cloud_init_content` (Optional) - Inline cloud-init user-data YAML passed via `--cloud-init -` stdin (conflicts with `cloud_init`)
- `bridged` (Optional) - Attach instance to the configured bridged network (`--bridged`)
- `networks` (Optional) - List of additional network interfaces (`name`, optional `mode`: `auto`/`manual`, optional `mac`)
- `mounts` (Optional) - Set of host directory mounts (`source`, `target`, optional `type`: `classic`/`native`, optional `uid_map`, `gid_map`), managed in place
- `desired_state` (Optional) - Desired power state (`Running`, `Stopped`, or `Suspended`)
- `timeouts` (Optional) - Timeout configuration block
  - `create` (Optional) - Timeout for instance creation (default: 15 minutes)
  - `read` (Optional) - Timeout for instance reads (default: 5 minutes)
  - `update` (Optional) - Timeout for instance updates (default: 10 minutes)
  - `delete` (Optional) - Timeout for instance deletion (default: 10 minutes)

**Attributes:**
- `id` - Instance identifier (same as name)
- `state` - Current instance state
- `release` - Ubuntu release running on the instance
- `image_hash` - Hash of the image used to launch the instance
- `ipv4` - List of IPv4 addresses assigned to the instance

### Data Sources

#### `multipass_instance`

Queries information about Multipass instances.

**Arguments:**
- `name` (Optional) - Specific instance name. If not provided, lists all instances.

**Attributes:**
- `instance` - Single instance information (when `name` is provided)
- `instances` - List of all instances (when `name` is not provided)

#### `multipass_networks`

Lists host network devices available for Multipass instances (`multipass networks`).

**Attributes:**
- `id` - Static identifier (`"networks"`)
- `networks` - List of host network devices (`name`, `type`, `description`)

## Development

### Prerequisites

- Go 1.23 or later
- OpenTofu 1.6+ (or Terraform 1.0+)
- Multipass installed and accessible in PATH

### Building

```bash
# Install dependencies
make deps

# Build the provider
make build

# Run tests
make test

# Run acceptance tests (requires Multipass)
make testacc

# Install locally for development
make install-local
```

### Testing

```bash
# Unit tests
go test ./...

# Acceptance tests (requires TF_ACC=1 and Multipass)
TF_ACC=1 go test ./... -v

# Test with specific instance
cd examples/complete-examples/vm-info-output
tofu init
tofu plan
tofu apply
```

## Architecture

The provider is built using the modern [Terraform Plugin Framework](https://developer.hashicorp.com/terraform/plugin/framework) (compatible with OpenTofu) and follows these patterns:

- **Provider**: Main provider configuration and client initialization
- **Resources**: CRUD operations for Multipass instances
- **Data Sources**: Read-only queries for existing instances
- **Client**: Go wrapper around the Multipass CLI
- **Testing**: Comprehensive unit and acceptance tests

## Roadmap

### Version 0.1.0 (Current)
- [x] Instance CRUD, Import, and `timeouts` block
- [x] `multipass_instance` and `multipass_networks` data sources
- [x] Schema validators matching Multipass CLI constraints
- [x] Inline `cloud_init_content` (`--cloud-init -` stdin)
- [x] Volume mounting (`mounts`) with in-place updates and drift detection
- [x] Network configuration (`networks`, `bridged`)
- [x] Power state management (`desired_state`) and in-place CPU/memory/disk resizing
- [x] Mocked unit tests, `TF_ACC=1` isolation, GitHub Actions CI & GoReleaser v2 release workflow

### Version 0.2.0
- [ ] Port forwarding management
- [ ] Snapshot management (`multipass snapshot` commands)
- [ ] Exec operations for running commands
- [ ] Expanded acceptance test coverage

### Version 1.0.0
- [ ] Production readiness
- [ ] Complete Multipass API coverage
- [ ] Enhanced documentation and examples
- [ ] Performance optimizations
- [ ] Security hardening

## Contributing

1. Fork the repository
2. Create a feature branch (`git checkout -b feature/amazing-feature`)
3. Make your changes and add tests
4. Run the test suite (`make test`)
5. Update the [CHANGELOG.md](CHANGELOG.md) with your changes
6. Commit your changes (`git commit -m 'Add amazing feature'`)
7. Push to the branch (`git push origin feature/amazing-feature`)
8. Open a Pull Request

### Release Process

This project uses [GoReleaser](https://goreleaser.com/) v2 and GitHub Actions (`.github/workflows/release.yml`) for automated releases:

1. Configure the following GitHub Actions Secrets:
   - `GPG_PRIVATE_KEY` - ASCII-armored private GPG key used to sign checksums
   - `PASSPHRASE` - Passphrase for the GPG private key
   - `GPG_FINGERPRINT` - Optional explicit signing key fingerprint (falls back to the imported key fingerprint)
2. Create and push a version tag:

```bash
git tag v0.1.0
git push origin v0.1.0
```

GoReleaser builds multi-platform archives named `terraform-provider-multipass_<version>_<os>_<arch>.zip`, includes `terraform-registry-manifest.json` (Protocol v6.0), and creates a draft release with signed checksums.

> **Note for OpenTofu Registry submission:** The OpenTofu Registry requires public GitHub repositories to follow the `{owner}/terraform-provider-{name}` naming pattern (currently this repository is hosted as `sh05/opentofu-provider-multipass`). Rename the repository accordingly before submitting to `opentofu/registry`.

## License

This project is licensed under the Apache License 2.0 - see the [LICENSE](LICENSE) file for details.

## Acknowledgments

- [Canonical Multipass](https://multipass.run/) for the excellent VM management tool
- [HashiCorp](https://www.hashicorp.com/) for Terraform and the Plugin Framework
- The Terraform community for guidance and best practices