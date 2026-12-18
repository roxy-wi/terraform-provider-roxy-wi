package roxywi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

const (
	ServerIpField = "server_ip"
	ColorField    = "color"
	ContentField  = "content"
)

func resourceHaproxyList() *schema.Resource {
	return &schema.Resource{
		CreateContext: resourceHaproxyListCreate,
		ReadContext:   resourceHaproxyListRead,
		UpdateContext: resourceHaproxyListUpdate,
		DeleteContext: resourceHaproxyListDelete,

		// Earlier versions lost server_ip on refresh. Restore it in place from
		// configuration, while still replacing a list moved to a different host.
		CustomizeDiff: func(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
			if old, next := d.GetChange(ServerIpField); old != "" && old != next {
				return d.ForceNew(ServerIpField)
			}
			return nil
		},

		Importer: &schema.ResourceImporter{
			StateContext: importHaproxyList,
		},

		Timeouts: &schema.ResourceTimeout{
			Create: schema.DefaultTimeout(10 * time.Minute),
			Update: schema.DefaultTimeout(10 * time.Minute),
			Delete: schema.DefaultTimeout(30 * time.Minute),
		},

		Description: "Manage HAProxy white and black lists. Please note that changes may cause HAProxy to restart.",

		Schema: map[string]*schema.Schema{
			NameField: {
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
				Description: "Name of the List.",
				DiffSuppressFunc: func(_ string, old, next string, _ *schema.ResourceData) bool {
					return strings.TrimSuffix(old, ".lst") == strings.TrimSuffix(next, ".lst")
				},
			},
			ServerIpField: {
				Type:        schema.TypeString,
				Required:    true,
				Description: "The IP of the server to deploy to.",
			},
			ActionField: {
				Type:        schema.TypeString,
				Optional:    true,
				Description: "What action should be taken after changing the config. Available: save, reload, restart.",
				Default:     "save",
				ValidateFunc: validation.StringInSlice([]string{
					"save",
					"reload",
					"restart",
				}, false),
			},
			ColorField: {
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
				Description: "The white or black list. Available: white, black.",
				ValidateFunc: validation.StringInSlice([]string{
					"white",
					"black",
				}, false),
			},
			ContentField: {
				Type:        schema.TypeString,
				Required:    true,
				Description: "List entries separated by newlines.",
				DiffSuppressFunc: func(_ string, old, next string, _ *schema.ResourceData) bool {
					return canonicalListContent(old) == canonicalListContent(next)
				},
			},
			GroupIDField: {
				Type:        schema.TypeInt,
				Optional:    true,
				Computed:    true,
				ForceNew:    true,
				Description: "Group that owns the list. Defaults to the active group.",
			},
		},
	}
}

// Match the API's normalization without ignoring changes to entries, order or comments.
func canonicalListContent(value string) string {
	lines := strings.Split(strings.ReplaceAll(value, "\r\n", "\n"), "\n")
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if prefix, err := netip.ParsePrefix(line); err == nil {
			if prefix.Bits() == prefix.Addr().BitLen() {
				line = prefix.Addr().String()
			} else {
				line = prefix.Masked().String()
			}
		} else if addr, err := netip.ParseAddr(line); err == nil {
			line = addr.String()
		}
		lines[i] = line
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

func importHaproxyList(_ context.Context, d *schema.ResourceData, _ interface{}) ([]*schema.ResourceData, error) {
	if id, server, ok := strings.Cut(d.Id(), "|"); ok {
		if server == "" || strings.Contains(server, "|") {
			return nil, fmt.Errorf("expected a single server_ip after '|'")
		}
		if err := d.Set(ServerIpField, server); err != nil {
			return nil, err
		}
		d.SetId(id)
	}
	return []*schema.ResourceData{d}, nil
}

func haproxyListPayload(d *schema.ResourceData) map[string]interface{} {
	return map[string]interface{}{
		NameField:     d.Get(NameField),
		ColorField:    d.Get(ColorField),
		ContentField:  d.Get(ContentField),
		ServerIpField: d.Get(ServerIpField),
		ActionField:   d.Get(ActionField),
		GroupIDField:  d.Get(GroupIDField),
	}
}

func resourceHaproxyListCreate(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	client := m.(*Config).Client
	resp, err := client.doRequest(ctx, "POST", "api/service/haproxy/list", haproxyListPayload(d))
	if err != nil {
		return diag.FromErr(err)
	}

	var result map[string]interface{}
	if err := json.Unmarshal(resp, &result); err != nil {
		return diag.FromErr(err)
	}

	id, ok := result["id"].(string)
	if !ok || id == "" {
		return diag.Errorf("missing HAProxy list ID in response")
	}

	d.SetId(id)
	return resourceHaproxyListRead(ctx, d, m)
}

var haproxyListID = regexp.MustCompile(`^([1-9][0-9]*)-(white|black)-([A-Za-z0-9][A-Za-z0-9_.-]*)$`)

func resourceHaproxyListRead(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	client := m.(*Config).Client
	parts := haproxyListID.FindStringSubmatch(d.Id())
	if parts == nil || strings.Contains(parts[3], "..") {
		return diag.Errorf("expected ID in the format 'group_id-color-list_name.lst'")
	}
	group, err := strconv.Atoi(parts[1])
	if err != nil {
		return diag.FromErr(err)
	}
	color, name := parts[2], parts[3]
	path := fmt.Sprintf("api/service/haproxy/list/%s/%s?group_id=%d", name, color, group)
	resp, err := client.doRequest(ctx, "GET", path, nil)
	if err != nil {
		return readDiagnostics(d, err)
	}

	var result map[string]interface{}
	if err := json.Unmarshal(resp, &result); err != nil {
		return diag.FromErr(err)
	}
	contentField := "data"
	if _, ok := result[contentField]; !ok {
		contentField = ContentField
	}
	content, err := apiString(result, contentField)
	if err != nil {
		return diag.FromErr(err)
	}
	// The API appends .lst and omits the deployment target and action.
	if configured := d.Get(NameField).(string); configured+".lst" == name {
		name = configured
	}
	state := map[string]interface{}{
		NameField: name, ColorField: color, GroupIDField: group, ContentField: content,
	}
	if d.Get(ActionField) == "" {
		state[ActionField] = "save"
	}
	for _, field := range []string{ServerIpField, ActionField} {
		if value, ok := result[field].(string); ok && value != "" {
			state[field] = value
		}
	}
	for field, value := range state {
		if err := d.Set(field, value); err != nil {
			return diag.Errorf("set Terraform state: %v", err)
		}
	}
	return nil
}

func resourceHaproxyListUpdate(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	client := m.(*Config).Client
	_, err := client.doRequest(ctx, "PUT", "api/service/haproxy/list", haproxyListPayload(d))
	if err != nil {
		// GET cannot recover the original action and target after a failed write.
		d.Partial(true)
		return diag.FromErr(err)
	}

	return resourceHaproxyListRead(ctx, d, m)
}

func resourceHaproxyListDelete(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	client := m.(*Config).Client
	if d.Get(ServerIpField) == "" {
		return diag.Errorf("missing server_ip for HAProxy list deletion. Apply the server_ip configuration first or import with 'group_id-color-list_name.lst|server_ip'")
	}
	requestBody := map[string]interface{}{
		ServerIpField: d.Get(ServerIpField),
		NameField:     d.Get(NameField),
		ColorField:    d.Get(ColorField),
		GroupIDField:  d.Get(GroupIDField),
	}

	_, err := client.doRequest(ctx, "DELETE", "api/service/haproxy/list", requestBody)
	if err != nil {
		return diag.FromErr(err)
	}

	d.SetId("")
	return nil
}
