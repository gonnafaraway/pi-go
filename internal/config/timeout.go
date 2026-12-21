package config

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

func timeoutSetting(key string, raw json.RawMessage, fallback time.Duration) (time.Duration, error) {
	if len(raw) == 0 {
		return fallback, nil
	}
	text := string(raw)
	if raw[0] == '"' {
		if err := json.Unmarshal(raw, &text); err != nil {
			return 0, err
		}
		text = strings.TrimSpace(text)
		if strings.EqualFold(text, "disabled") {
			return 0, nil
		}
	}
	ms, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(ms) || ms < 0 || ms > float64(math.MaxInt64/int64(time.Millisecond)) {
		return 0, fmt.Errorf("invalid %s setting", key)
	}
	return time.Duration(ms) * time.Millisecond, nil
}
