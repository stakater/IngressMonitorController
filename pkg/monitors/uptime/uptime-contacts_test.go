package uptime

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	endpointmonitorv1alpha1 "github.com/stakater/IngressMonitorController/v2/api/v1alpha1"
	"github.com/stakater/IngressMonitorController/v2/pkg/config"
	"github.com/stakater/IngressMonitorController/v2/pkg/models"
)

// These tests run offline, they don't need a test config or an Uptime account.

func TestContactGroupsSentToUptime(t *testing.T) {
	tests := []struct {
		name          string
		alertContacts string
		uptimeConfig  *endpointmonitorv1alpha1.UptimeConfig
		want          []string
	}{
		{"monitor contacts win", "Global", &endpointmonitorv1alpha1.UptimeConfig{Contacts: "Own"}, []string{"Own"}},
		{"provider contacts are the fallback", "Global", &endpointmonitorv1alpha1.UptimeConfig{}, []string{"Global"}},
		{"several provider contacts", "Ops,Dev", &endpointmonitorv1alpha1.UptimeConfig{}, []string{"Dev", "Ops"}},
		{"provider contacts without uptimeConfig", "Global", nil, []string{"Global"}},
		{"Default when nothing is set", "", &endpointmonitorv1alpha1.UptimeConfig{}, []string{"Default"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := map[string][]string{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					ContactGroups []string `json:"contact_groups"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("could not decode request body: %v", err)
				}
				got[r.Method+" "+r.URL.Path] = body.ContactGroups
				_, _ = w.Write([]byte("{}"))
			}))
			defer server.Close()

			service := UpTimeMonitorService{}
			service.Setup(config.Provider{ApiURL: server.URL + "/", AlertContacts: tt.alertContacts})
			m := models.Monitor{ID: "1", Name: "test", URL: "https://example.com", Config: tt.uptimeConfig}
			service.Add(m)
			service.Update(m)

			want := map[string][]string{"POST /checks/add-http/": tt.want, "PUT /checks/1/": tt.want}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("contact groups sent = %v, want %v", got, want)
			}
		})
	}
}

func TestEqualUsesProviderContacts(t *testing.T) {
	service := UpTimeMonitorService{}
	service.Setup(config.Provider{AlertContacts: "Ops,Dev"})

	monitorWith := func(contacts string) models.Monitor {
		return models.Monitor{Name: "test", URL: "https://example.com",
			Config: &endpointmonitorv1alpha1.UptimeConfig{Interval: 5, Locations: "GBR", Contacts: contacts}}
	}
	if !service.Equal(monitorWith("Dev,Ops"), monitorWith("")) {
		t.Error("monitor that already has the provider contacts should not need an update")
	}
	if service.Equal(monitorWith("Default"), monitorWith("")) {
		t.Error("monitor that does not have the provider contacts should need an update")
	}
}

func TestDefaultLocations(t *testing.T) {
	service := UpTimeMonitorService{}
	want := []string{"GBR", "US-East", "US-West"}
	for _, uptimeConfig := range []*endpointmonitorv1alpha1.UptimeConfig{nil, {}} {
		if got := service.processProviderConfig(models.Monitor{Config: uptimeConfig})["locations"]; !reflect.DeepEqual(got, want) {
			t.Errorf("locations = %v, want %v", got, want)
		}
	}
}
