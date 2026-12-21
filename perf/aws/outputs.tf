output "ssh_user" {
  value = var.ssh_user
}

output "mocn_public_ip" {
  value = aws_eip.mocn.public_ip
}

output "ctl_public_ip" {
  value = aws_eip.ctl.public_ip
}

output "mocn_mgmt_ip" {
  value = local.mocn_mgmt
}

output "mocn_ran_ip" {
  value = local.mocn_ran
}

output "mocn_op_ip" {
  value = local.mocn_op
}

output "mmes" {
  value = local.mmes
}

output "trex_public_ips" {
  value = aws_eip.trex[*].public_ip
}

output "trex_mgmt_ips" {
  value = local.trex_mgmt
}

output "trex_ran_ips" {
  value = local.trex_ran
}

output "trex_op_ips" {
  value = local.trex_op
}

output "ran_gateway" {
  value = cidrhost(local.ran_cidr, 1)
}

output "op_gateway" {
  value = cidrhost(local.op_cidr, 1)
}

output "radio_sig_first" {
  value = [for l in local.radio_sig : l[0]]
}

output "radio_up_first" {
  value = [for l in local.radio_up : l[0]]
}

output "gateway_first" {
  value = [for l in local.gateways : l[0]]
}

output "radios_per_trex" {
  value = var.radios_per_trex
}

output "gateways_per_trex" {
  value = var.gateways_per_trex
}

output "ipsec" {
  value = var.ipsec
}

output "mocn_wan_ip" {
  value = local.mocn_wan
}

output "segw_mgmt_ip" {
  value = local.segw_mgmt
}

output "segw_wan_ip" {
  value = local.segw_wan
}

output "segw_addrs" {
  value = local.segw_addrs
}

output "inner_addrs" {
  value = local.inner
}

output "segw_op_ip" {
  value = local.segw_op
}
