terraform {
  required_providers {
    roxywi = {
      source = "roxy-wi/roxy-wi"
    }
  }
}

provider "roxywi" {
  base_url = "https://..."
  login    = "test"
  password = "testpass"
}
