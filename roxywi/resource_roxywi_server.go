package roxywi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

const (
	CredIDField                = "cred_id"
	EnabledField               = "enabled"
	GroupIDField               = "group_id"
	HostnameField              = "hostname"
	IPField                    = "ip"
	SSHHostKeyFingerprintField = "ssh_host_key_fingerprint"
)

func resourceServer() *schema.Resource {
	return &schema.Resource{
		CreateContext: resourceServerCreate,
		ReadContext:   resourceServerRead,
		UpdateContext: resourceServerUpdate,
		DeleteContext: resourceServerDelete,

		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},

		Timeouts: &schema.ResourceTimeout{
			Create: schema.DefaultTimeout(10 * time.Minute),
			Update: schema.DefaultTimeout(10 * time.Minute),
			Delete: schema.DefaultTimeout(30 * time.Minute),
		},

		Description: "This resource manages server entries in Roxy-WI. It allows you to define servers with specific credentials, group associations, IP addresses, and other configurations.",

		Schema: map[string]*schema.Schema{
			CredIDField: {
				Type:        schema.TypeInt,
				Required:    true,
				Description: "Credentials ID.",
			},
			DescriptionField: {
				Type:        schema.TypeString,
				Optional:    true,
				Description: "Description of the server.",
			},
			EnabledField: {
				Type:        schema.TypeBool,
				Optional:    true,
				Description: "Enabled state of the server.",
			},
			GroupIDField: {
				Type:        schema.TypeInt,
				Required:    true,
				Description: "Group ID.",
			},
			HostnameField: {
				Type:        schema.TypeString,
				Required:    true,
				Description: "Hostname of the server.",
			},
			IPField: {
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
				Description: "IP address of the server.",
			},
			SSHHostKeyFingerprintField: {
				Type:         schema.TypeString,
				Optional:     true,
				Description:  "Trusted OpenSSH SHA256 fingerprint for SSH host key confirmation on Roxy-WI 10.1 and later.",
				ValidateFunc: validation.StringMatch(regexp.MustCompile(`^SHA256:[A-Za-z0-9+/]{43}$`), "expected an OpenSSH SHA256 fingerprint without padding"),
			},
			PortField: {
				Type:        schema.TypeInt,
				Required:    true,
				Description: "Port number.",
			},
		},
	}
}

func serverPayload(d *schema.ResourceData) map[string]interface{} {
	description := d.Get(DescriptionField).(string)
	hostname := d.Get(HostnameField).(string)

	return map[string]interface{}{
		CredIDField:      d.Get(CredIDField).(int),
		DescriptionField: description,
		EnabledField:     boolToInt(d.Get(EnabledField).(bool)),
		GroupIDField:     d.Get(GroupIDField).(int),
		HostnameField:    hostname,
		IPField:          d.Get(IPField).(string),
		PortField:        d.Get(PortField).(int),
	}
}

// Roxy-WI signs the complete form and the observed key. Send the same form
// once more only when the operator has independently verified that key.
func (c *Client) serverRequest(ctx context.Context, d *schema.ResourceData, method, path string, payload map[string]interface{}) ([]byte, error) {
	resp, err := c.doRequestWithAuthRetry(ctx, method, path, payload, true)
	if err == nil {
		return resp, nil
	}
	var challenge struct {
		Code         string
		Confirmation string
		HostKey      struct {
			Host        string
			Port        int
			Fingerprint string
		} `json:"host_key"`
	}
	if len(resp) == 0 || json.Unmarshal(resp, &challenge) != nil || challenge.Code != "ssh_host_key_confirmation_required" {
		return nil, err
	}
	key := challenge.HostKey
	host := d.Get(IPField).(string)
	if addr, parseErr := netip.ParseAddr(host); parseErr == nil {
		host = addr.String()
	}
	if !strings.EqualFold(host, key.Host) || key.Port != d.Get(PortField).(int) || challenge.Confirmation == "" {
		return nil, fmt.Errorf("invalid SSH host key confirmation for %s:%d", host, d.Get(PortField))
	}
	expected := d.Get(SSHHostKeyFingerprintField).(string)
	if expected == "" || expected != key.Fingerprint {
		return nil, fmt.Errorf("SSH host key not confirmed for %s:%d. Verify the fingerprint through a trusted channel and set %s to the matching SHA256 fingerprint", host, key.Port, SSHHostKeyFingerprintField)
	}
	payload["ssh_host_key_confirmation"] = challenge.Confirmation
	return c.doRequest(ctx, method, path, payload)
}

func resourceServerCreate(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	client := m.(*Config).Client
	resp, err := client.serverRequest(ctx, d, "POST", "/api/server", serverPayload(d))
	if err != nil {
		return diag.FromErr(err)
	}

	var result map[string]interface{}
	if err := json.Unmarshal(resp, &result); err != nil {
		return diag.FromErr(err)
	}

	id, err := apiInt(result, "id")
	if err != nil {
		return diag.FromErr(err)
	}

	d.SetId(fmt.Sprintf("%d", id))
	return resourceServerRead(ctx, d, m)
}

func resourceServerRead(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	client := m.(*Config).Client
	id := d.Id()

	endpoint := fmt.Sprintf("/api/server/%s", id)
	if group, ok := d.GetOk(GroupIDField); ok {
		endpoint += fmt.Sprintf("?group_id=%d", group)
	}
	resp, err := client.doRequest(ctx, "GET", endpoint, nil)
	if err != nil {
		return readDiagnostics(d, err)
	}

	var result map[string]interface{}
	if err := json.Unmarshal(resp, &result); err != nil {
		return diag.FromErr(err)
	}

	if err := d.Set(CredIDField, result[CredIDField]); err != nil {
		return diag.Errorf("set Terraform state: %v", err)
	}
	if value, exists := result[DescriptionField]; exists && value == nil {
		result[DescriptionField] = ""
	}
	descriptionValue, err := apiString(result, DescriptionField)
	if err != nil {
		return diag.FromErr(err)
	}
	hostnameValue, err := apiString(result, HostnameField)
	if err != nil {
		return diag.FromErr(err)
	}
	enabled, err := apiBool(result, EnabledField)
	if err != nil {
		return diag.FromErr(err)
	}
	description := unquoteAPIString(descriptionValue)
	hostname := unquoteAPIString(hostnameValue)
	if err := d.Set(DescriptionField, description); err != nil {
		return diag.Errorf("set Terraform state: %v", err)
	}
	if err := d.Set(EnabledField, enabled); err != nil {
		return diag.Errorf("set Terraform state: %v", err)
	}
	// The server table stores group_id as text. Other API versions return a number.
	if group, ok := result[GroupIDField].(string); ok {
		result[GroupIDField] = json.Number(group)
	}
	group, err := apiInt(result, GroupIDField)
	if err != nil {
		return diag.FromErr(err)
	}
	if err := d.Set(GroupIDField, group); err != nil {
		return diag.Errorf("set Terraform state: %v", err)
	}
	if err := d.Set(HostnameField, hostname); err != nil {
		return diag.Errorf("set Terraform state: %v", err)
	}
	if err := d.Set(IPField, result[IPField]); err != nil {
		return diag.Errorf("set Terraform state: %v", err)
	}
	if err := d.Set(PortField, result[PortField]); err != nil {
		return diag.Errorf("set Terraform state: %v", err)
	}

	return nil
}

func resourceServerUpdate(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	client := m.(*Config).Client
	path := fmt.Sprintf("/api/server/%s", d.Id())
	// The SDK otherwise records a proposed fingerprint even after a failed
	// confirmation, causing the next apply to skip the pending key change.
	d.Partial(true)
	if d.HasChange(SSHHostKeyFingerprintField) && !d.HasChange(PortField) && d.Get(SSHHostKeyFingerprintField) != "" {
		resp, err := client.serverRequest(ctx, d, "POST", path+"/ssh-host-key", map[string]interface{}{})
		if err != nil {
			return diag.FromErr(err)
		}
		var result struct{ Fingerprint string }
		if err := json.Unmarshal(resp, &result); err != nil {
			return diag.FromErr(err)
		}
		if result.Fingerprint != d.Get(SSHHostKeyFingerprintField) {
			return diag.Errorf("confirmed SSH host key does not match %s", SSHHostKeyFingerprintField)
		}
	}
	if d.HasChanges(CredIDField, DescriptionField, EnabledField, GroupIDField, HostnameField, PortField) {
		if _, err := client.serverRequest(ctx, d, "PUT", path, serverPayload(d)); err != nil {
			return diag.FromErr(err)
		}
	}
	d.Partial(false)
	return resourceServerRead(ctx, d, m)
}

func resourceServerDelete(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	client := m.(*Config).Client
	id := d.Id()

	_, err := client.doRequest(ctx, "DELETE", fmt.Sprintf("/api/server/%s", id), nil)
	if err != nil {
		return diag.FromErr(err)
	}

	d.SetId("")
	return nil
}
