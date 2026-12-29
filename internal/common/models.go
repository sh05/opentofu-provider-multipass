package common

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// FlexString unmarshals a JSON string, number, or null into a string.
type FlexString string

func (f *FlexString) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*f = ""
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		*f = FlexString(s)
		return nil
	}
	var num json.Number
	if err := json.Unmarshal(trimmed, &num); err != nil {
		return fmt.Errorf("cannot unmarshal %s into FlexString: %w", string(trimmed), err)
	}
	*f = FlexString(num.String())
	return nil
}

// FlexInt64 unmarshals a JSON integer, numeric string, or null into an int64.
type FlexInt64 int64

func (f *FlexInt64) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*f = 0
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		s = strings.TrimSpace(s)
		if s == "" {
			*f = 0
			return nil
		}
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return fmt.Errorf("cannot parse %q as int64: %w", s, err)
		}
		*f = FlexInt64(v)
		return nil
	}
	var v int64
	if err := json.Unmarshal(trimmed, &v); err != nil {
		return fmt.Errorf("cannot unmarshal %s into FlexInt64: %w", string(trimmed), err)
	}
	*f = FlexInt64(v)
	return nil
}

// DiskInfo represents usage information for a single disk device.
type DiskInfo struct {
	Used  FlexInt64 `json:"used,omitempty"`
	Total FlexInt64 `json:"total,omitempty"`
}

// DisksMap unmarshals Multipass disks from either an object ({"sda1": {...}})
// or an array of objects ([{"sda1": {...}}], as emitted by Multipass 1.17+).
type DisksMap map[string]DiskInfo

func (d *DisksMap) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*d = nil
		return nil
	}

	switch trimmed[0] {
	case '{':
		var m map[string]DiskInfo
		if err := json.Unmarshal(trimmed, &m); err != nil {
			return err
		}
		*d = DisksMap(m)
		return nil
	case '[':
		var items []map[string]DiskInfo
		if err := json.Unmarshal(trimmed, &items); err != nil {
			return err
		}
		result := make(DisksMap)
		for _, item := range items {
			for k, v := range item {
				result[k] = v
			}
		}
		*d = result
		return nil
	default:
		return fmt.Errorf("cannot unmarshal %s into DisksMap", string(trimmed))
	}
}

// MemoryInfo represents memory usage information from multipass info.
// Older versions use "used" while newer versions (1.17+) use "usage".
type MemoryInfo struct {
	Used  FlexInt64 `json:"used,omitempty"`
	Usage FlexInt64 `json:"usage,omitempty"`
	Total FlexInt64 `json:"total,omitempty"`
}

// MountInfo represents a mount entry returned by multipass info.
type MountInfo struct {
	SourcePath  string   `json:"source_path"`
	UIDMappings []string `json:"uid_mappings,omitempty"`
	GIDMappings []string `json:"gid_mappings,omitempty"`
}

// MountOptions represents options for mounting a host directory into an instance.
type MountOptions struct {
	Source  string
	Target  string
	Type    string   // "classic" or "native" (optional)
	UIDMaps []string // "<host>:<instance>"
	GIDMaps []string // "<host>:<instance>"
}

// MultipassInstance represents a Multipass VM instance.
type MultipassInstance struct {
	Name         string               `json:"name"`
	State        string               `json:"state"`
	IPv4         []string             `json:"ipv4,omitempty"`
	Release      string               `json:"release,omitempty"`
	ImageRelease string               `json:"image_release,omitempty"`
	ImageHash    string               `json:"image_hash,omitempty"`
	CPUCount     FlexString           `json:"cpu_count,omitempty"`
	Load         []float64            `json:"load,omitempty"`
	Disks        DisksMap             `json:"disks,omitempty"`
	Memory       *MemoryInfo          `json:"memory,omitempty"`
	Mounts       map[string]MountInfo `json:"mounts,omitempty"`
}

// MultipassInstanceList represents the list response from multipass list.
type MultipassInstanceList struct {
	List []MultipassInstance `json:"list"`
}

// MultipassInstanceInfo represents detailed info from multipass info.
// Supports both object entries ({"vm": {...}}) and single-element array entries ({"vm": [{...}]}).
type MultipassInstanceInfo struct {
	Info   map[string]MultipassInstance `json:"info"`
	Errors []string                     `json:"errors,omitempty"`
}

func (m *MultipassInstanceInfo) UnmarshalJSON(data []byte) error {
	var raw struct {
		Info   map[string]json.RawMessage `json:"info"`
		Errors []string                   `json:"errors,omitempty"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}

	m.Errors = raw.Errors
	m.Info = make(map[string]MultipassInstance, len(raw.Info))

	for name, entry := range raw.Info {
		trimmed := bytes.TrimSpace(entry)
		if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
			continue
		}
		switch trimmed[0] {
		case '{':
			var inst MultipassInstance
			if err := json.Unmarshal(trimmed, &inst); err != nil {
				return fmt.Errorf("failed to unmarshal info for instance %q: %w", name, err)
			}
			m.Info[name] = inst
		case '[':
			var insts []MultipassInstance
			if err := json.Unmarshal(trimmed, &insts); err != nil {
				return fmt.Errorf("failed to unmarshal info array for instance %q: %w", name, err)
			}
			if len(insts) > 0 {
				m.Info[name] = insts[0]
			}
		default:
			return fmt.Errorf("unexpected JSON value for instance %q: %s", name, string(trimmed))
		}
	}

	return nil
}

// NetworkOptions represents a --network interface specification for multipass launch.
type NetworkOptions struct {
	Name string
	Mode string // "auto" or "manual" (optional)
	MAC  string // optional hardware address
}

// MultipassNetwork represents a host network entry from multipass networks --format json.
type MultipassNetwork struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Description string `json:"description"`
}

// MultipassNetworkList represents the list response from multipass networks.
type MultipassNetworkList struct {
	List []MultipassNetwork `json:"list"`
}

// LaunchOptions represents options for launching a new instance.
type LaunchOptions struct {
	Name             string
	Image            string
	CPU              string
	Memory           string
	Disk             string
	CloudInit        string
	CloudInitContent string
	Bridged          bool
	Networks         []NetworkOptions
	Timeout          string // Multipass launch timeout (e.g., "5m", "10m")
}
