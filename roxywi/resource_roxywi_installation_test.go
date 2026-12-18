package roxywi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func TestResourceServiceInstallationReadRejectsMalformedResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/login" {
			_, _ = w.Write([]byte(`{"access_token":"token"}`))
			return
		}
		_, _ = w.Write([]byte(`{"auto_start":1,"checker":0,"metrics":"invalid","docker":0,"server_id":1,"service":"haproxy"}`))
	}))
	defer server.Close()

	client, err := NewClient(context.Background(), server.URL, "user", "password", "test-agent")
	if err != nil {
		t.Fatal(err)
	}
	d := schema.TestResourceDataRaw(t, resourceServiceInstallation().Schema, nil)
	d.SetId("1-haproxy")

	diagnostics := resourceServiceInstallationRead(context.Background(), d, &Config{Client: client})
	if !diagnostics.HasError() {
		t.Fatal("expected malformed API data to produce a diagnostic")
	}
	if !strings.Contains(diagnostics[0].Summary, `field "metrics"`) {
		t.Fatalf("unexpected diagnostic: %s", diagnostics[0].Summary)
	}
}

func TestInstallationReadMissingTools(t *testing.T) {
	for _, tc := range []struct {
		name      string
		service   string
		extra     map[string]interface{}
		wantError bool
	}{
		{"status only", "keepalived", nil, false},
		{"partial flags", "keepalived", map[string]interface{}{Docker: 1}, false},
		{"invalid flag", "keepalived", map[string]interface{}{Checker: nil}, true},
		{"different service", "keepalived", map[string]interface{}{Service: "nginx"}, true},
		{"different server", "keepalived", map[string]interface{}{ServerField: 12}, true},
		{"missing required flags", "haproxy", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := newTestConfig(t, func(w http.ResponseWriter, r *http.Request) {
				resp := map[string]interface{}{Service: tc.service, ServerField: 11, "status": "running", "Process": "1"}
				for key, value := range tc.extra {
					resp[key] = value
				}
				writeTestJSON(t, w, resp)
			})
			d := schema.TestResourceDataRaw(t, resourceServiceInstallation().Schema, map[string]interface{}{
				Service: tc.service, ServerField: 11, Checker: true, AutoStart: true,
			})
			d.SetId("11-" + tc.service)
			diags := resourceServiceInstallationRead(t.Context(), d, config)
			if diags.HasError() != tc.wantError {
				t.Fatalf("unexpected diagnostics: %v", diags)
			}
			if !tc.wantError && (d.Get(AutoStart) != true || d.Get(Checker) != true || d.Get(Docker) != (tc.extra[Docker] == 1)) {
				t.Fatal("refresh did not preserve missing flags or update present flags")
			}
		})
	}
}
