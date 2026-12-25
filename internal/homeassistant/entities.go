package homeassistant

import (
	"encoding/json"
	"regexp"
	"strings"
)

// Station is one selected station with the newest value of each field the owner
// wants. Values are SI: Home Assistant converts them to the user's units.
type Station struct {
	Key    string
	Name   string
	Model  string
	Fields []string
	Values map[string]float64
}

type kind struct{ name, class, unit, stateClass string }

var kinds = map[string]kind{
	"temp_c":               {"Temperature", "temperature", "°C", "measurement"},
	"humidity_pct":         {"Humidity", "humidity", "%", "measurement"},
	"pressure_station_hpa": {"Station pressure", "atmospheric_pressure", "hPa", "measurement"},
	"wind_speed_ms":        {"Wind speed", "wind_speed", "m/s", "measurement"},
	"wind_gust_ms":         {"Wind gust", "wind_speed", "m/s", "measurement"},
	"wind_dir_deg":         {"Wind direction", "", "°", ""},
	"rain_mm":              {"Rain total", "precipitation", "mm", "total_increasing"},
	"uv_index":             {"UV index", "", "", "measurement"},
	"light_lux":            {"Illuminance", "illuminance", "lx", "measurement"},
	"solar_wm2":            {"Solar irradiance", "irradiance", "W/m²", "measurement"},
	"lightning_count":      {"Lightning strikes", "", "", "total_increasing"},
	"lightning_km":         {"Lightning distance", "distance", "km", "measurement"},
}

var reSlug = regexp.MustCompile(`[^a-zA-Z0-9]+`)

func slug(s string) string { return strings.Trim(reSlug.ReplaceAllString(s, "_"), "_") }

type message struct {
	topic   string
	payload []byte
}

func statusTopic(id string) string { return "pwsgw/" + id + "/status" }

// messages builds the discovery configs and state updates for the stations. A
// field gets a sensor once it has a value or has been announced before, so a
// quiet sensor does not disappear.
func messages(id string, stations []Station, announced map[string]bool) (configs, states []message) {
	for _, s := range stations {
		node := "pwsgw_" + id + "_" + slug(s.Key)
		state := "pwsgw/" + id + "/" + slug(s.Key)
		name := s.Name
		if name == "" {
			name = s.Model + " " + s.Key
		}
		for _, field := range s.Fields {
			k, known := kinds[field]
			topic := "homeassistant/sensor/" + node + "/" + field + "/config"
			if _, ok := s.Values[field]; !known || (!ok && !announced[topic]) {
				continue
			}
			c := map[string]any{
				"name":               k.name,
				"unique_id":          node + "_" + field,
				"state_topic":        state,
				"value_template":     "{{ value_json." + field + " | default(None) }}",
				"availability_topic": statusTopic(id),
				"expire_after":       1800,
				"device": map[string]any{
					"identifiers":  []string{node},
					"name":         name,
					"model":        s.Model,
					"manufacturer": "WxAlerts PWS Gateway",
				},
			}
			for key, v := range map[string]string{"device_class": k.class, "unit_of_measurement": k.unit, "state_class": k.stateClass} {
				if v != "" {
					c[key] = v
				}
			}
			payload, err := json.Marshal(c)
			if err != nil {
				continue
			}
			configs = append(configs, message{topic, payload})
		}
		if len(s.Values) > 0 {
			if payload, err := json.Marshal(s.Values); err == nil {
				states = append(states, message{state, payload})
			}
		}
	}
	return configs, states
}
