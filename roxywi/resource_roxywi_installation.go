package roxywi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

const (
	AutoStart = "auto_start"
	Checker   = "checker"
	Metrics   = "metrics"
	Docker    = "docker"
	Service   = "service"
)

func resourceServiceInstallation() *schema.Resource {
	return &schema.Resource{
		CreateContext: resourceServiceInstallationCreate,
		ReadContext:   resourceServiceInstallationRead,
		UpdateContext: resourceServiceInstallationUpdate,
		DeleteContext: resourceServiceInstallationDelete,

		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},

		Timeouts: &schema.ResourceTimeout{
			Create: schema.DefaultTimeout(30 * time.Minute),
			Update: schema.DefaultTimeout(30 * time.Minute),
			Delete: schema.DefaultTimeout(30 * time.Minute),
		},

		Description: "Manages service installation and Tools settings.",

		Schema: map[string]*schema.Schema{
			"service": {
				Type:        schema.TypeString,
				Required:    true,
				Description: "Service name.",
				ForceNew:    true,
			},
			"server_id": {
				Type:        schema.TypeInt,
				Required:    true,
				Description: "Server ID.",
				ForceNew:    true,
			},
			"auto_start": {
				Type:        schema.TypeBool,
				Optional:    true,
				Default:     false,
				Description: "Is Auto start tool enabled for this service.",
			},
			"checker": {
				Type:        schema.TypeBool,
				Optional:    true,
				Default:     false,
				Description: "Is Checker tool enabled for this service.",
			},
			"metrics": {
				Type:        schema.TypeBool,
				Optional:    true,
				Default:     false,
				Description: "Is Metrics tool enabled for this service.",
			},
			"docker": {
				Type:        schema.TypeBool,
				Optional:    true,
				Default:     false,
				Description: "Is this service should be run in Docker container.",
			},
		},
	}
}

func resourceServiceInstallationCreate(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	ctx, cancel := context.WithTimeout(ctx, d.Timeout(schema.TimeoutCreate))
	defer cancel()
	client := m.(*Config).Client

	service, ok := d.Get("service").(string)
	if !ok || service == "" {
		return diag.Errorf("service is required and must be a string")
	}

	serverID, ok := d.Get("server_id").(int)
	if !ok {
		return diag.Errorf("server_id is required and must be an int")
	}

	autoStart := boolToInt(d.Get("auto_start").(bool))
	checker := boolToInt(d.Get("checker").(bool))
	metrics := boolToInt(d.Get("metrics").(bool))
	docker := boolToInt(d.Get("docker").(bool))

	payload := map[string]interface{}{
		"auto_start": autoStart,
		"checker":    checker,
		"metrics":    metrics,
		"docker":     docker,
	}

	url := fmt.Sprintf("/api/service/%s/%d/install", service, serverID)
	resp, err := client.doRequest(ctx, http.MethodPost, url, payload)
	if err != nil {
		return diag.FromErr(err)
	}

	var result map[string]interface{}
	if err := json.Unmarshal(resp, &result); err != nil {
		return diag.FromErr(err)
	}

	id, ok := result["id"].(string)
	if !ok {
		return diag.Errorf("missing installation ID in response")
	}
	d.SetId(id)

	if err := client.waitForTasks(ctx, resp); err != nil {
		return diag.FromErr(err)
	}
	return resourceServiceInstallationRead(ctx, d, m)
}

func resourceServiceInstallationUpdate(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	ctx, cancel := context.WithTimeout(ctx, d.Timeout(schema.TimeoutUpdate))
	defer cancel()
	client := m.(*Config).Client

	service, ok := d.Get("service").(string)
	if !ok || service == "" {
		return diag.Errorf("service is required and must be a string")
	}

	serverID, ok := d.Get("server_id").(int)
	if !ok {
		return diag.Errorf("server_id is required and must be an int")
	}

	autoStart := boolToInt(d.Get("auto_start").(bool))
	checker := boolToInt(d.Get("checker").(bool))
	metrics := boolToInt(d.Get("metrics").(bool))
	docker := boolToInt(d.Get("docker").(bool))

	payload := map[string]interface{}{
		"auto_start": autoStart,
		"checker":    checker,
		"metrics":    metrics,
		"docker":     docker,
	}

	url := fmt.Sprintf("/api/service/%s/%d/install", service, serverID)
	// Keep the previous Tools settings until the write and any task succeed.
	d.Partial(true)
	resp, err := client.doRequest(ctx, http.MethodPut, url, payload)
	if err != nil {
		return diag.FromErr(err)
	}

	var result map[string]interface{}
	if err := json.Unmarshal(resp, &result); err != nil {
		return diag.FromErr(err)
	}

	id, ok := result["id"].(string)
	if !ok {
		return diag.Errorf("missing installation ID in response")
	}
	if id != d.Id() {
		return diag.Errorf("installation update returned a different ID")
	}
	if err := client.waitForTasks(ctx, resp); err != nil {
		return diag.FromErr(err)
	}
	d.Partial(false)
	return resourceServiceInstallationRead(ctx, d, m)
}

func resourceServiceInstallationRead(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	client := m.(*Config).Client

	id, service, ok := strings.Cut(d.Id(), "-")
	if !ok || id == "" || service == "" {
		return diag.Errorf("expected ID in the format 'serverID-service'")
	}

	url := fmt.Sprintf("/api/service/%s/%s/install", service, id)
	resp, err := client.doRequest(ctx, http.MethodGet, url, nil)
	if err != nil {
		return readDiagnostics(d, err)
	}

	var result map[string]interface{}
	if err := json.Unmarshal(resp, &result); err != nil {
		return diag.FromErr(err)
	}

	serverID, err := apiInt(result, ServerField)
	if err != nil {
		return diag.FromErr(err)
	}
	serviceName, err := apiString(result, Service)
	if err != nil {
		return diag.FromErr(err)
	}

	if fmt.Sprint(serverID) != id || serviceName != service {
		return diag.Errorf("installation response does not match server ID and service")
	}

	// Keepalived reports process status without the Tools settings in Roxy-WI 10.x.
	for _, field := range []string{AutoStart, Checker, Metrics, Docker} {
		if _, present := result[field]; !present && service == "keepalived" {
			continue
		}
		value, err := apiBool(result, field)
		if err != nil {
			return diag.FromErr(err)
		}
		if err := d.Set(field, value); err != nil {
			return diag.Errorf("set Terraform state: %v", err)
		}
	}
	if err := d.Set(ServerField, serverID); err != nil {
		return diag.Errorf("set Terraform state: %v", err)
	}
	if err := d.Set(Service, serviceName); err != nil {
		return diag.Errorf("set Terraform state: %v", err)
	}

	return nil
}

func resourceServiceInstallationDelete(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	client := m.(*Config).Client

	service := d.Get("service").(string)
	serverID := d.Get("server_id").(int)

	url := fmt.Sprintf("/api/service/%s/%d/install", service, serverID)
	_, err := client.doRequest(ctx, "DELETE", url, nil)
	if err != nil {
		return diag.FromErr(err)
	}

	// Удаляем ресурс из состояния Terraform
	d.SetId("")

	return nil
}
