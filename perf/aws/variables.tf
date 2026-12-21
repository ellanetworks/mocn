variable "region" {
  type    = string
  default = "us-east-1"
}

variable "availability_zone" {
  type    = string
  default = "us-east-1a"
}

variable "mocn_instance_type" {
  type    = string
  default = "c8gn.24xlarge"
}

variable "mocn_ena_queues" {
  type    = number
  default = null
}

variable "ctl_instance_type" {
  type    = string
  default = "c8g.2xlarge"
}

variable "trex_instance_type" {
  type    = string
  default = "c8in.24xlarge"
}

variable "trex_ena_queues" {
  type    = number
  default = null
}

variable "trex_count" {
  type    = number
  default = 4
}

variable "radios_per_trex" {
  type    = number
  default = 8
}

variable "gateways_per_trex" {
  type    = number
  default = 4
}

variable "placement_group" {
  type    = bool
  default = false
}

variable "name_prefix" {
  type    = string
  default = "mocn-perf"
}

variable "ssh_user" {
  type    = string
  default = "ubuntu"
}

variable "ssh_public_key" {
  type = string
}

variable "ssh_cidr" {
  type = string
}

variable "ipsec" {
  type    = bool
  default = false
}

variable "segw_instance_type" {
  type    = string
  default = "c8gn.24xlarge"
}
