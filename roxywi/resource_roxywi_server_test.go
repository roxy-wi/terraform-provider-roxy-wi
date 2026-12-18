package roxywi

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

const testFingerprint = "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

func testServerData(t *testing.T, fingerprint string) *schema.ResourceData {
	t.Helper()
	values := map[string]interface{}{
		HostnameField: "edge", IPField: "192.0.2.33", PortField: 2222,
		CredIDField: 11, GroupIDField: 1, EnabledField: true,
	}
	if fingerprint != "" {
		values[SSHHostKeyFingerprintField] = fingerprint
	}
	return schema.TestResourceDataRaw(t, resourceServer().Schema, values)
}

func TestServerCreateWithAndWithoutHostKeyChallenge(t *testing.T) {
	for _, challenge := range []bool{false, true} {
		name, fingerprint := "legacy", ""
		if challenge {
			name, fingerprint = "confirmed", testFingerprint
		}
		t.Run(name, func(t *testing.T) {
			d := testServerData(t, fingerprint)
			expected := map[string]interface{}{
				HostnameField: "edge", IPField: "192.0.2.33", PortField: float64(2222),
				CredIDField: float64(11), GroupIDField: float64(1), EnabledField: float64(1), DescriptionField: "",
			}
			var posts atomic.Int32
			config := newTestConfig(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.Method + " " + r.URL.Path {
				case "POST /api/server":
					attempt := posts.Add(1)
					var got map[string]interface{}
					if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
						t.Error(err)
						return
					}
					token, present := got["ssh_host_key_confirmation"]
					delete(got, "ssh_host_key_confirmation")
					if !reflect.DeepEqual(got, expected) {
						t.Error("unexpected server form")
					}
					if attempt == 1 && present {
						t.Error("sent a confirmation before the challenge")
					}
					if challenge && attempt == 1 {
						w.WriteHeader(http.StatusConflict)
						writeTestJSON(t, w, map[string]interface{}{
							"code": "ssh_host_key_confirmation_required", "confirmation": "temporary",
							"host_key": map[string]interface{}{"host": "192.0.2.33", "port": 2222, "fingerprint": testFingerprint},
						})
						return
					}
					if challenge && token != "temporary" {
						t.Error("missing confirmation")
					}
					writeTestJSON(t, w, map[string]int{"id": 42})
				case "GET /api/server/42":
					if r.URL.Query().Get(GroupIDField) != "1" {
						t.Error("missing server group")
					}
					writeTestJSON(t, w, map[string]interface{}{
						HostnameField: "edge", IPField: "192.0.2.33", PortField: 2222, EnabledField: 1,
						CredIDField: 11, GroupIDField: "1", DescriptionField: nil,
					})
				default:
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
					w.WriteHeader(http.StatusBadRequest)
				}
			})
			if diags := resourceServerCreate(t.Context(), d, config); diags.HasError() {
				t.Fatal(diags)
			}
			if d.Id() != "42" || d.Get(GroupIDField) != 1 || d.Get(SSHHostKeyFingerprintField) != fingerprint || int(posts.Load()) != 1+boolToInt(challenge) {
				t.Fatal("incorrect create or refresh")
			}
		})
	}
}

func TestServerKeyRotationRetriesAfterRejectedPin(t *testing.T) {
	const replacement = "SHA256:BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBA"
	d := testServerData(t, testFingerprint)
	d.SetId("42")
	resource := resourceServer()
	values := map[string]interface{}{
		HostnameField: "edge", IPField: "192.0.2.33", PortField: 2222,
		CredIDField: 11, GroupIDField: 1, EnabledField: true,
		SSHHostKeyFingerprintField: replacement,
	}
	var requests atomic.Int32
	config := newTestConfig(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" && r.URL.Path == "/api/server/42" {
			writeTestJSON(t, w, serverPayload(d))
			return
		}
		if r.Method != "POST" || r.URL.Path != "/api/server/42/ssh-host-key" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		var form map[string]string
		if err := json.NewDecoder(r.Body).Decode(&form); err != nil {
			t.Error(err)
			return
		}
		switch requests.Add(1) {
		case 1:
			writeTestJSON(t, w, map[string]string{"status": "ok", "fingerprint": testFingerprint})
		case 2:
			w.WriteHeader(http.StatusConflict)
			writeTestJSON(t, w, map[string]interface{}{
				"code": "ssh_host_key_confirmation_required", "confirmation": "rotation",
				"host_key": map[string]interface{}{"host": "192.0.2.33", "port": 2222, "fingerprint": replacement},
			})
		case 3:
			if len(form) != 1 || form["ssh_host_key_confirmation"] != "rotation" {
				t.Error("unexpected rotation payload")
			}
			writeTestJSON(t, w, map[string]string{"status": "ok", "fingerprint": replacement})
		default:
			t.Error("unexpected additional confirmation")
		}
	})
	state := d.State()
	for attempt, want := range []string{testFingerprint, replacement} {
		diff, err := resource.Diff(t.Context(), state, terraform.NewResourceConfigRaw(values), config)
		if err != nil || diff.Empty() || diff.RequiresNew() {
			t.Fatalf("expected a pending key update, got %v, %v", diff, err)
		}
		next, diags := resource.Apply(t.Context(), state, diff, config)
		if diags.HasError() != (attempt == 0) || next == nil || next.Attributes[SSHHostKeyFingerprintField] != want {
			t.Fatalf("incorrect fingerprint after attempt %d: %v", attempt+1, diags)
		}
		state = next
	}
	if requests.Load() != 3 {
		t.Fatal("expected one rejection, one challenge and one confirmation")
	}
}

func TestServerRejectsUntrustedOrRepeatedChallenges(t *testing.T) {
	const code = "ssh_host_key_confirmation_required"
	for _, tc := range []struct {
		name, pin, host, code string
		port                  int
		posts                 int32
	}{
		{"missing pin", "", "192.0.2.33", code, 2222, 1},
		{"wrong pin", "SHA256:" + strings.Repeat("B", 43), "192.0.2.33", code, 2222, 1},
		{"wrong host", testFingerprint, "192.0.2.34", code, 2222, 1},
		{"wrong port", testFingerprint, "192.0.2.33", code, 22, 1},
		{"other conflict", testFingerprint, "192.0.2.33", "duplicate", 2222, 1},
		{"repeated challenge", testFingerprint, "192.0.2.33", code, 2222, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := testServerData(t, tc.pin)
			var posts atomic.Int32
			config := newTestConfig(t, func(w http.ResponseWriter, r *http.Request) {
				if posts.Add(1) > tc.posts {
					t.Error("unexpected retry")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				w.WriteHeader(http.StatusConflict)
				writeTestJSON(t, w, map[string]interface{}{
					"code": tc.code, "confirmation": "secret-token", "error": "secret-detail",
					"host_key": map[string]interface{}{"host": tc.host, "port": tc.port, "fingerprint": testFingerprint},
				})
			})
			diags := resourceServerCreate(t.Context(), d, config)
			if !diags.HasError() || posts.Load() != tc.posts || d.Id() != "" {
				t.Fatal("expected failure without creating a server")
			}
			if strings.Contains(diags[0].Summary+diags[0].Detail, "secret") {
				t.Fatal("sensitive API response exposed")
			}
		})
	}
}
