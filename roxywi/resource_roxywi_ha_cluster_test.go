package roxywi

import "testing"

func TestFlattenHAServices(t *testing.T) {
	services, err := flattenHAServices(map[string]interface{}{
		"nginx":   map[string]interface{}{DockerField: float64(0), EnabledField: float64(1)},
		"haproxy": map[string]interface{}{DockerField: float64(1), EnabledField: float64(1)},
	})
	if err != nil {
		t.Fatalf("flattenHAServices: %v", err)
	}
	if len(services) != 2 {
		t.Fatalf("expected two services, got %d", len(services))
	}
	if services[0][NameField] != "haproxy" || services[1][NameField] != "nginx" {
		t.Fatalf("services are not sorted deterministically: %#v", services)
	}
	if services[0][DockerField] != true || services[1][DockerField] != false {
		t.Fatalf("service flags were not converted: %#v", services)
	}
}

func TestFlattenHAServicesRejectsUnexpectedShape(t *testing.T) {
	if _, err := flattenHAServices([]interface{}{}); err == nil {
		t.Fatal("expected unexpected services shape to fail")
	}
}

func TestOrderedHAServices(t *testing.T) {
	services := []map[string]interface{}{
		{NameField: "apache", EnabledField: false},
		{NameField: "haproxy", EnabledField: true},
		{NameField: "nginx", EnabledField: false},
	}
	got := orderedHAServices(services, []interface{}{services[2], services[1]})
	if len(got) != 2 || got[0][NameField] != "nginx" || got[1][NameField] != "haproxy" {
		t.Fatalf("configuration order or disabled defaults changed: %v", got)
	}
	got = orderedHAServices(services, nil)
	if len(got) != 1 || got[0][NameField] != "haproxy" {
		t.Fatalf("expected enabled service on import: %v", got)
	}
}

func TestInvalidHAServerReturnsError(t *testing.T) {
	for _, server := range []map[string]interface{}{
		{IDField: 1, MasterField: true},
		{IDField: 1, EthField: "eth0", MasterField: 2},
		{IDField: nil, EthField: "eth0", MasterField: 0},
	} {
		if _, err := parseServersResult([]map[string]interface{}{server}); err == nil {
			t.Errorf("accepted invalid server: %v", server)
		}
	}
}
