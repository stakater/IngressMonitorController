package uptime

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	Http "net/http"
	"net/url"

	gocache "github.com/patrickmn/go-cache"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	endpointmonitorv1alpha1 "github.com/stakater/IngressMonitorController/v2/api/v1alpha1"
	"github.com/stakater/IngressMonitorController/v2/pkg/config"
	"github.com/stakater/IngressMonitorController/v2/pkg/http"
	"github.com/stakater/IngressMonitorController/v2/pkg/models"
	"github.com/stakater/IngressMonitorController/v2/pkg/util"
)

var cache = gocache.New(5*time.Minute, 5*time.Minute)
var log = logf.Log.WithName("uptime-monitor")

type UpTimeMonitorService struct {
	apiKey        string
	url           string
	alertContacts string
}

func (monitor *UpTimeMonitorService) Equal(oldMonitor models.Monitor, newMonitor models.Monitor) bool {

	// using processed config to avoid unnecessary update call because of default values
	// like contacts and sorted locations
	if !(reflect.DeepEqual(monitor.processProviderConfig(oldMonitor), monitor.processProviderConfig(newMonitor))) {
		log.Info(fmt.Sprintf("There are some new changes in %s monitor", newMonitor.Name))
		return false
	}
	return true
}

func (monitor *UpTimeMonitorService) Setup(p config.Provider) {
	monitor.apiKey = p.ApiKey
	monitor.url = p.ApiURL
	monitor.alertContacts = p.AlertContacts
}

func (monitor *UpTimeMonitorService) GetAll() ([]models.Monitor, error) {
	var monitors []UptimeMonitorMonitor
	headers := make(map[string]string)
	headers["Authorization"] = "Token " + monitor.apiKey
	headers["Content-Type"] = "application/json"
	pageNo := 1
	val := "notNull"
	next := &val

	cached, found := cache.Get("uptime-checks")
	if found {
		return UptimeMonitorMonitorsToBaseMonitorsMapper(cached.([]UptimeMonitorMonitor)), nil
	}

	for next != nil {
		var f UptimeMonitorGetMonitorsResponse
		checksUrl := fmt.Sprintf("%schecks/?page=%d", monitor.url, pageNo)
		client := http.CreateHttpClient(checksUrl)
		response := client.GetUrl(headers, []byte(""))
		if response.StatusCode != Http.StatusOK {
			return nil, fmt.Errorf("uptime API returned status %d", response.StatusCode)
		}
		err := json.Unmarshal(response.Bytes, &f)
		if err != nil {
			return nil, fmt.Errorf("could not unmarshal uptime response: %v", err)
		}
		monitors = append(monitors, f.Monitors...)
		pageNo++
		next = f.Next
	}
	cache.Set("uptime-checks", monitors, gocache.DefaultExpiration)
	return UptimeMonitorMonitorsToBaseMonitorsMapper(monitors), nil
}

func (monitor *UpTimeMonitorService) GetByName(name string) (*models.Monitor, error) {
	monitors, err := monitor.GetAll()
	if err != nil {
		return nil, err
	}
	for _, m := range monitors {
		if m.Name == name {
			return &m, nil
		}
	}
	return nil, nil
}

func (monitor *UpTimeMonitorService) Add(m models.Monitor) {

	defer cache.Flush()
	action := "checks/add-http/"
	client := http.CreateHttpClient(monitor.url + action)

	headers := make(map[string]string)
	headers["Authorization"] = "Token " + monitor.apiKey
	headers["Content-Type"] = "application/json"
	headers["Accepts"] = "application/json"

	body := monitor.processProviderConfig(m)

	jsonBody, err := json.Marshal(body)
	if err == nil {
		log.Info(string(jsonBody))
		response := client.PostUrl(headers, jsonBody)

		if response.StatusCode == Http.StatusOK {
			var f UptimeMonitorMonitorResponse

			err := json.Unmarshal(response.Bytes, &f)
			if err != nil {
				log.Info("Failed to Unmarshal Response Json Object")
			}

			if !f.Errors {
				log.Info("Monitor Added: " + m.Name)
			} else {
				log.Info("Monitor couldn't be added: " + m.Name +
					"Response: ")
				log.Info(string(response.Bytes))
			}
		} else {
			log.Info("AddMonitor Request failed. Status Code: " + strconv.Itoa(response.StatusCode) + "\n" + string(response.Bytes))
		}
	} else {
		log.Info(err.Error())
	}

}

func (monitor *UpTimeMonitorService) Update(m models.Monitor) {

	log.Info("Updating Monitor: " + m.Name)
	defer cache.Flush()

	action := "checks/" + m.ID + "/"
	client := http.CreateHttpClient(monitor.url + action)

	headers := make(map[string]string)
	headers["Authorization"] = "Token " + monitor.apiKey
	headers["Content-Type"] = "application/json"

	body := monitor.processProviderConfig(m)

	jsonBody, err := json.Marshal(body)
	log.Info(string(jsonBody))
	if err == nil {
		response := client.PutUrl(headers, jsonBody)

		if response.StatusCode == Http.StatusOK {
			var f UptimeMonitorMonitorResponse
			err := json.Unmarshal(response.Bytes, &f)
			if err != nil {
				log.Info("Failed to Unmarshal Response Json Object")
			}
			if !f.Errors {
				log.Info("Monitor Updated: " + m.Name)
			} else {
				log.Info("Monitor couldn't be updated: " + m.Name)
			}
		} else {
			log.Info("UpdateMonitor Request failed. Status Code: " + strconv.Itoa(response.StatusCode))
		}
	} else {
		log.Info("Failed to Marshal JSON Object")
	}
}

func (monitor *UpTimeMonitorService) Remove(m models.Monitor) {

	defer cache.Flush()
	action := "checks/" + m.ID + "/"

	client := http.CreateHttpClient(monitor.url + action)

	headers := make(map[string]string)
	headers["Authorization"] = "Token " + monitor.apiKey
	headers["Content-Type"] = "application/json"

	response := client.DeleteUrl(headers, []byte(""))

	if response.StatusCode == Http.StatusOK {
		var f UptimeMonitorMonitorResponse
		err := json.Unmarshal(response.Bytes, &f)
		if err != nil {
			log.Error(err, "Unable to unmarshal JSON")
		}
		if !f.Errors {
			log.Info("Monitor Removed: " + m.Name)
		} else {
			log.Info("Monitor couldn't be removed: " + m.Name)
		}
	} else {
		log.Info("RemoveMonitor Request failed. Status Code: " + strconv.Itoa(response.StatusCode))
	}
}

func (monitor *UpTimeMonitorService) processProviderConfig(m models.Monitor) map[string]interface{} {

	// Retrieve provider configuration
	providerConfig, _ := m.Config.(*endpointmonitorv1alpha1.UptimeConfig)

	body := make(map[string]interface{})
	body["name"] = m.Name
	unEscapedURL, _ := url.QueryUnescape(m.URL)
	body["msp_address"] = unEscapedURL

	if providerConfig != nil && providerConfig.Interval > 0 {
		body["msp_interval"] = strconv.Itoa(providerConfig.Interval)
	} else {
		body["msp_interval"] = 5 // by default interval check is 5 minutes
	}

	// sorting locations which is useful during Equal method used in Update.
	if providerConfig != nil && len(providerConfig.Locations) != 0 {
		body["locations"] = util.SplitAndSort(providerConfig.Locations, ",")
	} else {
		locations := strings.Split("US-East,US-West,GBR", ",") // by default 3 lcoations for a check
		sort.Strings(locations)
		body["locations"] = locations
	}

	if providerConfig != nil && len(providerConfig.Contacts) != 0 {
		body["contact_groups"] = util.SplitAndSort(providerConfig.Contacts, ",")
	} else if len(monitor.alertContacts) != 0 {
		body["contact_groups"] = util.SplitAndSort(monitor.alertContacts, ",") // alertContacts of the provider in config.yaml
	} else {
		body["contact_groups"] = strings.Split("Default", ",") // use default use email as a contact
	}

	if providerConfig != nil && len(providerConfig.Tags) != 0 {
		body["tags"] = util.SplitAndSort(providerConfig.Tags, ",")
	}

	return body

}
