package quotaquery

import (
	"encoding/json"
	"regexp"
	"time"

	"github.com/MoeForge/moego/ojson"
)

var windowName = regexp.MustCompile(`^[a-z0-9_]{1,80}$`)

// UsageWindows drops unrelated upstream fields before returning data to a plugin.
func UsageWindows(raw json.RawMessage) (json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return nil, ErrUnavailable
	}
	out := make(map[string]any)
	for name, rawWindow := range fields {
		if !windowName.MatchString(name) {
			continue
		}
		var window struct {
			Used    *float64 `json:"utilization"`
			Reset   *string  `json:"resets_at"`
			Seconds *int64   `json:"limit_window_seconds"`
		}
		if json.Unmarshal(rawWindow, &window) != nil || window.Used == nil || *window.Used < 0 || *window.Used > 100 {
			continue
		}
		value := map[string]any{"utilization": *window.Used}
		var rawFields map[string]json.RawMessage
		if json.Unmarshal(rawWindow, &rawFields) != nil {
			continue
		}
		if reset, ok := rawFields["resets_at"]; ok && ojson.ParseBytes(reset).Type == ojson.Null {
			value["resets_at"] = nil
		}
		if window.Reset != nil {
			if at, err := time.Parse(time.RFC3339, *window.Reset); err == nil {
				value["resets_at"] = at.Format(time.RFC3339Nano)
			}
		}
		if window.Seconds != nil && *window.Seconds > 0 {
			value["limit_window_seconds"] = *window.Seconds
		}
		out[name] = value
		if len(out) > 64 {
			return nil, ErrUnavailable
		}
	}
	if len(out) == 0 {
		return nil, ErrUnavailable
	}
	return json.Marshal(out)
}
