mock_provider "aws" {}

variables {
  zones           = ["ap-northeast-1a", "ap-northeast-1c", "ap-northeast-1d"]
  blueprint_id    = "ubuntu_24_04"
  bundle_id       = "mock_ipv6"
  key_pair_name   = "mock"
  admin_ipv6_cidr = "2001:db8::f/128"
  budget_email    = "mock@example.org"
}

override_resource {
  target = aws_lightsail_instance.node[0]
  values = { ipv6_addresses = ["2001:db8::1"] }
}
override_resource {
  target = aws_lightsail_instance.node[1]
  values = { ipv6_addresses = ["2001:db8::2"] }
}
override_resource {
  target = aws_lightsail_instance.node[2]
  values = { ipv6_addresses = ["2001:db8::3"] }
}

run "three_nodes" {
  command = apply
  assert {
    condition     = length(aws_lightsail_instance.node) == 3 && alltrue([for i, n in aws_lightsail_instance.node : n.ip_address_type == "ipv6" && n.availability_zone == var.zones[i]])
    error_message = "各 AZ に IPv6 ノードを1台ずつ配置してください。"
  }
  assert {
    condition = alltrue([for i, n in aws_lightsail_instance_public_ports.node :
      length(n.port_info) == (i == 0 ? 3 : 2) && alltrue([for p in n.port_info :
        p.protocol == "tcp" && p.from_port == p.to_port && (
          (p.from_port == 22 && p.ipv6_cidrs == toset([var.admin_ipv6_cidr])) ||
          (p.from_port == 4001 && p.ipv6_cidrs == toset([for j in range(3) : "2001:db8::${j + 1}/128" if i != j])) ||
          (p.from_port == 443 && i == 0 && p.ipv6_cidrs == toset(["::/0"]))
        )
      ])
    ])
    error_message = "公開ポートまたは送信元の制限が不正です。"
  }
  assert {
    condition     = aws_budgets_budget.monthly.time_unit == "MONTHLY" && one(aws_budgets_budget.monthly.notification).threshold == 80
    error_message = "月次予算の通知設定が不正です。"
  }
}

run "reject_public_ssh" {
  command = plan
  variables {
    admin_ipv6_cidr = "::/0"
  }
  expect_failures = [var.admin_ipv6_cidr]
}
