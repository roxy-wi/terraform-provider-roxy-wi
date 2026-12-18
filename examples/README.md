# Roxy-WI Provider Examples

These snippets illustrate individual resources, data sources and imports. Copy the desired block into a new Terraform directory with the [provider configuration](../README.md#using-the-provider). Keep one provider block and declare `source = "roxy-wi/roxy-wi"` under the local name `roxywi`.

Set your environment variables, replace sample IDs and addresses, then run `terraform init`, `terraform validate` and `terraform plan`. Include an import block only when managing an existing object. Review the plan before applying it.
