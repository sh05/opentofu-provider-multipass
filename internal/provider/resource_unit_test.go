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
		"id":         tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"name":       tftypes.NewValue(tftypes.String, nil),
		"image":      tftypes.NewValue(tftypes.String, nil),
		"cpu":        tftypes.NewValue(tftypes.String, nil),
		"memory":     tftypes.NewValue(tftypes.String, nil),
		"disk":               tftypes.NewValue(tftypes.String, nil),
		"cloud_init":         tftypes.NewValue(tftypes.String, nil),
		"cloud_init_content": tftypes.NewValue(tftypes.String, nil),
		"state":              tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"release":    tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"image_hash": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"ipv4":       tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, tftypes.UnknownValue),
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
