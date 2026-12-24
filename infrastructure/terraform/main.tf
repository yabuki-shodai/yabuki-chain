terraform {
  required_version = ">= 1.7.0"
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "= 6.75.0"
    }
  }
}

provider "aws" {
  region = "ap-northeast-1"
}

variable "zones" {
  type = list(string)
  validation {
    condition     = length(var.zones) == 3 && length(distinct(var.zones)) == 3 && alltrue([for z in var.zones : can(regex("^ap-northeast-1[a-z]$", z))])
    error_message = "東京の異なる3つの AZ を指定してください。"
  }
}

variable "blueprint_id" {
  type = string
  validation {
    condition     = startswith(var.blueprint_id, "ubuntu_")
    error_message = "Ubuntu の blueprint ID が必要です。"
  }
}

variable "bundle_id" {
  type = string
}

variable "key_pair_name" {
  type = string
  validation {
    condition     = length(trimspace(var.key_pair_name)) > 0
    error_message = "Lightsail に登録済みの SSH 鍵名を指定してください。"
  }
}

variable "admin_ipv6_cidr" {
  type = string
  validation {
    condition     = can(cidrhost(var.admin_ipv6_cidr, 0)) && can(regex("^[23][0-9a-fA-F:]+/(6[4-9]|[789][0-9]|1[01][0-9]|12[0-8])$", var.admin_ipv6_cidr)) && strcontains(var.admin_ipv6_cidr, ":")
    error_message = "管理端末のグローバル IPv6 CIDR を /64〜/128 で指定してください。"
  }
}

variable "budget_email" {
  type      = string
  sensitive = true
}

variable "monthly_usd" {
  type    = number
  default = 15
  validation {
    condition     = var.monthly_usd > 0
    error_message = "正の予算を指定してください。"
  }
}

resource "aws_budgets_budget" "monthly" {
  name         = "yabuki-account-monthly"
  budget_type  = "COST"
  limit_amount = tostring(var.monthly_usd)
  limit_unit   = "USD"
  time_unit    = "MONTHLY"

  notification {
    comparison_operator        = "GREATER_THAN"
    threshold                  = 80
    threshold_type             = "PERCENTAGE"
    notification_type          = "ACTUAL"
    subscriber_email_addresses = [var.budget_email]
  }
}

resource "aws_lightsail_instance" "node" {
  count             = 3
  name              = "yabuki-node${count.index + 1}"
  availability_zone = var.zones[count.index]
  blueprint_id      = var.blueprint_id
  bundle_id         = var.bundle_id
  key_pair_name     = var.key_pair_name
  ip_address_type   = "ipv6"
  depends_on        = [aws_budgets_budget.monthly]
}

locals {
  addresses = [for node in aws_lightsail_instance.node : one(node.ipv6_addresses)]
}

resource "aws_lightsail_instance_public_ports" "node" {
  count         = 3
  instance_name = aws_lightsail_instance.node[count.index].name

  port_info {
    protocol   = "tcp"
    from_port  = 22
    to_port    = 22
    ipv6_cidrs = [var.admin_ipv6_cidr]
  }

  port_info {
    protocol   = "tcp"
    from_port  = 4001
    to_port    = 4001
    ipv6_cidrs = [for i, addr in local.addresses : "${addr}/128" if i != count.index]
  }

  dynamic "port_info" {
    for_each = count.index == 0 ? [443] : []
    content {
      protocol   = "tcp"
      from_port  = port_info.value
      to_port    = port_info.value
      ipv6_cidrs = ["::/0"]
    }
  }
}

output "node_ipv6" {
  value       = local.addresses
  description = "Genesis 登録順のノード IPv6 アドレス"
}
