package roxywi

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

func TestHaproxyListRefreshAndDelete(t *testing.T) {
	config := newTestConfig(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case "GET":
			if r.URL.Path != "/api/service/haproxy/list/office-east.lst/black" || r.URL.Query().Get(GroupIDField) != "7" {
				t.Errorf("incorrect list URL %s", r.URL)
			}
			writeTestJSON(t, w, map[string]interface{}{
				NameField: "office-east.lst", GroupIDField: 7, ColorField: "black", "data": "192.0.2.1\n",
			})
		case "DELETE":
			var payload map[string]interface{}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Error(err)
			}
			if payload[ServerIpField] != "192.0.2.11" || payload[GroupIDField] != float64(7) || payload[NameField] != "office-east" || payload[ColorField] != "black" {
				t.Errorf("incorrect delete payload: %v", payload)
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected request %s", r.Method)
		}
	})
	d := schema.TestResourceDataRaw(t, resourceHaproxyList().Schema, map[string]interface{}{
		NameField: "office-east", ColorField: "black", ServerIpField: "192.0.2.11", ActionField: "reload", ContentField: "old",
	})
	d.SetId("7-black-office-east.lst")
	if diags := resourceHaproxyListRead(t.Context(), d, config); diags.HasError() {
		t.Fatal(diags)
	}
	if d.Get(ContentField) != "192.0.2.1\n" || d.Get(ActionField) != "reload" || d.Get(GroupIDField) != 7 {
		t.Fatal("refresh did not preserve the action or load content and group")
	}
	if diags := resourceHaproxyListDelete(t.Context(), d, config); diags.HasError() || d.Id() != "" {
		t.Fatalf("delete: %v", diags)
	}
}

func TestHaproxyListImportAndContent(t *testing.T) {
	for _, tc := range []struct {
		name      string
		result    map[string]interface{}
		want      string
		wantError bool
	}{
		{"empty", map[string]interface{}{"data": "", ContentField: "older"}, "", false},
		{"legacy", map[string]interface{}{ContentField: "192.0.2.2"}, "192.0.2.2", false},
		{"missing", map[string]interface{}{}, "original", true},
		{"null", map[string]interface{}{"data": nil}, "original", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := newTestConfig(t, func(w http.ResponseWriter, r *http.Request) { writeTestJSON(t, w, tc.result) })
			resource := resourceHaproxyList()
			d := schema.TestResourceDataRaw(t, resource.Schema, map[string]interface{}{ContentField: "original"})
			d.SetId("1-white-sample.lst|192.0.2.11")
			if _, err := resource.Importer.StateContext(t.Context(), d, config); err != nil {
				t.Fatal(err)
			}
			diags := resourceHaproxyListRead(t.Context(), d, config)
			if !tc.wantError && (d.Get(ActionField) != "save" || !resource.Schema[NameField].DiffSuppressFunc("", d.Get(NameField).(string), "sample", d)) {
				t.Fatal("import would change the default action or replace the same list")
			}
			if diags.HasError() != tc.wantError || d.Id() != "1-white-sample.lst" || d.Get(ServerIpField) != "192.0.2.11" || d.Get(ContentField) != tc.want {
				t.Fatalf("unexpected state after read: %v", diags)
			}
		})
	}
}

func TestHaproxyListRestoreMissingTarget(t *testing.T) {
	resource := resourceHaproxyList()
	values := map[string]interface{}{NameField: "office", ColorField: "black", ContentField: "192.0.2.1", ServerIpField: "192.0.2.11"}
	for _, previous := range []string{"", "192.0.2.10"} {
		d := schema.TestResourceDataRaw(t, resource.Schema, values)
		d.SetId("1-black-office.lst")
		if err := d.Set(ServerIpField, previous); err != nil {
			t.Fatal(err)
		}
		diff, err := resource.Diff(t.Context(), d.State(), terraform.NewResourceConfigRaw(values), nil)
		if err != nil || diff.Empty() || diff.RequiresNew() != (previous != "") {
			t.Fatalf("unexpected replacement for previous server %q: %v, %v", previous, diff, err)
		}
	}
}

func TestHaproxyListContentDiff(t *testing.T) {
	suppress := resourceHaproxyList().Schema[ContentField].DiffSuppressFunc
	got := "# office\n192.0.2.0/24\n2001:db8::1\n"
	if !suppress("", got, " # office \r\n192.0.2.10/24\r\n2001:0db8::1/128", nil) {
		t.Fatal("equivalent list causes a perpetual diff")
	}
	for _, next := range []string{"", "# changed\n192.0.2.0/24\n2001:db8::1", "# office\n192.0.2.0/25\n2001:db8::1"} {
		if suppress("", got, next, nil) {
			t.Error("suppressed a real entry or comment change")
		}
	}
}
