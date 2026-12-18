
# Terraform Provider for Roxy-WI

Manage Roxy-WI servers, service configurations, HA clusters, backups and Let's Encrypt certificates with Terraform.

## Requirements

- [Terraform](https://www.terraform.io/downloads.html) v1.7.0+
- Go 1.26.12+ (to build the provider)

## Building The Provider

Clone the repository and build the provider using the Go toolchain:

```sh
git clone https://github.com/roxy-wi/terraform-provider-roxy-wi.git
cd terraform-provider-roxy-wi
go build -o terraform-provider-roxy-wi
```

## Installing The Provider

For a local Linux amd64 build, move the binary into the Terraform plugins directory.

```sh
VERSION=0.0.0-dev
PLUGIN_DIR="$HOME/.terraform.d/plugins/registry.terraform.io/roxy-wi/roxy-wi/${VERSION}/linux_amd64"
mkdir -p "$PLUGIN_DIR"
mv terraform-provider-roxy-wi "$PLUGIN_DIR/terraform-provider-roxy-wi_v${VERSION}"
```

## Using The Provider

Set `ROXYWI_BASE_URL`, `ROXYWI_USERNAME` and `ROXYWI_PASSWORD` in your environment. Use the local name `roxywi` for the registry provider. For the local build above, add `version = "0.0.0-dev"` next to `source`.

```hcl
terraform {
  required_providers {
    roxywi = {
      source = "roxy-wi/roxy-wi"
    }
  }
}

provider "roxywi" {}
```

## Roxy-WI 10.x

- Roxy-WI 10.1 requires SSH host key confirmation when registering a physical server or changing its SSH endpoint. Set [`ssh_host_key_fingerprint`](docs/resources/server.md) to the OpenSSH SHA256 fingerprint obtained through a trusted channel. Existing configurations remain valid on APIs that do not request confirmation.
- [HAProxy lists](docs/resources/haproxy_list.md) retain their target and action after refresh. Include the server address when importing a list so Terraform can delete it later.
- Roxy-WI omits Tools settings from [Keepalived status](docs/resources/service_installation.md). Terraform retains the configured values for missing settings and cannot detect external changes to those settings.

## Roxy-WI 9.2 support

The provider supports the certificate lifecycle and backup scheduler introduced in Roxy-WI 9.1, plus the HAProxy multi-file configuration API available in Roxy-WI 9.2 and later.

- Every `roxywi_haproxy_section_*` resource accepts an optional `file_path`. Omit it to manage the main HAProxy configuration file.
- `roxywi_haproxy_config_files` lists the ordered files detected by Roxy-WI and exposes whether multi-file mode is enabled.
- A section in an additional file can be imported as `server_id|file_path|section_name`; the legacy `server_id-section_name` format remains valid for the main file.

- Certificate create, update and delete wait for Operations to finish. Failed tasks fail the apply; timeouts keep the resource ID so an ongoing task can be inspected before retrying.
- `dns_profile_id` binds an existing DNS profile from the same group. It cannot be combined with inline `api_key` or `api_token`. The profile's provider must match `type`.
- `draft = true` saves a certificate without issuing it. Change it to `false` to run preflight and issue. An issued certificate cannot be changed back to a draft.
- Certificate outputs include `status`, `pem_name`, `not_after`, `next_run_at`, `retry_at`, `last_task_id`, `last_error_code` and `legacy_pending`. Renewal remains managed by Roxy-WI.
- FS/S3 backups expose the computed `schedule` block: `timezone`, `next_run_at`, `retry_at`, `migration_required`, `last_task_id` and `last_status`. Supported periods are `hourly`, `daily`, `weekly` and `monthly`.
- Service installation and HA reconfiguration wait for task IDs returned by the API. Update Roxy-WI to include the API task receipts; installations returning only a resource ID retain the previous behavior. A Tools settings update does not reinstall a service.

```hcl
resource "roxywi_letsencrypt" "edge" {
  server_id      = 1
  domains        = ["example.com", "*.example.com"]
  type           = "cloudflare"
  dns_profile_id = 4
  draft          = true
}
```

```hcl
data "roxywi_haproxy_config_files" "edge" {
  server_id = 1
}

resource "roxywi_haproxy_section_backend" "api" {
  server_id = 1
  file_path = "/etc/haproxy/conf.d/apps.cfg"
  name      = "api"
  mode      = "http"
  balance   = "roundrobin"
}
```

Credentials are never refreshed from API responses. Imported resources can retain credentials stored in Roxy-WI without copying them into Terraform state. Deleting a certificate stops its managed renewal; Roxy-WI keeps deployed PEM files that services may still use.

## Security

Fields marked as sensitive are hidden from Terraform CLI output, but Terraform Plugin SDK v2 still stores configured secret values in state. Use an encrypted remote state backend with strict access controls. See [Security guidance](./docs/security.md) for details.


## License

MIT License. See [LICENSE](./LICENSE) for details.
