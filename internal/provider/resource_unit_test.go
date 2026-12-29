package provider

import (
	"context"
	"errors"
	"io"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func newInstanceResourceWithRunner(t *testing.T, runner CommandRunner) (*InstanceResource, resource.SchemaResponse) {
	t.Helper()
	r := &InstanceResource{client: NewMultipassClientWithRunner("multipass", runner)}
	var schemaResp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &schemaResp)
	if schemaResp.Diagnostics.HasError() {
		t.Fatalf("schema errors: %v", schemaResp.Diagnostics.Errors())
	}
	return r, schemaResp
}

func makeInstanceResourceValue(t *testing.T, ctx context.Context, schemaResp resource.SchemaResponse, vals map[string]tftypes.Value) tftypes.Value {
	t.Helper()
	objType, ok := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	if !ok {
		t.Fatalf("expected tftypes.Object schema type")
	}

	timeoutsObjType, ok := objType.AttributeTypes["timeouts"].(tftypes.Object)
	if !ok {
		t.Fatalf("expected timeouts block to be tftypes.Object, got %T", objType.AttributeTypes["timeouts"])
	}

	attrVals := map[string]tftypes.Value{
		"id":                 tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"name":               tftypes.NewValue(tftypes.String, nil),
		"image":              tftypes.NewValue(tftypes.String, nil),
		"cpu":                tftypes.NewValue(tftypes.String, nil),
		"memory":             tftypes.NewValue(tftypes.String, nil),
		"disk":               tftypes.NewValue(tftypes.String, nil),
		"cloud_init":         tftypes.NewValue(tftypes.String, nil),
		"cloud_init_content": tftypes.NewValue(tftypes.String, nil),
		"bridged":            tftypes.NewValue(tftypes.Bool, nil),
		"networks":           tftypes.NewValue(objType.AttributeTypes["networks"], nil),
		"mounts":             tftypes.NewValue(objType.AttributeTypes["mounts"], nil),
		"desired_state":      tftypes.NewValue(tftypes.String, nil),
		"state":              tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"release":            tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"image_hash":         tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"ipv4":               tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, tftypes.UnknownValue),
		"timeouts": tftypes.NewValue(timeoutsObjType, map[string]tftypes.Value{
			"create": tftypes.NewValue(tftypes.String, nil),
			"read":   tftypes.NewValue(tftypes.String, nil),
			"update": tftypes.NewValue(tftypes.String, nil),
			"delete": tftypes.NewValue(tftypes.String, nil),
		}),
	}
	for k, v := range vals {
		attrVals[k] = v
	}
	return tftypes.NewValue(objType, attrVals)
}

func TestInstanceResourceCreateMinimalAndEmptyIPv4(t *testing.T) {
	ctx := context.Background()
	var calls [][]string

	r, schemaResp := newInstanceResourceWithRunner(t, func(_ context.Context, _ io.Reader, _ string, args ...string) ([]byte, []byte, error) {
		calls = append(calls, args)
		if args[0] == "launch" {
			return nil, nil, nil
		}
		if args[0] == "info" {
			return []byte(`{"info":{"min-vm":{"state":"Running","release":"Ubuntu 24.04 LTS","image_hash":"hash1","ipv4":[]}}}`), nil, nil
		}
		return nil, nil, errors.New("unexpected command")
	})

	planVal := makeInstanceResourceValue(t, ctx, schemaResp, map[string]tftypes.Value{
		"name": tftypes.NewValue(tftypes.String, "min-vm"),
	})

	resp := &resource.CreateResponse{
		State: tfsdk.State{Schema: schemaResp.Schema},
	}
	r.Create(ctx, resource.CreateRequest{
		Plan: tfsdk.Plan{Raw: planVal, Schema: schemaResp.Schema},
	}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics.Errors())
	}
	if len(calls) != 2 {
		t.Fatalf("expected 2 CLI calls (launch + info), got %d: %v", len(calls), calls)
	}

	var got InstanceResourceModel
	diags := resp.State.Get(ctx, &got)
	if diags.HasError() {
		t.Fatalf("state decode error: %v", diags.Errors())
	}
	if got.Id.IsUnknown() || got.Id.ValueString() != "min-vm" {
		t.Errorf("Id = %v, want known 'min-vm'", got.Id)
	}
	if got.State.IsUnknown() || got.State.ValueString() != "Running" {
		t.Errorf("State = %v, want known 'Running'", got.State)
	}
	if got.Release.IsUnknown() || got.Release.ValueString() != "Ubuntu 24.04 LTS" {
		t.Errorf("Release = %v, want known 'Ubuntu 24.04 LTS'", got.Release)
	}
	if got.ImageHash.IsUnknown() || got.ImageHash.ValueString() != "hash1" {
		t.Errorf("ImageHash = %v, want known 'hash1'", got.ImageHash)
	}
	if got.IPv4.IsUnknown() || got.IPv4.IsNull() || len(got.IPv4.Elements()) != 0 {
		t.Errorf("IPv4 = %v, want known empty list", got.IPv4)
	}
	if !got.Image.IsNull() || !got.CPU.IsNull() || !got.Memory.IsNull() || !got.Disk.IsNull() {
		t.Errorf("expected unset optional attributes to remain null")
	}
}

func TestInstanceResourceCreateFullConfig(t *testing.T) {
	ctx := context.Background()
	var launchArgs []string

	r, schemaResp := newInstanceResourceWithRunner(t, func(_ context.Context, _ io.Reader, _ string, args ...string) ([]byte, []byte, error) {
		if args[0] == "launch" {
			launchArgs = args
			return nil, nil, nil
		}
		return []byte(`{"info":{"full-vm":{"state":"Running","release":"Ubuntu 24.04 LTS","image_hash":"h2","ipv4":["192.168.64.10"]}}}`), nil, nil
	})

	objType := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	timeoutsObjType := objType.AttributeTypes["timeouts"].(tftypes.Object)
	planVal := makeInstanceResourceValue(t, ctx, schemaResp, map[string]tftypes.Value{
		"name":       tftypes.NewValue(tftypes.String, "full-vm"),
		"image":      tftypes.NewValue(tftypes.String, "24.04"),
		"cpu":        tftypes.NewValue(tftypes.String, "2"),
		"memory":     tftypes.NewValue(tftypes.String, "2G"),
		"disk":       tftypes.NewValue(tftypes.String, "10G"),
		"cloud_init": tftypes.NewValue(tftypes.String, "./cloud-init.yaml"),
		"timeouts": tftypes.NewValue(timeoutsObjType, map[string]tftypes.Value{
			"create": tftypes.NewValue(tftypes.String, "20m"),
			"read":   tftypes.NewValue(tftypes.String, nil),
			"update": tftypes.NewValue(tftypes.String, nil),
			"delete": tftypes.NewValue(tftypes.String, "5m"),
		}),
	})

	resp := &resource.CreateResponse{
		State: tfsdk.State{Schema: schemaResp.Schema},
	}
	r.Create(ctx, resource.CreateRequest{
		Plan: tfsdk.Plan{Raw: planVal, Schema: schemaResp.Schema},
	}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics.Errors())
	}

	wantLaunch := []string{"launch", "24.04", "--name", "full-vm", "--cpus", "2", "--memory", "2G", "--disk", "10G", "--cloud-init", "./cloud-init.yaml", "--timeout", "1200"}
	if !reflect.DeepEqual(launchArgs, wantLaunch) {
		t.Fatalf("launchArgs = %v, want %v", launchArgs, wantLaunch)
	}

	var got InstanceResourceModel
	if diags := resp.State.Get(ctx, &got); diags.HasError() {
		t.Fatalf("state decode error: %v", diags.Errors())
	}
	if len(got.IPv4.Elements()) != 1 {
		t.Fatalf("expected 1 IPv4 address, got %v", got.IPv4)
	}
}

func TestInstanceResourceCloudInitContent(t *testing.T) {
	ctx := context.Background()
	content := "#cloud-config\nruncmd:\n  - echo hello\n"

	t.Run("create passes inline cloud_init_content via stdin", func(t *testing.T) {
		var gotArgs []string
		var gotStdin string
		r, schemaResp := newInstanceResourceWithRunner(t, func(_ context.Context, stdin io.Reader, _ string, args ...string) ([]byte, []byte, error) {
			if args[0] == "launch" {
				gotArgs = args
				if stdin != nil {
					b, _ := io.ReadAll(stdin)
					gotStdin = string(b)
				}
				return nil, nil, nil
			}
			return []byte(`{"info":{"ci-vm":{"state":"Running","release":"Ubuntu 24.04 LTS","image_hash":"h1","ipv4":[]}}}`), nil, nil
		})

		planVal := makeInstanceResourceValue(t, ctx, schemaResp, map[string]tftypes.Value{
			"name":               tftypes.NewValue(tftypes.String, "ci-vm"),
			"cloud_init_content": tftypes.NewValue(tftypes.String, content),
		})
		resp := &resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
		r.Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan{Raw: planVal, Schema: schemaResp.Schema}}, resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics.Errors())
		}
		if gotStdin != content {
			t.Fatalf("stdin = %q, want %q", gotStdin, content)
		}
		want := []string{"launch", "--name", "ci-vm", "--cloud-init", "-", "--timeout", "900"}
		if !reflect.DeepEqual(gotArgs, want) {
			t.Fatalf("args = %v, want %v", gotArgs, want)
		}
	})

	t.Run("validate config rejects both cloud_init and cloud_init_content", func(t *testing.T) {
		r, schemaResp := newInstanceResourceWithRunner(t, nil)
		cfgVal := makeInstanceResourceValue(t, ctx, schemaResp, map[string]tftypes.Value{
			"name":               tftypes.NewValue(tftypes.String, "ci-vm"),
			"cloud_init":         tftypes.NewValue(tftypes.String, "./cloud-init.yaml"),
			"cloud_init_content": tftypes.NewValue(tftypes.String, content),
		})
		var resp resource.ValidateConfigResponse
		r.ValidateConfig(ctx, resource.ValidateConfigRequest{Config: tfsdk.Config{Raw: cfgVal, Schema: schemaResp.Schema}}, &resp)
		if !resp.Diagnostics.HasError() {
			t.Fatal("expected error diagnostic when both cloud_init and cloud_init_content are set")
		}
	})
}

func makeMountsSetValue(t *testing.T, ctx context.Context, schemaResp resource.SchemaResponse, entries []map[string]tftypes.Value) tftypes.Value {
	t.Helper()
	objType := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	setType := objType.AttributeTypes["mounts"].(tftypes.Set)
	elemType := setType.ElementType.(tftypes.Object)

	elems := make([]tftypes.Value, 0, len(entries))
	for _, entry := range entries {
		vals := map[string]tftypes.Value{
			"source":  tftypes.NewValue(tftypes.String, nil),
			"target":  tftypes.NewValue(tftypes.String, nil),
			"type":    tftypes.NewValue(tftypes.String, nil),
			"uid_map": tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, nil),
			"gid_map": tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, nil),
		}
		for k, v := range entry {
			vals[k] = v
		}
		elems = append(elems, tftypes.NewValue(elemType, vals))
	}
	return tftypes.NewValue(setType, elems)
}

func TestInstanceResourceMounts(t *testing.T) {
	ctx := context.Background()

	t.Run("create mounts sorted by target", func(t *testing.T) {
		var calls [][]string
		r, schemaResp := newInstanceResourceWithRunner(t, func(_ context.Context, _ io.Reader, _ string, args ...string) ([]byte, []byte, error) {
			calls = append(calls, args)
			if args[0] == "info" {
				return []byte(`{"info":{"mnt-vm":{"state":"Running","release":"Ubuntu 24.04 LTS","image_hash":"h1","ipv4":[],"mounts":{"/a":{"source_path":"/src/a"},"/b":{"source_path":"/src/b"}}}}}`), nil, nil
			}
			return nil, nil, nil
		})

		mountsVal := makeMountsSetValue(t, ctx, schemaResp, []map[string]tftypes.Value{
			{"source": tftypes.NewValue(tftypes.String, "/src/b"), "target": tftypes.NewValue(tftypes.String, "/b")},
			{"source": tftypes.NewValue(tftypes.String, "/src/a"), "target": tftypes.NewValue(tftypes.String, "/a"), "type": tftypes.NewValue(tftypes.String, "classic")},
		})
		planVal := makeInstanceResourceValue(t, ctx, schemaResp, map[string]tftypes.Value{
			"name":   tftypes.NewValue(tftypes.String, "mnt-vm"),
			"mounts": mountsVal,
		})

		resp := &resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
		r.Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan{Raw: planVal, Schema: schemaResp.Schema}}, resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics.Errors())
		}
		if len(calls) != 4 {
			t.Fatalf("expected 4 calls (launch, 2 mounts, info), got %d: %v", len(calls), calls)
		}
		if !reflect.DeepEqual(calls[1], []string{"mount", "--type", "classic", "/src/a", "mnt-vm:/a"}) {
			t.Errorf("calls[1] = %v", calls[1])
		}
		if !reflect.DeepEqual(calls[2], []string{"mount", "/src/b", "mnt-vm:/b"}) {
			t.Errorf("calls[2] = %v", calls[2])
		}
	})

	t.Run("read detects external unmount drift", func(t *testing.T) {
		r, schemaResp := newInstanceResourceWithRunner(t, func(_ context.Context, _ io.Reader, _ string, _ ...string) ([]byte, []byte, error) {
			return []byte(`{"info":{"mnt-vm":{"state":"Running","release":"Ubuntu 24.04 LTS","image_hash":"h1","ipv4":[],"mounts":{"/keep":{"source_path":"/src/keep","uid_mappings":["501:default"]}}}}}`), nil, nil
		})

		priorMounts := makeMountsSetValue(t, ctx, schemaResp, []map[string]tftypes.Value{
			{"source": tftypes.NewValue(tftypes.String, "/src/keep"), "target": tftypes.NewValue(tftypes.String, "/keep")},
			{"source": tftypes.NewValue(tftypes.String, "/src/gone"), "target": tftypes.NewValue(tftypes.String, "/gone")},
		})
		priorVal := makeInstanceResourceValue(t, ctx, schemaResp, map[string]tftypes.Value{
			"id":         tftypes.NewValue(tftypes.String, "mnt-vm"),
			"name":       tftypes.NewValue(tftypes.String, "mnt-vm"),
			"state":      tftypes.NewValue(tftypes.String, "Running"),
			"release":    tftypes.NewValue(tftypes.String, "Ubuntu 24.04 LTS"),
			"image_hash": tftypes.NewValue(tftypes.String, "h1"),
			"ipv4":       tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, []tftypes.Value{}),
			"mounts":     priorMounts,
		})

		resp := &resource.ReadResponse{State: tfsdk.State{Raw: priorVal, Schema: schemaResp.Schema}}
		r.Read(ctx, resource.ReadRequest{State: tfsdk.State{Raw: priorVal, Schema: schemaResp.Schema}}, resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics.Errors())
		}

		var got InstanceResourceModel
		if diags := resp.State.Get(ctx, &got); diags.HasError() {
			t.Fatalf("decode error: %v", diags.Errors())
		}
		mounts, diags := decodeMounts(ctx, got.Mounts)
		if diags.HasError() || len(mounts) != 1 || mounts[0].Target.ValueString() != "/keep" {
			t.Fatalf("expected only /keep to remain, got %+v (diags=%v)", mounts, diags.Errors())
		}
	})

	t.Run("update reconciles mount add modify remove in place", func(t *testing.T) {
		var calls [][]string
		r, schemaResp := newInstanceResourceWithRunner(t, func(_ context.Context, _ io.Reader, _ string, args ...string) ([]byte, []byte, error) {
			calls = append(calls, args)
			if args[0] == "info" {
				return []byte(`{"info":{"mnt-vm":{"state":"Running","release":"Ubuntu 24.04 LTS","image_hash":"h1","ipv4":[]}}}`), nil, nil
			}
			return nil, nil, nil
		})

		priorMounts := makeMountsSetValue(t, ctx, schemaResp, []map[string]tftypes.Value{
			{"source": tftypes.NewValue(tftypes.String, "/src/keep"), "target": tftypes.NewValue(tftypes.String, "/keep")},
			{"source": tftypes.NewValue(tftypes.String, "/src/old"), "target": tftypes.NewValue(tftypes.String, "/mod")},
			{"source": tftypes.NewValue(tftypes.String, "/src/rm"), "target": tftypes.NewValue(tftypes.String, "/rm")},
		})
		planMounts := makeMountsSetValue(t, ctx, schemaResp, []map[string]tftypes.Value{
			{"source": tftypes.NewValue(tftypes.String, "/src/keep"), "target": tftypes.NewValue(tftypes.String, "/keep")},
			{"source": tftypes.NewValue(tftypes.String, "/src/new"), "target": tftypes.NewValue(tftypes.String, "/mod")},
			{"source": tftypes.NewValue(tftypes.String, "/src/add"), "target": tftypes.NewValue(tftypes.String, "/add")},
		})

		priorVal := makeInstanceResourceValue(t, ctx, schemaResp, map[string]tftypes.Value{
			"id":         tftypes.NewValue(tftypes.String, "mnt-vm"),
			"name":       tftypes.NewValue(tftypes.String, "mnt-vm"),
			"state":      tftypes.NewValue(tftypes.String, "Running"),
			"release":    tftypes.NewValue(tftypes.String, "Ubuntu 24.04 LTS"),
			"image_hash": tftypes.NewValue(tftypes.String, "h1"),
			"ipv4":       tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, []tftypes.Value{}),
			"mounts":     priorMounts,
		})
		planVal := makeInstanceResourceValue(t, ctx, schemaResp, map[string]tftypes.Value{
			"name":   tftypes.NewValue(tftypes.String, "mnt-vm"),
			"mounts": planMounts,
		})

		resp := &resource.UpdateResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
		r.Update(ctx, resource.UpdateRequest{
			State: tfsdk.State{Raw: priorVal, Schema: schemaResp.Schema},
			Plan:  tfsdk.Plan{Raw: planVal, Schema: schemaResp.Schema},
		}, resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics.Errors())
		}

		// Expect: info (pre-update), umount /mod, umount /rm, mount /add, mount /mod, info (post-update)
		want := [][]string{
			{"info", "mnt-vm", "--format", "json"},
			{"umount", "mnt-vm:/mod"},
			{"umount", "mnt-vm:/rm"},
			{"mount", "/src/add", "mnt-vm:/add"},
			{"mount", "/src/new", "mnt-vm:/mod"},
			{"info", "mnt-vm", "--format", "json"},
		}
		if !reflect.DeepEqual(calls, want) {
			t.Fatalf("calls = %v, want %v", calls, want)
		}
	})

	t.Run("validate config rejects duplicate target and invalid uid_map", func(t *testing.T) {
		r, schemaResp := newInstanceResourceWithRunner(t, nil)

		dupMounts := makeMountsSetValue(t, ctx, schemaResp, []map[string]tftypes.Value{
			{"source": tftypes.NewValue(tftypes.String, "/a"), "target": tftypes.NewValue(tftypes.String, "/same")},
			{"source": tftypes.NewValue(tftypes.String, "/b"), "target": tftypes.NewValue(tftypes.String, "/same")},
		})
		var resp1 resource.ValidateConfigResponse
		r.ValidateConfig(ctx, resource.ValidateConfigRequest{
			Config: tfsdk.Config{
				Raw: makeInstanceResourceValue(t, ctx, schemaResp, map[string]tftypes.Value{
					"name":   tftypes.NewValue(tftypes.String, "mnt-vm"),
					"mounts": dupMounts,
				}),
				Schema: schemaResp.Schema,
			},
		}, &resp1)
		if !resp1.Diagnostics.HasError() {
			t.Fatal("expected error for duplicate mount target")
		}

		badMapMounts := makeMountsSetValue(t, ctx, schemaResp, []map[string]tftypes.Value{
			{
				"source": tftypes.NewValue(tftypes.String, "/a"),
				"target": tftypes.NewValue(tftypes.String, "/mnt/a"),
				"uid_map": tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, []tftypes.Value{
					tftypes.NewValue(tftypes.String, "abc:1000"),
				}),
			},
		})
		var resp2 resource.ValidateConfigResponse
		r.ValidateConfig(ctx, resource.ValidateConfigRequest{
			Config: tfsdk.Config{
				Raw: makeInstanceResourceValue(t, ctx, schemaResp, map[string]tftypes.Value{
					"name":   tftypes.NewValue(tftypes.String, "mnt-vm"),
					"mounts": badMapMounts,
				}),
				Schema: schemaResp.Schema,
			},
		}, &resp2)
		if !resp2.Diagnostics.HasError() {
			t.Fatal("expected error for invalid uid_map entry")
		}
	})
}

func TestInstanceResourceReadUpdateDeleteImport(t *testing.T) {
	ctx := context.Background()

	t.Run("read clears disappeared IPv4 and keeps user fields", func(t *testing.T) {
		r, schemaResp := newInstanceResourceWithRunner(t, func(_ context.Context, _ io.Reader, _ string, _ ...string) ([]byte, []byte, error) {
			return []byte(`{"info":{"my-vm":{"state":"Stopped","release":"Ubuntu 24.04 LTS","image_hash":"h1","ipv4":[]}}}`), nil, nil
		})

		priorVal := makeInstanceResourceValue(t, ctx, schemaResp, map[string]tftypes.Value{
			"id":         tftypes.NewValue(tftypes.String, "my-vm"),
			"name":       tftypes.NewValue(tftypes.String, "my-vm"),
			"image":      tftypes.NewValue(tftypes.String, "24.04"),
			"memory":     tftypes.NewValue(tftypes.String, "2G"),
			"state":      tftypes.NewValue(tftypes.String, "Running"),
			"release":    tftypes.NewValue(tftypes.String, "Ubuntu 24.04 LTS"),
			"image_hash": tftypes.NewValue(tftypes.String, "h1"),
			"ipv4": tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, []tftypes.Value{
				tftypes.NewValue(tftypes.String, "192.168.64.2"),
			}),
		})

		resp := &resource.ReadResponse{State: tfsdk.State{Raw: priorVal, Schema: schemaResp.Schema}}
		r.Read(ctx, resource.ReadRequest{State: tfsdk.State{Raw: priorVal, Schema: schemaResp.Schema}}, resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics.Errors())
		}

		var got InstanceResourceModel
		if diags := resp.State.Get(ctx, &got); diags.HasError() {
			t.Fatalf("decode error: %v", diags.Errors())
		}
		if got.State.ValueString() != "Stopped" {
			t.Errorf("State = %q, want Stopped", got.State.ValueString())
		}
		if len(got.IPv4.Elements()) != 0 {
			t.Errorf("expected empty IPv4 list, got %v", got.IPv4)
		}
		if got.Image.ValueString() != "24.04" || got.Memory.ValueString() != "2G" {
			t.Errorf("user-configured values overwritten: image=%v memory=%v", got.Image, got.Memory)
		}
	})

	t.Run("read removes resource when not found", func(t *testing.T) {
		r, schemaResp := newInstanceResourceWithRunner(t, func(_ context.Context, _ io.Reader, _ string, _ ...string) ([]byte, []byte, error) {
			return nil, []byte(`instance "gone-vm" does not exist`), errors.New("exit status 2")
		})

		priorVal := makeInstanceResourceValue(t, ctx, schemaResp, map[string]tftypes.Value{
			"id":         tftypes.NewValue(tftypes.String, "gone-vm"),
			"name":       tftypes.NewValue(tftypes.String, "gone-vm"),
			"state":      tftypes.NewValue(tftypes.String, "Running"),
			"release":    tftypes.NewValue(tftypes.String, "Ubuntu 24.04 LTS"),
			"image_hash": tftypes.NewValue(tftypes.String, "h1"),
			"ipv4":       tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, []tftypes.Value{}),
		})

		resp := &resource.ReadResponse{State: tfsdk.State{Raw: priorVal, Schema: schemaResp.Schema}}
		r.Read(ctx, resource.ReadRequest{State: tfsdk.State{Raw: priorVal, Schema: schemaResp.Schema}}, resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics.Errors())
		}
		if !resp.State.Raw.IsNull() {
			t.Fatalf("expected resource to be removed from state, got %v", resp.State.Raw)
		}
	})

	t.Run("update refreshes computed fields on timeouts-only change", func(t *testing.T) {
		r, schemaResp := newInstanceResourceWithRunner(t, func(_ context.Context, _ io.Reader, _ string, _ ...string) ([]byte, []byte, error) {
			return []byte(`{"info":{"upd-vm":{"state":"Running","release":"Ubuntu 24.04 LTS","image_hash":"h9","ipv4":["192.168.64.9"]}}}`), nil, nil
		})

		objType := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
		timeoutsObjType := objType.AttributeTypes["timeouts"].(tftypes.Object)

		priorVal := makeInstanceResourceValue(t, ctx, schemaResp, map[string]tftypes.Value{
			"id":         tftypes.NewValue(tftypes.String, "upd-vm"),
			"name":       tftypes.NewValue(tftypes.String, "upd-vm"),
			"state":      tftypes.NewValue(tftypes.String, "Running"),
			"release":    tftypes.NewValue(tftypes.String, "Ubuntu 24.04 LTS"),
			"image_hash": tftypes.NewValue(tftypes.String, "h9"),
			"ipv4":       tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, []tftypes.Value{}),
		})
		planVal := makeInstanceResourceValue(t, ctx, schemaResp, map[string]tftypes.Value{
			"name": tftypes.NewValue(tftypes.String, "upd-vm"),
			"timeouts": tftypes.NewValue(timeoutsObjType, map[string]tftypes.Value{
				"create": tftypes.NewValue(tftypes.String, "30m"),
				"read":   tftypes.NewValue(tftypes.String, nil),
				"update": tftypes.NewValue(tftypes.String, nil),
				"delete": tftypes.NewValue(tftypes.String, nil),
			}),
		})

		resp := &resource.UpdateResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
		r.Update(ctx, resource.UpdateRequest{
			State: tfsdk.State{Raw: priorVal, Schema: schemaResp.Schema},
			Plan:  tfsdk.Plan{Raw: planVal, Schema: schemaResp.Schema},
		}, resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics.Errors())
		}

		var got InstanceResourceModel
		if diags := resp.State.Get(ctx, &got); diags.HasError() {
			t.Fatalf("decode error: %v", diags.Errors())
		}
		if got.Id.IsUnknown() || got.Id.ValueString() != "upd-vm" {
			t.Errorf("Id = %v, want upd-vm", got.Id)
		}
		if got.State.IsUnknown() || got.State.ValueString() != "Running" {
			t.Errorf("State = %v, want Running", got.State)
		}
		if got.IPv4.IsUnknown() || len(got.IPv4.Elements()) != 1 {
			t.Errorf("IPv4 = %v, want 1 known address", got.IPv4)
		}
	})

	t.Run("delete uses purge and ignores not found", func(t *testing.T) {
		var gotArgs []string
		r, schemaResp := newInstanceResourceWithRunner(t, func(_ context.Context, _ io.Reader, _ string, args ...string) ([]byte, []byte, error) {
			gotArgs = args
			return nil, []byte(`instance "del-vm" does not exist`), errors.New("exit status 2")
		})

		priorVal := makeInstanceResourceValue(t, ctx, schemaResp, map[string]tftypes.Value{
			"id":         tftypes.NewValue(tftypes.String, "del-vm"),
			"name":       tftypes.NewValue(tftypes.String, "del-vm"),
			"state":      tftypes.NewValue(tftypes.String, "Running"),
			"release":    tftypes.NewValue(tftypes.String, "Ubuntu 24.04 LTS"),
			"image_hash": tftypes.NewValue(tftypes.String, "h1"),
			"ipv4":       tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, []tftypes.Value{}),
		})

		resp := &resource.DeleteResponse{State: tfsdk.State{Raw: priorVal, Schema: schemaResp.Schema}}
		r.Delete(ctx, resource.DeleteRequest{State: tfsdk.State{Raw: priorVal, Schema: schemaResp.Schema}}, resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics.Errors())
		}
		want := []string{"delete", "--purge", "del-vm"}
		if !reflect.DeepEqual(gotArgs, want) {
			t.Fatalf("args = %v, want %v", gotArgs, want)
		}
	})

	t.Run("import sets id and name and rejects empty", func(t *testing.T) {
		r, schemaResp := newInstanceResourceWithRunner(t, nil)
		emptyVal := makeInstanceResourceValue(t, ctx, schemaResp, map[string]tftypes.Value{
			"id":         tftypes.NewValue(tftypes.String, nil),
			"name":       tftypes.NewValue(tftypes.String, nil),
			"state":      tftypes.NewValue(tftypes.String, nil),
			"release":    tftypes.NewValue(tftypes.String, nil),
			"image_hash": tftypes.NewValue(tftypes.String, nil),
			"ipv4":       tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, nil),
		})

		resp := &resource.ImportStateResponse{State: tfsdk.State{Raw: emptyVal, Schema: schemaResp.Schema}}
		r.ImportState(ctx, resource.ImportStateRequest{ID: "existing-vm"}, resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics.Errors())
		}
		var got InstanceResourceModel
		if diags := resp.State.Get(ctx, &got); diags.HasError() {
			t.Fatalf("decode error: %v", diags.Errors())
		}
		if got.Id.ValueString() != "existing-vm" || got.Name.ValueString() != "existing-vm" {
			t.Fatalf("got id=%v name=%v, want existing-vm", got.Id, got.Name)
		}

		errResp := &resource.ImportStateResponse{State: tfsdk.State{Raw: emptyVal, Schema: schemaResp.Schema}}
		r.ImportState(ctx, resource.ImportStateRequest{ID: ""}, errResp)
		if !errResp.Diagnostics.HasError() {
			t.Fatal("expected error diagnostic for empty import ID")
		}
	})
}

func TestInstanceResourceNetworks(t *testing.T) {
	ctx := context.Background()
	var launchArgs []string
	r, schemaResp := newInstanceResourceWithRunner(t, func(_ context.Context, _ io.Reader, _ string, args ...string) ([]byte, []byte, error) {
		if args[0] == "launch" {
			launchArgs = args
			return nil, nil, nil
		}
		return []byte(`{"info":{"net-vm":{"state":"Running","release":"Ubuntu 24.04 LTS","image_hash":"h1","ipv4":["192.168.64.20"]}}}`), nil, nil
	})

	objType := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	listType := objType.AttributeTypes["networks"].(tftypes.List)
	elemType := listType.ElementType.(tftypes.Object)

	netsVal := tftypes.NewValue(listType, []tftypes.Value{
		tftypes.NewValue(elemType, map[string]tftypes.Value{
			"name": tftypes.NewValue(tftypes.String, "en0"),
			"mode": tftypes.NewValue(tftypes.String, "auto"),
			"mac":  tftypes.NewValue(tftypes.String, "52:54:00:ab:cd:ef"),
		}),
	})
	planVal := makeInstanceResourceValue(t, ctx, schemaResp, map[string]tftypes.Value{
		"name":     tftypes.NewValue(tftypes.String, "net-vm"),
		"bridged":  tftypes.NewValue(tftypes.Bool, true),
		"networks": netsVal,
	})

	resp := &resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	r.Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan{Raw: planVal, Schema: schemaResp.Schema}}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics.Errors())
	}

	want := []string{"launch", "--name", "net-vm", "--bridged", "--network", "name=en0,mode=auto,mac=52:54:00:ab:cd:ef", "--timeout", "900"}
	if !reflect.DeepEqual(launchArgs, want) {
		t.Fatalf("launchArgs = %v, want %v", launchArgs, want)
	}
}

func TestNetworksDataSourceRead(t *testing.T) {
	ctx := context.Background()

	t.Run("success", func(t *testing.T) {
		d := &NetworksDataSource{client: NewMultipassClientWithRunner("", func(_ context.Context, _ io.Reader, _ string, _ ...string) ([]byte, []byte, error) {
			return []byte(`{"list":[{"name":"en0","type":"ethernet","description":"Ethernet"}]}`), nil, nil
		})}
		var schemaResp datasource.SchemaResponse
		d.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)

		resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
		d.Read(ctx, datasource.ReadRequest{}, resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics.Errors())
		}

		var got NetworksDataSourceModel
		if diags := resp.State.Get(ctx, &got); diags.HasError() {
			t.Fatalf("decode error: %v", diags.Errors())
		}
		if got.Id.ValueString() != "networks" || len(got.Networks) != 1 || got.Networks[0].Name.ValueString() != "en0" {
			t.Fatalf("unexpected result: %+v", got)
		}
	})

	t.Run("error", func(t *testing.T) {
		d := &NetworksDataSource{client: NewMultipassClientWithRunner("", func(_ context.Context, _ io.Reader, _ string, _ ...string) ([]byte, []byte, error) {
			return nil, []byte("boom"), errors.New("exit status 1")
		})}
		var schemaResp datasource.SchemaResponse
		d.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)

		resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
		d.Read(ctx, datasource.ReadRequest{}, resp)
		if !resp.Diagnostics.HasError() {
			t.Fatal("expected diagnostic error")
		}
	})
}

func TestInstanceResourceLifecycleAndResize(t *testing.T) {
	ctx := context.Background()

	t.Run("create with desired_state Stopped stops instance", func(t *testing.T) {
		var calls [][]string
		r, schemaResp := newInstanceResourceWithRunner(t, func(_ context.Context, _ io.Reader, _ string, args ...string) ([]byte, []byte, error) {
			calls = append(calls, args)
			if args[0] == "info" {
				return []byte(`{"info":{"lc-vm":{"state":"Stopped","release":"Ubuntu 24.04 LTS","image_hash":"h1","ipv4":[]}}}`), nil, nil
			}
			return nil, nil, nil
		})

		planVal := makeInstanceResourceValue(t, ctx, schemaResp, map[string]tftypes.Value{
			"name":          tftypes.NewValue(tftypes.String, "lc-vm"),
			"desired_state": tftypes.NewValue(tftypes.String, "Stopped"),
		})
		resp := &resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
		r.Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan{Raw: planVal, Schema: schemaResp.Schema}}, resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics.Errors())
		}
		want := [][]string{
			{"launch", "--name", "lc-vm", "--timeout", "900"},
			{"stop", "lc-vm"},
			{"info", "lc-vm", "--format", "json"},
		}
		if !reflect.DeepEqual(calls, want) {
			t.Fatalf("calls = %v, want %v", calls, want)
		}
	})

	t.Run("create with desired_state Suspended suspends instance", func(t *testing.T) {
		var calls [][]string
		r, schemaResp := newInstanceResourceWithRunner(t, func(_ context.Context, _ io.Reader, _ string, args ...string) ([]byte, []byte, error) {
			calls = append(calls, args)
			if args[0] == "info" {
				return []byte(`{"info":{"lc-vm":{"state":"Suspended","release":"Ubuntu 24.04 LTS","image_hash":"h1","ipv4":[]}}}`), nil, nil
			}
			return nil, nil, nil
		})

		planVal := makeInstanceResourceValue(t, ctx, schemaResp, map[string]tftypes.Value{
			"name":          tftypes.NewValue(tftypes.String, "lc-vm"),
			"desired_state": tftypes.NewValue(tftypes.String, "Suspended"),
		})
		resp := &resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
		r.Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan{Raw: planVal, Schema: schemaResp.Schema}}, resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics.Errors())
		}
		want := [][]string{
			{"launch", "--name", "lc-vm", "--timeout", "900"},
			{"suspend", "lc-vm"},
			{"info", "lc-vm", "--format", "json"},
		}
		if !reflect.DeepEqual(calls, want) {
			t.Fatalf("calls = %v, want %v", calls, want)
		}
	})

	t.Run("read tracks desired_state drift only when set", func(t *testing.T) {
		r, schemaResp := newInstanceResourceWithRunner(t, func(_ context.Context, _ io.Reader, _ string, _ ...string) ([]byte, []byte, error) {
			return []byte(`{"info":{"lc-vm":{"state":"Stopped","release":"Ubuntu 24.04 LTS","image_hash":"h1","ipv4":[]}}}`), nil, nil
		})

		withDesired := makeInstanceResourceValue(t, ctx, schemaResp, map[string]tftypes.Value{
			"id":            tftypes.NewValue(tftypes.String, "lc-vm"),
			"name":          tftypes.NewValue(tftypes.String, "lc-vm"),
			"desired_state": tftypes.NewValue(tftypes.String, "Running"),
			"state":         tftypes.NewValue(tftypes.String, "Running"),
			"release":       tftypes.NewValue(tftypes.String, "Ubuntu 24.04 LTS"),
			"image_hash":    tftypes.NewValue(tftypes.String, "h1"),
			"ipv4":          tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, []tftypes.Value{}),
		})
		resp1 := &resource.ReadResponse{State: tfsdk.State{Raw: withDesired, Schema: schemaResp.Schema}}
		r.Read(ctx, resource.ReadRequest{State: tfsdk.State{Raw: withDesired, Schema: schemaResp.Schema}}, resp1)
		var got1 InstanceResourceModel
		_ = resp1.State.Get(ctx, &got1)
		if got1.DesiredState.ValueString() != "Stopped" {
			t.Fatalf("expected desired_state drift to Stopped, got %v", got1.DesiredState)
		}

		withoutDesired := makeInstanceResourceValue(t, ctx, schemaResp, map[string]tftypes.Value{
			"id":         tftypes.NewValue(tftypes.String, "lc-vm"),
			"name":       tftypes.NewValue(tftypes.String, "lc-vm"),
			"state":      tftypes.NewValue(tftypes.String, "Running"),
			"release":    tftypes.NewValue(tftypes.String, "Ubuntu 24.04 LTS"),
			"image_hash": tftypes.NewValue(tftypes.String, "h1"),
			"ipv4":       tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, []tftypes.Value{}),
		})
		resp2 := &resource.ReadResponse{State: tfsdk.State{Raw: withoutDesired, Schema: schemaResp.Schema}}
		r.Read(ctx, resource.ReadRequest{State: tfsdk.State{Raw: withoutDesired, Schema: schemaResp.Schema}}, resp2)
		var got2 InstanceResourceModel
		_ = resp2.State.Get(ctx, &got2)
		if !got2.DesiredState.IsNull() {
			t.Fatalf("expected unset desired_state to stay null, got %v", got2.DesiredState)
		}
	})

	t.Run("update resizes running instance via stop set start", func(t *testing.T) {
		var calls [][]string
		r, schemaResp := newInstanceResourceWithRunner(t, func(_ context.Context, _ io.Reader, _ string, args ...string) ([]byte, []byte, error) {
			calls = append(calls, args)
			if args[0] == "info" {
				return []byte(`{"info":{"rs-vm":{"state":"Running","release":"Ubuntu 24.04 LTS","image_hash":"h1","ipv4":["192.168.64.5"]}}}`), nil, nil
			}
			return nil, nil, nil
		})

		priorVal := makeInstanceResourceValue(t, ctx, schemaResp, map[string]tftypes.Value{
			"id":         tftypes.NewValue(tftypes.String, "rs-vm"),
			"name":       tftypes.NewValue(tftypes.String, "rs-vm"),
			"cpu":        tftypes.NewValue(tftypes.String, "1"),
			"memory":     tftypes.NewValue(tftypes.String, "1G"),
			"disk":       tftypes.NewValue(tftypes.String, "5G"),
			"state":      tftypes.NewValue(tftypes.String, "Running"),
			"release":    tftypes.NewValue(tftypes.String, "Ubuntu 24.04 LTS"),
			"image_hash": tftypes.NewValue(tftypes.String, "h1"),
			"ipv4":       tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, []tftypes.Value{}),
		})
		planVal := makeInstanceResourceValue(t, ctx, schemaResp, map[string]tftypes.Value{
			"name":   tftypes.NewValue(tftypes.String, "rs-vm"),
			"cpu":    tftypes.NewValue(tftypes.String, "2"),
			"memory": tftypes.NewValue(tftypes.String, "4G"),
			"disk":   tftypes.NewValue(tftypes.String, "10G"),
		})

		resp := &resource.UpdateResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
		r.Update(ctx, resource.UpdateRequest{
			State: tfsdk.State{Raw: priorVal, Schema: schemaResp.Schema},
			Plan:  tfsdk.Plan{Raw: planVal, Schema: schemaResp.Schema},
		}, resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics.Errors())
		}

		want := [][]string{
			{"info", "rs-vm", "--format", "json"},
			{"stop", "rs-vm"},
			{"set", "local.rs-vm.cpus=2"},
			{"set", "local.rs-vm.memory=4G"},
			{"set", "local.rs-vm.disk=10G"},
			{"start", "rs-vm"},
			{"info", "rs-vm", "--format", "json"},
		}
		if !reflect.DeepEqual(calls, want) {
			t.Fatalf("calls = %v, want %v", calls, want)
		}
	})

	t.Run("update resize with desired_state Stopped does not restart", func(t *testing.T) {
		var calls [][]string
		r, schemaResp := newInstanceResourceWithRunner(t, func(_ context.Context, _ io.Reader, _ string, args ...string) ([]byte, []byte, error) {
			calls = append(calls, args)
			if args[0] == "info" {
				if len(calls) == 1 {
					return []byte(`{"info":{"rs-vm":{"state":"Running","release":"Ubuntu 24.04 LTS","image_hash":"h1","ipv4":[]}}}`), nil, nil
				}
				return []byte(`{"info":{"rs-vm":{"state":"Stopped","release":"Ubuntu 24.04 LTS","image_hash":"h1","ipv4":[]}}}`), nil, nil
			}
			return nil, nil, nil
		})

		priorVal := makeInstanceResourceValue(t, ctx, schemaResp, map[string]tftypes.Value{
			"id":            tftypes.NewValue(tftypes.String, "rs-vm"),
			"name":          tftypes.NewValue(tftypes.String, "rs-vm"),
			"memory":        tftypes.NewValue(tftypes.String, "1G"),
			"desired_state": tftypes.NewValue(tftypes.String, "Running"),
			"state":         tftypes.NewValue(tftypes.String, "Running"),
			"release":       tftypes.NewValue(tftypes.String, "Ubuntu 24.04 LTS"),
			"image_hash":    tftypes.NewValue(tftypes.String, "h1"),
			"ipv4":          tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, []tftypes.Value{}),
		})
		planVal := makeInstanceResourceValue(t, ctx, schemaResp, map[string]tftypes.Value{
			"name":          tftypes.NewValue(tftypes.String, "rs-vm"),
			"memory":        tftypes.NewValue(tftypes.String, "2G"),
			"desired_state": tftypes.NewValue(tftypes.String, "Stopped"),
		})

		resp := &resource.UpdateResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
		r.Update(ctx, resource.UpdateRequest{
			State: tfsdk.State{Raw: priorVal, Schema: schemaResp.Schema},
			Plan:  tfsdk.Plan{Raw: planVal, Schema: schemaResp.Schema},
		}, resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics.Errors())
		}

		want := [][]string{
			{"info", "rs-vm", "--format", "json"},
			{"stop", "rs-vm"},
			{"set", "local.rs-vm.memory=2G"},
			{"info", "rs-vm", "--format", "json"},
		}
		if !reflect.DeepEqual(calls, want) {
			t.Fatalf("calls = %v, want %v", calls, want)
		}
	})

	t.Run("update Stopped to Suspended calls start then suspend", func(t *testing.T) {
		var calls [][]string
		r, schemaResp := newInstanceResourceWithRunner(t, func(_ context.Context, _ io.Reader, _ string, args ...string) ([]byte, []byte, error) {
			calls = append(calls, args)
			if args[0] == "info" {
				if len(calls) == 1 {
					return []byte(`{"info":{"sus-vm":{"state":"Stopped","release":"Ubuntu 24.04 LTS","image_hash":"h1","ipv4":[]}}}`), nil, nil
				}
				return []byte(`{"info":{"sus-vm":{"state":"Suspended","release":"Ubuntu 24.04 LTS","image_hash":"h1","ipv4":[]}}}`), nil, nil
			}
			return nil, nil, nil
		})

		priorVal := makeInstanceResourceValue(t, ctx, schemaResp, map[string]tftypes.Value{
			"id":            tftypes.NewValue(tftypes.String, "sus-vm"),
			"name":          tftypes.NewValue(tftypes.String, "sus-vm"),
			"desired_state": tftypes.NewValue(tftypes.String, "Stopped"),
			"state":         tftypes.NewValue(tftypes.String, "Stopped"),
			"release":       tftypes.NewValue(tftypes.String, "Ubuntu 24.04 LTS"),
			"image_hash":    tftypes.NewValue(tftypes.String, "h1"),
			"ipv4":          tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, []tftypes.Value{}),
		})
		planVal := makeInstanceResourceValue(t, ctx, schemaResp, map[string]tftypes.Value{
			"name":          tftypes.NewValue(tftypes.String, "sus-vm"),
			"desired_state": tftypes.NewValue(tftypes.String, "Suspended"),
		})

		resp := &resource.UpdateResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
		r.Update(ctx, resource.UpdateRequest{
			State: tfsdk.State{Raw: priorVal, Schema: schemaResp.Schema},
			Plan:  tfsdk.Plan{Raw: planVal, Schema: schemaResp.Schema},
		}, resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics.Errors())
		}

		want := [][]string{
			{"info", "sus-vm", "--format", "json"},
			{"start", "sus-vm"},
			{"suspend", "sus-vm"},
			{"info", "sus-vm", "--format", "json"},
		}
		if !reflect.DeepEqual(calls, want) {
			t.Fatalf("calls = %v, want %v", calls, want)
		}
	})
}

func TestInstanceDataSourceRead(t *testing.T) {
	ctx := context.Background()

	makeConfig := func(schemaResp datasource.SchemaResponse, nameVal tftypes.Value) tfsdk.Config {
		objType := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
		return tfsdk.Config{
			Schema: schemaResp.Schema,
			Raw: tftypes.NewValue(objType, map[string]tftypes.Value{
				"id":        tftypes.NewValue(tftypes.String, nil),
				"name":      nameVal,
				"instance":  tftypes.NewValue(objType.AttributeTypes["instance"], nil),
				"instances": tftypes.NewValue(objType.AttributeTypes["instances"], nil),
			}),
		}
	}

	t.Run("query by name populates instance.name", func(t *testing.T) {
		d := &InstanceDataSource{client: NewMultipassClientWithRunner("", func(_ context.Context, _ io.Reader, _ string, _ ...string) ([]byte, []byte, error) {
			return []byte(`{"info":{"web-vm":{"state":"Running","release":"Ubuntu 24.04 LTS","image_hash":"h1","ipv4":["192.168.64.7"]}}}`), nil, nil
		})}
		var schemaResp datasource.SchemaResponse
		d.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)

		resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
		d.Read(ctx, datasource.ReadRequest{Config: makeConfig(schemaResp, tftypes.NewValue(tftypes.String, "web-vm"))}, resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics.Errors())
		}

		var got InstanceDataSourceModel
		if diags := resp.State.Get(ctx, &got); diags.HasError() {
			t.Fatalf("decode error: %v", diags.Errors())
		}
		if got.Id.ValueString() != "web-vm" || got.Instance == nil || got.Instance.Name.ValueString() != "web-vm" {
			t.Fatalf("unexpected data source result: id=%v instance=%+v", got.Id, got.Instance)
		}
		if got.Instances != nil {
			t.Fatalf("expected Instances to be nil, got %+v", got.Instances)
		}
	})

	t.Run("list all instances", func(t *testing.T) {
		d := &InstanceDataSource{client: NewMultipassClientWithRunner("", func(_ context.Context, _ io.Reader, _ string, _ ...string) ([]byte, []byte, error) {
			return []byte(`{"list":[{"name":"vm1","state":"Running","ipv4":["192.168.64.2"],"release":"24.04 LTS"},{"name":"vm2","state":"Stopped","ipv4":[],"release":"24.04 LTS"}]}`), nil, nil
		})}
		var schemaResp datasource.SchemaResponse
		d.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)

		resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
		d.Read(ctx, datasource.ReadRequest{Config: makeConfig(schemaResp, tftypes.NewValue(tftypes.String, nil))}, resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics.Errors())
		}

		var got InstanceDataSourceModel
		if diags := resp.State.Get(ctx, &got); diags.HasError() {
			t.Fatalf("decode error: %v", diags.Errors())
		}
		if got.Id.ValueString() != "all-instances" || len(got.Instances) != 2 || got.Instance != nil {
			t.Fatalf("unexpected list result: id=%v len=%d instance=%+v", got.Id, len(got.Instances), got.Instance)
		}
	})

	t.Run("nonexistent instance returns diagnostic error", func(t *testing.T) {
		d := &InstanceDataSource{client: NewMultipassClientWithRunner("", func(_ context.Context, _ io.Reader, _ string, _ ...string) ([]byte, []byte, error) {
			return nil, []byte(`instance "nope" does not exist`), errors.New("exit status 2")
		})}
		var schemaResp datasource.SchemaResponse
		d.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)

		resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
		d.Read(ctx, datasource.ReadRequest{Config: makeConfig(schemaResp, tftypes.NewValue(tftypes.String, "nope"))}, resp)
		if !resp.Diagnostics.HasError() {
			t.Fatal("expected diagnostic error for nonexistent instance")
		}
	})
}
