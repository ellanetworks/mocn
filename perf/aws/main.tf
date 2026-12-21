locals {
  vpc_cidr   = "10.200.0.0/16"
  mgmt_cidr  = "10.200.0.0/24"
  ran_cidr   = "10.200.3.0/24"
  op_cidr    = "10.200.6.0/24"
  wan_cidr   = "10.200.8.0/24"
  inner_pool = "10.220.0.0/16"
  radio_pool = "10.210.0.0/24"
  mocn_mgmt  = "10.200.0.10"
  mocn_ran   = "10.200.3.10"
  mocn_op    = "10.200.6.10"
  ctl_mgmt   = "10.200.0.30"
  ctl_op     = "10.200.6.30"
  mocn_wan   = "10.200.8.10"
  segw_mgmt  = "10.200.0.40"
  segw_op    = "10.200.6.50"
  segw_wan   = "10.200.8.40"
  segw_addrs = [for k in range(var.trex_count) : cidrhost(local.wan_cidr, 41 + k)]
  inner      = [for k in range(var.trex_count) : cidrhost(local.inner_pool, (k + 1) * 256 + 1)]
  mmes       = [for k in range(var.trex_count) : cidrhost(local.op_cidr, 40 + k)]
  trex_mgmt  = [for k in range(var.trex_count) : cidrhost(local.mgmt_cidr, 20 + k)]
  trex_ran   = [for k in range(var.trex_count) : cidrhost(local.ran_cidr, 20 + k)]
  trex_op    = [for k in range(var.trex_count) : cidrhost(local.op_cidr, 20 + k)]
  radio_up   = [for k in range(var.trex_count) : [for i in range(var.radios_per_trex) : cidrhost(local.ran_cidr, 64 + k * var.radios_per_trex + i)]]
  radio_sig  = [for k in range(var.trex_count) : [for i in range(var.radios_per_trex) : cidrhost(local.radio_pool, 1 + k * var.radios_per_trex + i)]]
  gateways   = [for k in range(var.trex_count) : [for i in range(var.gateways_per_trex) : cidrhost(local.op_cidr, 64 + k * var.gateways_per_trex + i)]]
}

data "aws_ssm_parameter" "ubuntu" {
  for_each = toset(["arm64", "amd64"])
  name     = "/aws/service/canonical/ubuntu/server/24.04/stable/current/${each.key}/hvm/ebs-gp3/ami-id"
}

resource "aws_vpc" "perf" {
  cidr_block           = local.vpc_cidr
  enable_dns_hostnames = true
  tags                 = { Name = var.name_prefix }
}

resource "aws_internet_gateway" "perf" {
  vpc_id = aws_vpc.perf.id
}

resource "aws_subnet" "mgmt" {
  vpc_id            = aws_vpc.perf.id
  cidr_block        = local.mgmt_cidr
  availability_zone = var.availability_zone
  tags              = { Name = "${var.name_prefix}-mgmt" }
}

resource "aws_subnet" "ran" {
  vpc_id            = aws_vpc.perf.id
  cidr_block        = local.ran_cidr
  availability_zone = var.availability_zone
  tags              = { Name = "${var.name_prefix}-ran" }
}

resource "aws_subnet" "op" {
  vpc_id            = aws_vpc.perf.id
  cidr_block        = local.op_cidr
  availability_zone = var.availability_zone
  tags              = { Name = "${var.name_prefix}-op" }
}

resource "aws_route_table" "mgmt" {
  vpc_id = aws_vpc.perf.id

  route {
    cidr_block = "0.0.0.0/0"
    gateway_id = aws_internet_gateway.perf.id
  }

  route {
    cidr_block           = local.radio_pool
    network_interface_id = aws_network_interface.ctl_mgmt.id
  }
}

resource "aws_route_table_association" "mgmt" {
  subnet_id      = aws_subnet.mgmt.id
  route_table_id = aws_route_table.mgmt.id
}

resource "aws_security_group" "perf" {
  name   = var.name_prefix
  vpc_id = aws_vpc.perf.id

  ingress {
    protocol    = "-1"
    from_port   = 0
    to_port     = 0
    cidr_blocks = ["10.0.0.0/8"]
  }

  ingress {
    protocol    = "tcp"
    from_port   = 22
    to_port     = 22
    cidr_blocks = [var.ssh_cidr]
  }

  egress {
    protocol    = "-1"
    from_port   = 0
    to_port     = 0
    cidr_blocks = ["0.0.0.0/0"]
  }
}

resource "aws_placement_group" "perf" {
  count    = var.placement_group ? 1 : 0
  name     = var.name_prefix
  strategy = "cluster"
}

resource "aws_key_pair" "perf" {
  key_name   = var.name_prefix
  public_key = var.ssh_public_key
}

resource "aws_network_interface" "mocn_mgmt" {
  subnet_id       = aws_subnet.mgmt.id
  private_ips     = [local.mocn_mgmt]
  security_groups = [aws_security_group.perf.id]
}

resource "aws_network_interface" "mocn_ran" {
  subnet_id         = aws_subnet.ran.id
  private_ips       = [local.mocn_ran]
  security_groups   = [aws_security_group.perf.id]
  source_dest_check = false
}

resource "aws_network_interface" "mocn_op" {
  subnet_id         = aws_subnet.op.id
  private_ips       = [local.mocn_op]
  security_groups   = [aws_security_group.perf.id]
  source_dest_check = false
}

resource "aws_network_interface" "ctl_mgmt" {
  subnet_id         = aws_subnet.mgmt.id
  private_ips       = [local.ctl_mgmt]
  security_groups   = [aws_security_group.perf.id]
  source_dest_check = false
}

resource "aws_network_interface" "ctl_op" {
  subnet_id         = aws_subnet.op.id
  private_ips       = concat([local.ctl_op], local.mmes)
  security_groups   = [aws_security_group.perf.id]
  source_dest_check = false
}

resource "aws_network_interface" "trex_mgmt" {
  count           = var.trex_count
  subnet_id       = aws_subnet.mgmt.id
  private_ips     = [local.trex_mgmt[count.index]]
  security_groups = [aws_security_group.perf.id]
}

resource "aws_network_interface" "trex_ran" {
  count             = var.trex_count
  subnet_id         = aws_subnet.ran.id
  private_ips       = concat([local.trex_ran[count.index]], local.radio_up[count.index])
  security_groups   = [aws_security_group.perf.id]
  source_dest_check = false
}

resource "aws_network_interface" "trex_op" {
  count             = var.trex_count
  subnet_id         = aws_subnet.op.id
  private_ips       = concat([local.trex_op[count.index]], local.gateways[count.index])
  security_groups   = [aws_security_group.perf.id]
  source_dest_check = false
}

resource "aws_launch_template" "mocn" {
  name_prefix = "${var.name_prefix}-mocn-"

  network_interfaces {
    device_index         = 0
    network_interface_id = aws_network_interface.mocn_mgmt.id
  }

  network_interfaces {
    device_index         = 1
    network_interface_id = aws_network_interface.mocn_ran.id
    ena_queue_count      = var.mocn_ena_queues
  }

  network_interfaces {
    device_index         = 2
    network_interface_id = aws_network_interface.mocn_op.id
    ena_queue_count      = var.mocn_ena_queues
  }
}

resource "aws_instance" "mocn" {
  ami               = data.aws_ssm_parameter.ubuntu["arm64"].value
  instance_type     = var.mocn_instance_type
  key_name          = aws_key_pair.perf.key_name
  placement_group   = var.placement_group ? aws_placement_group.perf[0].name : null
  availability_zone = var.availability_zone
  user_data         = file("${path.module}/../vm/mocn-boot.sh")
  tags              = { Name = "${var.name_prefix}-mocn" }

  launch_template {
    id      = aws_launch_template.mocn.id
    version = aws_launch_template.mocn.latest_version
  }

  root_block_device {
    volume_size = 50
    volume_type = "gp3"
  }

  lifecycle {
    ignore_changes = [user_data]
  }
}

resource "aws_instance" "ctl" {
  ami               = data.aws_ssm_parameter.ubuntu["arm64"].value
  instance_type     = var.ctl_instance_type
  key_name          = aws_key_pair.perf.key_name
  availability_zone = var.availability_zone
  user_data         = file("${path.module}/../vm/ctl-boot.sh")
  tags              = { Name = "${var.name_prefix}-ctl" }

  network_interface {
    device_index         = 0
    network_interface_id = aws_network_interface.ctl_mgmt.id
  }

  network_interface {
    device_index         = 1
    network_interface_id = aws_network_interface.ctl_op.id
  }

  root_block_device {
    volume_size = 30
    volume_type = "gp3"
  }
}

resource "aws_launch_template" "trex" {
  count       = var.trex_count
  name_prefix = "${var.name_prefix}-trex-${count.index}-"

  network_interfaces {
    device_index         = 0
    network_interface_id = aws_network_interface.trex_mgmt[count.index].id
  }

  network_interfaces {
    device_index         = 1
    network_interface_id = aws_network_interface.trex_ran[count.index].id
    ena_queue_count      = var.trex_ena_queues
  }

  network_interfaces {
    device_index         = 2
    network_interface_id = aws_network_interface.trex_op[count.index].id
    ena_queue_count      = var.trex_ena_queues
  }
}

resource "aws_instance" "trex" {
  count             = var.trex_count
  ami               = data.aws_ssm_parameter.ubuntu["amd64"].value
  instance_type     = var.trex_instance_type
  key_name          = aws_key_pair.perf.key_name
  placement_group   = var.placement_group ? aws_placement_group.perf[0].name : null
  availability_zone = var.availability_zone
  user_data         = file("${path.module}/../vm/trex-boot.sh")
  tags              = { Name = "${var.name_prefix}-trex-${count.index}" }

  launch_template {
    id      = aws_launch_template.trex[count.index].id
    version = aws_launch_template.trex[count.index].latest_version
  }

  root_block_device {
    volume_size = 50
    volume_type = "gp3"
  }

  lifecycle {
    ignore_changes = [user_data]
  }
}

resource "aws_eip" "mocn" {
  domain            = "vpc"
  network_interface = aws_network_interface.mocn_mgmt.id
  depends_on        = [aws_internet_gateway.perf, aws_instance.mocn]
}

resource "aws_eip" "ctl" {
  domain            = "vpc"
  network_interface = aws_network_interface.ctl_mgmt.id
  depends_on        = [aws_internet_gateway.perf, aws_instance.ctl]
}

resource "aws_eip" "trex" {
  count             = var.trex_count
  domain            = "vpc"
  network_interface = aws_network_interface.trex_mgmt[count.index].id
  depends_on        = [aws_internet_gateway.perf, aws_instance.trex]
}

resource "aws_subnet" "wan" {
  count             = var.ipsec ? 1 : 0
  vpc_id            = aws_vpc.perf.id
  cidr_block        = local.wan_cidr
  availability_zone = var.availability_zone
  tags              = { Name = "${var.name_prefix}-wan" }
}

resource "aws_route_table" "op" {
  count  = var.ipsec ? 1 : 0
  vpc_id = aws_vpc.perf.id

  route {
    cidr_block           = local.inner_pool
    network_interface_id = aws_network_interface.segw_op[0].id
  }
}

resource "aws_route_table_association" "op" {
  count          = var.ipsec ? 1 : 0
  subnet_id      = aws_subnet.op.id
  route_table_id = aws_route_table.op[0].id
}

resource "aws_network_interface" "mocn_wan" {
  count             = var.ipsec ? 1 : 0
  subnet_id         = aws_subnet.wan[0].id
  private_ips       = [local.mocn_wan]
  security_groups   = [aws_security_group.perf.id]
  source_dest_check = false
}

resource "aws_network_interface_attachment" "mocn_wan" {
  count                = var.ipsec ? 1 : 0
  instance_id          = aws_instance.mocn.id
  network_interface_id = aws_network_interface.mocn_wan[0].id
  device_index         = 3
}

resource "aws_network_interface" "segw_mgmt" {
  count           = var.ipsec ? 1 : 0
  subnet_id       = aws_subnet.mgmt.id
  private_ips     = [local.segw_mgmt]
  security_groups = [aws_security_group.perf.id]
}

resource "aws_network_interface" "segw_wan" {
  count             = var.ipsec ? 1 : 0
  subnet_id         = aws_subnet.wan[0].id
  private_ips       = concat([local.segw_wan], local.segw_addrs)
  security_groups   = [aws_security_group.perf.id]
  source_dest_check = false
}

resource "aws_network_interface" "segw_op" {
  count             = var.ipsec ? 1 : 0
  subnet_id         = aws_subnet.op.id
  private_ips       = [local.segw_op]
  security_groups   = [aws_security_group.perf.id]
  source_dest_check = false
}

resource "aws_launch_template" "segw" {
  count       = var.ipsec ? 1 : 0
  name_prefix = "${var.name_prefix}-segw-"

  network_interfaces {
    device_index         = 0
    network_interface_id = aws_network_interface.segw_mgmt[0].id
  }

  network_interfaces {
    device_index         = 1
    network_interface_id = aws_network_interface.segw_wan[0].id
    ena_queue_count      = var.mocn_ena_queues
  }

  network_interfaces {
    device_index         = 2
    network_interface_id = aws_network_interface.segw_op[0].id
    ena_queue_count      = var.mocn_ena_queues
  }
}

resource "aws_instance" "segw" {
  count             = var.ipsec ? 1 : 0
  ami               = data.aws_ssm_parameter.ubuntu["arm64"].value
  instance_type     = var.segw_instance_type
  key_name          = aws_key_pair.perf.key_name
  availability_zone = var.availability_zone
  user_data         = file("${path.module}/../vm/segw-boot.sh")
  tags              = { Name = "${var.name_prefix}-segw" }

  launch_template {
    id      = aws_launch_template.segw[0].id
    version = aws_launch_template.segw[0].latest_version
  }

  root_block_device {
    volume_size = 50
    volume_type = "gp3"
  }

  lifecycle {
    ignore_changes = [user_data]
  }
}

