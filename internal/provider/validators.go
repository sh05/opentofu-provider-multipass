package provider

import (
	"context"
	"fmt"
	"math/big"
	"net"
	"regexp"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

const (
	maxInstanceNameLength = 63
	minMemoryBytes        = 512 * 1024 * 1024
	minDiskBytes          = 1024 * 1024 * 1024
)

var (
	instanceNameRegexp = regexp.MustCompile(`^[a-zA-Z]([a-zA-Z0-9-]*[a-zA-Z0-9])?$`)
	sizeRegexp         = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?)([KkMmGg])?$`)
	idMapRegexp        = regexp.MustCompile(`^[0-9]+:[0-9]+$`)
	macAddressRegexp   = regexp.MustCompile(`^([0-9a-fA-F]{2}:){5}[0-9a-fA-F]{2}$`)
)

// instanceNameValidator validates Multipass instance names against CLI rules.
type instanceNameValidator struct{}

func (v instanceNameValidator) Description(_ context.Context) string {
	return "value must be 1-63 characters, start with a letter, end with an alphanumeric character, and contain only letters, numbers, or hyphens"
}

func (v instanceNameValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v instanceNameValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	value := req.ConfigValue.ValueString()
	if value == "" {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid Instance Name",
			"Instance name cannot be empty.",
		)
		return
	}

	if len(value) > maxInstanceNameLength {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid Instance Name",
			fmt.Sprintf("Instance name %q exceeds maximum length of %d characters (got %d).", value, maxInstanceNameLength, len(value)),
		)
		return
	}

	if !instanceNameRegexp.MatchString(value) {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid Instance Name",
			fmt.Sprintf("Instance name %q is invalid: must start with an ASCII letter, end with an ASCII letter or digit, and contain only ASCII letters, digits, or hyphens (underscores are not allowed).", value),
		)
	}
}

// cpuValidator validates Multipass CPU allocation values.
type cpuValidator struct{}

func (v cpuValidator) Description(_ context.Context) string {
	return "value must be a positive integer greater than or equal to 1"
}

func (v cpuValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v cpuValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	value := req.ConfigValue.ValueString()
	if value == "" {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid CPU Value",
			"CPU value cannot be empty.",
		)
		return
	}

	cpus, err := strconv.Atoi(value)
	if err != nil {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid CPU Value",
			fmt.Sprintf("CPU value %q must be an integer (got error: %s).", value, err),
		)
		return
	}

	if cpus < 1 {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid CPU Value",
			fmt.Sprintf("CPU value must be at least 1, got %d.", cpus),
		)
	}
}

// sizeValidator validates Multipass memory and disk size strings.
type sizeValidator struct {
	minBytes  int64
	minHuman  string
	fieldName string
}

func (v sizeValidator) Description(_ context.Context) string {
	return fmt.Sprintf("value must be a positive integer in bytes or a positive number/decimal with K, M, or G suffix, and at least %s", v.minHuman)
}

func (v sizeValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

// parseSizeToBytes parses a Multipass size string (integer bytes or number/decimal
// with K, M, or G suffix) into an exact byte count.
func parseSizeToBytes(value string) (*big.Rat, error) {
	matches := sizeRegexp.FindStringSubmatch(value)
	if matches == nil {
		return nil, fmt.Errorf("invalid format: expected positive integer bytes or a number with K, M, or G suffix (e.g. '512M', '1.5G', '1073741824')")
	}

	numStr := matches[1]
	unit := strings.ToUpper(matches[2])

	if unit == "" && strings.Contains(numStr, ".") {
		return nil, fmt.Errorf("cannot use a decimal without a K, M, or G suffix")
	}

	bytesVal, ok := new(big.Rat).SetString(numStr)
	if !ok {
		return nil, fmt.Errorf("could not be parsed as a number")
	}

	var multiplier int64 = 1
	switch unit {
	case "K":
		multiplier = 1024
	case "M":
		multiplier = 1024 * 1024
	case "G":
		multiplier = 1024 * 1024 * 1024
	}
	bytesVal.Mul(bytesVal, big.NewRat(multiplier, 1))
	return bytesVal, nil
}

func (v sizeValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	value := req.ConfigValue.ValueString()
	if value == "" {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			fmt.Sprintf("Invalid %s Value", v.fieldName),
			fmt.Sprintf("%s value cannot be empty.", v.fieldName),
		)
		return
	}

	bytesVal, err := parseSizeToBytes(value)
	if err != nil {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			fmt.Sprintf("Invalid %s Value", v.fieldName),
			fmt.Sprintf("%s value %q %s.", v.fieldName, value, err),
		)
		return
	}

	if bytesVal.Cmp(big.NewRat(v.minBytes, 1)) < 0 {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			fmt.Sprintf("Invalid %s Value", v.fieldName),
			fmt.Sprintf("%s value %q must be at least %s.", v.fieldName, value, v.minHuman),
		)
	}
}

// cloudInitValidator validates cloud_init file paths or URLs.
type cloudInitValidator struct{}

func (v cloudInitValidator) Description(_ context.Context) string {
	return "value must be a non-empty file path or URL without NUL characters"
}

func (v cloudInitValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v cloudInitValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	value := req.ConfigValue.ValueString()
	if value == "" {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid Cloud-Init Value",
			"cloud_init cannot be empty when specified.",
		)
		return
	}

	if strings.ContainsRune(value, '\x00') {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid Cloud-Init Value",
			"cloud_init cannot contain NUL characters.",
		)
	}
}

// cloudInitContentValidator validates inline cloud-init user-data content.
type cloudInitContentValidator struct{}

func (v cloudInitContentValidator) Description(_ context.Context) string {
	return "value must be non-empty cloud-init user-data without NUL characters"
}

func (v cloudInitContentValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v cloudInitContentValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	value := req.ConfigValue.ValueString()
	if value == "" {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid Cloud-Init Content",
			"cloud_init_content cannot be empty when specified.",
		)
		return
	}

	if strings.ContainsRune(value, '\x00') {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid Cloud-Init Content",
			"cloud_init_content cannot contain NUL characters.",
		)
	}
}

// oneOfValidator validates that a string matches one of the allowed values.
type oneOfValidator struct {
	allowed   []string
	fieldName string
}

func (v oneOfValidator) Description(_ context.Context) string {
	return fmt.Sprintf("value must be one of: %s", strings.Join(v.allowed, ", "))
}

func (v oneOfValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v oneOfValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	value := req.ConfigValue.ValueString()
	for _, a := range v.allowed {
		if value == a {
			return
		}
	}

	resp.Diagnostics.AddAttributeError(
		req.Path,
		fmt.Sprintf("Invalid %s Value", v.fieldName),
		fmt.Sprintf("%s value %q must be one of: %s.", v.fieldName, value, strings.Join(v.allowed, ", ")),
	)
}

// nonEmptyPathValidator validates non-empty strings without NUL characters.
type nonEmptyPathValidator struct {
	fieldName string
}

func (v nonEmptyPathValidator) Description(_ context.Context) string {
	return fmt.Sprintf("%s must be non-empty and must not contain NUL characters", v.fieldName)
}

func (v nonEmptyPathValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v nonEmptyPathValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	value := req.ConfigValue.ValueString()
	if value == "" {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			fmt.Sprintf("Invalid %s Value", v.fieldName),
			fmt.Sprintf("%s cannot be empty.", v.fieldName),
		)
		return
	}

	if strings.ContainsRune(value, '\x00') {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			fmt.Sprintf("Invalid %s Value", v.fieldName),
			fmt.Sprintf("%s cannot contain NUL characters.", v.fieldName),
		)
	}
}

// macAddressValidator validates 6-octet colon-separated MAC addresses.
type macAddressValidator struct{}

func (v macAddressValidator) Description(_ context.Context) string {
	return "value must be a 6-octet colon-separated MAC address (e.g. '52:54:00:ab:cd:ef')"
}

func (v macAddressValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v macAddressValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	value := req.ConfigValue.ValueString()
	if !macAddressRegexp.MatchString(value) {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid MAC Address",
			fmt.Sprintf("MAC address %q must be a 6-octet colon-separated address (e.g. '52:54:00:ab:cd:ef').", value),
		)
		return
	}
	if _, err := net.ParseMAC(value); err != nil {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid MAC Address",
			fmt.Sprintf("MAC address %q is invalid: %s.", value, err),
		)
	}
}
