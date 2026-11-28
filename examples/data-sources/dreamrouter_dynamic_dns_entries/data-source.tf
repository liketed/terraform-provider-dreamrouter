data "dreamrouter_dynamic_dns_entries" "all" {}

output "dynamic_dns_names" {
  value = [for e in data.dreamrouter_dynamic_dns_entries.all.entries : e.host_name]
}
