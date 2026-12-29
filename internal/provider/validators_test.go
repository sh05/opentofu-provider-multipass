package provider

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestInstanceNameValidator(t *testing.T) {
	v := instanceNameValidator{}
	ctx := context.Background()

	tests := []struct {
		name    string
		val     types.String
		wantErr bool
	}{
		{name: "null skipped", val: types.StringNull(), wantErr: false},
		{name: "unknown skipped", val: types.StringUnknown(), wantErr: false},
		{name: "single letter", val: types.StringValue("a"), wantErr: false},
		{name: "simple hyphenated", val: types.StringValue("my-ubuntu-vm"), wantErr: false},
		{name: "with numbers", val: types.StringValue("web-01"), wantErr: false},
		{name: "uppercase letters", val: types.StringValue("MyVM1"), wantErr: false},
		{name: "max length 63", val: types.StringValue("a" + strings.Repeat("b", 61) + "1"), wantErr: false},
		{name: "empty", val: types.StringValue(""), wantErr: true},
		{name: "underscore disallowed", val: types.StringValue("my_vm"), wantErr: true},
		{name: "starts with number", val: types.StringValue("1abc"), wantErr: true},
		{name: "starts with dash", val: types.StringValue("-abc"), wantErr: true},
		{name: "ends with dash", val: types.StringValue("abc-"), wantErr: true},
		{name: "length 64", val: types.StringValue("a" + strings.Repeat("b", 63)), wantErr: true},
		{name: "spaces", val: types.StringValue("my vm"), wantErr: true},
		{name: "special chars", val: types.StringValue("my@vm"), wantErr: true},
		{name: "unicode", val: types.StringValue("vm-日本語"), wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var resp validator.StringResponse
			v.ValidateString(ctx, validator.StringRequest{
				Path:        path.Root("name"),
				ConfigValue: tc.val,
			}, &resp)
			if resp.Diagnostics.HasError() != tc.wantErr {
				t.Fatalf("val=%v: got HasError=%v (diags=%v), want %v", tc.val, resp.Diagnostics.HasError(), resp.Diagnostics.Errors(), tc.wantErr)
			}
		})
	}
}

func TestCPUValidator(t *testing.T) {
	v := cpuValidator{}
	ctx := context.Background()

	tests := []struct {
		name    string
		val     types.String
		wantErr bool
	}{
		{name: "null skipped", val: types.StringNull(), wantErr: false},
		{name: "unknown skipped", val: types.StringUnknown(), wantErr: false},
		{name: "minimum 1", val: types.StringValue("1"), wantErr: false},
		{name: "valid 4", val: types.StringValue("4"), wantErr: false},
		{name: "empty", val: types.StringValue(""), wantErr: true},
		{name: "zero", val: types.StringValue("0"), wantErr: true},
		{name: "negative", val: types.StringValue("-1"), wantErr: true},
		{name: "decimal", val: types.StringValue("2.5"), wantErr: true},
		{name: "non-numeric", val: types.StringValue("abc"), wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var resp validator.StringResponse
			v.ValidateString(ctx, validator.StringRequest{
				Path:        path.Root("cpu"),
				ConfigValue: tc.val,
			}, &resp)
			if resp.Diagnostics.HasError() != tc.wantErr {
				t.Fatalf("val=%v: got HasError=%v (diags=%v), want %v", tc.val, resp.Diagnostics.HasError(), resp.Diagnostics.Errors(), tc.wantErr)
			}
		})
	}
}

func TestMemorySizeValidator(t *testing.T) {
	v := sizeValidator{minBytes: minMemoryBytes, minHuman: "512M", fieldName: "Memory"}
	ctx := context.Background()

	tests := []struct {
		name    string
		val     types.String
		wantErr bool
	}{
		{name: "null skipped", val: types.StringNull(), wantErr: false},
		{name: "unknown skipped", val: types.StringUnknown(), wantErr: false},
		{name: "minimum 512M", val: types.StringValue("512M"), wantErr: false},
		{name: "lowercase 512m", val: types.StringValue("512m"), wantErr: false},
		{name: "524288K", val: types.StringValue("524288K"), wantErr: false},
		{name: "1G", val: types.StringValue("1G"), wantErr: false},
		{name: "decimal 1.5G", val: types.StringValue("1.5G"), wantErr: false},
		{name: "bytes 1073741824", val: types.StringValue("1073741824"), wantErr: false},
		{name: "bytes exact min", val: types.StringValue("536870912"), wantErr: false},
		{name: "empty", val: types.StringValue(""), wantErr: true},
		{name: "below min 256M", val: types.StringValue("256M"), wantErr: true},
		{name: "below min bytes", val: types.StringValue("536870911"), wantErr: true},
		{name: "decimal without unit", val: types.StringValue("1.5"), wantErr: true},
		{name: "invalid unit", val: types.StringValue("1X"), wantErr: true},
		{name: "negative", val: types.StringValue("-1G"), wantErr: true},
		{name: "non-numeric", val: types.StringValue("invalid"), wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var resp validator.StringResponse
			v.ValidateString(ctx, validator.StringRequest{
				Path:        path.Root("memory"),
				ConfigValue: tc.val,
			}, &resp)
			if resp.Diagnostics.HasError() != tc.wantErr {
				t.Fatalf("val=%v: got HasError=%v (diags=%v), want %v", tc.val, resp.Diagnostics.HasError(), resp.Diagnostics.Errors(), tc.wantErr)
			}
		})
	}
}

func TestDiskSizeValidator(t *testing.T) {
	v := sizeValidator{minBytes: minDiskBytes, minHuman: "1G", fieldName: "Disk"}
	ctx := context.Background()

	tests := []struct {
		name    string
		val     types.String
		wantErr bool
	}{
		{name: "null skipped", val: types.StringNull(), wantErr: false},
		{name: "unknown skipped", val: types.StringUnknown(), wantErr: false},
		{name: "minimum 1G", val: types.StringValue("1G"), wantErr: false},
		{name: "1024M", val: types.StringValue("1024M"), wantErr: false},
		{name: "decimal 1.5G", val: types.StringValue("1.5G"), wantErr: false},
		{name: "5G", val: types.StringValue("5G"), wantErr: false},
		{name: "bytes exact min", val: types.StringValue("1073741824"), wantErr: false},
		{name: "empty", val: types.StringValue(""), wantErr: true},
		{name: "below min 512M", val: types.StringValue("512M"), wantErr: true},
		{name: "decimal without unit", val: types.StringValue("2.5"), wantErr: true},
		{name: "invalid unit", val: types.StringValue("10T"), wantErr: true},
		{name: "negative", val: types.StringValue("-5G"), wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var resp validator.StringResponse
			v.ValidateString(ctx, validator.StringRequest{
				Path:        path.Root("disk"),
				ConfigValue: tc.val,
			}, &resp)
			if resp.Diagnostics.HasError() != tc.wantErr {
				t.Fatalf("val=%v: got HasError=%v (diags=%v), want %v", tc.val, resp.Diagnostics.HasError(), resp.Diagnostics.Errors(), tc.wantErr)
			}
		})
	}
}

func TestCloudInitValidator(t *testing.T) {
	v := cloudInitValidator{}
	ctx := context.Background()

	tests := []struct {
		name    string
		val     types.String
		wantErr bool
	}{
		{name: "null skipped", val: types.StringNull(), wantErr: false},
		{name: "unknown skipped", val: types.StringUnknown(), wantErr: false},
		{name: "relative path", val: types.StringValue("./cloud-init.yaml"), wantErr: false},
		{name: "absolute path without ext", val: types.StringValue("/etc/cloud/user-data"), wantErr: false},
		{name: "https url", val: types.StringValue("https://example.com/ci.yaml"), wantErr: false},
		{name: "empty", val: types.StringValue(""), wantErr: true},
		{name: "nul char", val: types.StringValue("/tmp/a\x00b.yaml"), wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var resp validator.StringResponse
			v.ValidateString(ctx, validator.StringRequest{
				Path:        path.Root("cloud_init"),
				ConfigValue: tc.val,
			}, &resp)
			if resp.Diagnostics.HasError() != tc.wantErr {
				t.Fatalf("val=%v: got HasError=%v (diags=%v), want %v", tc.val, resp.Diagnostics.HasError(), resp.Diagnostics.Errors(), tc.wantErr)
			}
		})
	}
}

func TestCloudInitContentValidator(t *testing.T) {
	v := cloudInitContentValidator{}
	ctx := context.Background()

	tests := []struct {
		name    string
		val     types.String
		wantErr bool
	}{
		{name: "null skipped", val: types.StringNull(), wantErr: false},
		{name: "unknown skipped", val: types.StringUnknown(), wantErr: false},
		{name: "valid yaml", val: types.StringValue("#cloud-config\npackages: [git]\n"), wantErr: false},
		{name: "empty", val: types.StringValue(""), wantErr: true},
		{name: "nul char", val: types.StringValue("#cloud-config\x00"), wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var resp validator.StringResponse
			v.ValidateString(ctx, validator.StringRequest{
				Path:        path.Root("cloud_init_content"),
				ConfigValue: tc.val,
			}, &resp)
			if resp.Diagnostics.HasError() != tc.wantErr {
				t.Fatalf("val=%v: got HasError=%v (diags=%v), want %v", tc.val, resp.Diagnostics.HasError(), resp.Diagnostics.Errors(), tc.wantErr)
			}
		})
	}
}

func TestOneOfValidator(t *testing.T) {
	v := oneOfValidator{allowed: []string{"auto", "manual"}, fieldName: "Network Mode"}
	ctx := context.Background()

	tests := []struct {
		name    string
		val     types.String
		wantErr bool
	}{
		{name: "null skipped", val: types.StringNull(), wantErr: false},
		{name: "unknown skipped", val: types.StringUnknown(), wantErr: false},
		{name: "auto", val: types.StringValue("auto"), wantErr: false},
		{name: "manual", val: types.StringValue("manual"), wantErr: false},
		{name: "invalid", val: types.StringValue("dhcp"), wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var resp validator.StringResponse
			v.ValidateString(ctx, validator.StringRequest{
				Path:        path.Root("mode"),
				ConfigValue: tc.val,
			}, &resp)
			if resp.Diagnostics.HasError() != tc.wantErr {
				t.Fatalf("val=%v: got HasError=%v, want %v", tc.val, resp.Diagnostics.HasError(), tc.wantErr)
			}
		})
	}
}

func TestMACAddressValidator(t *testing.T) {
	v := macAddressValidator{}
	ctx := context.Background()

	tests := []struct {
		name    string
		val     types.String
		wantErr bool
	}{
		{name: "null skipped", val: types.StringNull(), wantErr: false},
		{name: "unknown skipped", val: types.StringUnknown(), wantErr: false},
		{name: "lowercase valid", val: types.StringValue("52:54:00:ab:cd:ef"), wantErr: false},
		{name: "uppercase valid", val: types.StringValue("52:54:00:AB:CD:EF"), wantErr: false},
		{name: "hyphen separated rejected", val: types.StringValue("52-54-00-ab-cd-ef"), wantErr: true},
		{name: "too short", val: types.StringValue("52:54:00:ab:cd"), wantErr: true},
		{name: "non hex", val: types.StringValue("52:54:00:ab:cd:zz"), wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var resp validator.StringResponse
			v.ValidateString(ctx, validator.StringRequest{
				Path:        path.Root("mac"),
				ConfigValue: tc.val,
			}, &resp)
			if resp.Diagnostics.HasError() != tc.wantErr {
				t.Fatalf("val=%v: got HasError=%v, want %v", tc.val, resp.Diagnostics.HasError(), tc.wantErr)
			}
		})
	}
}
