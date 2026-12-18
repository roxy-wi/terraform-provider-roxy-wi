provider "roxywi" {
  base_url = "https://..."
  login    = "test"
  password = "testpass"
}

variable "ssh_host_key_fingerprint" {
  description = "Trusted OpenSSH SHA256 fingerprint of the server host key"
  type        = string
}

resource "roxywi_server" "example" {
  cred_id     = 2
  description = "test server"
  enabled     = true
  group_id    = 1
  hostname    = "d-infra-redis01"
  ip          = "192.168.1.101"
  port        = 5673

  ssh_host_key_fingerprint = var.ssh_host_key_fingerprint
}
