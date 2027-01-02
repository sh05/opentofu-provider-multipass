# Basic instance
resource "multipass_instance" "example" {
  name = "my-instance"
}

# Instance with custom configuration (cpu/memory update in place; disk expands in place)
resource "multipass_instance" "custom" {
  name          = "custom-instance"
  image         = "24.04"
  cpu           = "2"
  memory        = "2G"
  disk          = "10G"
  desired_state = "Running"
}

# Instance with cloud-init file and timeouts
resource "multipass_instance" "with_cloud_init" {
  name       = "cloud-init-instance"
  image      = "24.04"
  cpu        = "2"
  memory     = "4G"
  disk       = "20G"
  cloud_init = "./cloud-init.yaml"

  # Configure timeouts for longer operations
  timeouts {
    create = "20m" # Cloud-init setup may take longer
    delete = "5m"
  }
}

# Instance with inline cloud-init, volume mounts, and extra network interface
resource "multipass_instance" "dev" {
  name   = "dev-instance"
  image  = "24.04"
  cpu    = "2"
  memory = "2G"
  disk   = "10G"

  cloud_init_content = <<-EOF
    #cloud-config
    packages:
      - git
      - curl
  EOF

  bridged = false

  networks = [
    {
      name = "en0"
      mode = "auto"
    }
  ]

  mounts = [
    {
      # On macOS, prefer a directory under your home: Multipass may deny the guest
      # access to directories under /tmp because of their group ownership.
      source = pathexpand("~/shared")
      target = "/home/ubuntu/shared"
      type   = "classic"
    }
  ]
}
