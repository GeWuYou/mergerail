package domain

import (
	"fmt"
	"strconv"
	"strings"
)

const (
	maxDedupWindowSec    = 86400
	maxCooldownSec       = 86400
	maxDigestIntervalSec = 86400
)

// ExtractConfigString reads a trimmed string value from a channel config map.
func ExtractConfigString(cfg map[string]any, key string) string {
	if cfg == nil {
		return ""
	}
	if v, ok := cfg[key].(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

// ExtractConfigInt reads a non-negative integer setting from a channel config map.
func ExtractConfigInt(cfg map[string]any, key string) (int, bool, error) {
	if cfg == nil {
		return 0, false, nil
	}
	raw, ok := cfg[key]
	if !ok || raw == nil {
		return 0, false, nil
	}
	switch v := raw.(type) {
	case int:
		return v, true, nil
	case int64:
		return int(v), true, nil
	case float64:
		if v != float64(int(v)) {
			return 0, true, fmt.Errorf("%w: config.%s must be an integer", ErrInvalidPolicy, key)
		}
		return int(v), true, nil
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return 0, false, nil
		}
		n, err := strconv.Atoi(trimmed)
		if err != nil {
			return 0, true, fmt.Errorf("%w: config.%s must be an integer", ErrInvalidPolicy, key)
		}
		return n, true, nil
	default:
		return 0, true, fmt.Errorf("%w: config.%s must be an integer", ErrInvalidPolicy, key)
	}
}

// ExtractConfigBool reads an optional boolean setting from a channel config map.
func ExtractConfigBool(cfg map[string]any, key string) bool {
	if cfg == nil {
		return false
	}
	if b, ok := cfg[key].(bool); ok {
		return b
	}
	return false
}

func validateChannelDeliveryControls(cfg map[string]any) error {
	specs := []struct {
		key  string
		maxV int
	}{
		{"dedup_window_sec", maxDedupWindowSec},
		{"cooldown_sec", maxCooldownSec},
		{"digest_interval_sec", maxDigestIntervalSec},
	}
	for _, spec := range specs {
		v, present, err := ExtractConfigInt(cfg, spec.key)
		if err != nil {
			return err
		}
		if present && (v < 0 || v > spec.maxV) {
			return fmt.Errorf("%w: config.%s must be in 0..%d", ErrInvalidPolicy, spec.key, spec.maxV)
		}
	}
	return nil
}
