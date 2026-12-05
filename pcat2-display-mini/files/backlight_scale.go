package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func backlightHardwareMax() int {
	path := filepath.Join(filepath.Dir(utilCovBacklightPath), "max_brightness")
	if raw, err := os.ReadFile(path); err == nil {
		if maximum, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 32); err == nil && maximum > 0 {
			return int(maximum)
		}
	}
	return 100
}
