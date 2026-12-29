# List host network devices available to Multipass
data "multipass_networks" "available" {}

output "available_networks" {
  value = data.multipass_networks.available.networks
}
