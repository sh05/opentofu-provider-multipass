package provider

import (
	"context"
	"errors"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func str(v string) tftypes.Value { return tftypes.NewValue(tftypes.String, v) }

// fakeVM is a minimal stateful stand-in for the Multipass CLI, including its refusal
// to stop suspended instances. fail makes the named subcommand return an error.
type fakeVM struct {
	state    string
	settings map[string]string
	mounts   string
	fail     string
	calls    []string
}

func (f *fakeVM) run(_ context.Context, _ io.Reader, _ string, args ...string) ([]byte, []byte, error) {
	if args[0] == "info" {
		mounts := f.mounts
		if mounts == "" {
			mounts = "{}"
		}
		return []byte(`{"info":{"vm":{"state":"` + f.state + `","release":"Ubuntu 22.04.5 LTS","image_hash":"h1","ipv4":[],"mounts":` + mounts + `}}}`), nil, nil
	}
	if args[0] == "get" {
		return []byte(f.settings[strings.TrimPrefix(args[1], "local.vm.")] + "\n"), nil, nil
	}
	f.calls = append(f.calls, strings.Join(args, " "))
	if args[0] == f.fail {
		return nil, []byte(args[0] + " failed"), errors.New("exit status 2")
	}
	switch args[0] {
	case "launch", "start":
		f.state = "Running"
	case "suspend":
		f.state = "Suspended"
	case "stop":
		if f.state == "Suspended" {
			return nil, []byte("Cannot shut down suspended instance"), errors.New("exit status 2")
		}
		f.state = "Stopped"
	}
	return nil, nil, nil
}

func TestInstanceResourceCreateKeepsStateAfterPartialFailure(t *testing.T) {
	ctx := context.Background()
	for _, fail := range []string{"mount", "stop"} {
		t.Run(fail, func(t *testing.T) {
			vm := &fakeVM{fail: fail}
			r, schemaResp := newInstanceResourceWithRunner(t, vm.run)
			vals := map[string]tftypes.Value{"name": str("vm"), "desired_state": str("Stopped")}
			if fail == "mount" {
				vals["mounts"] = makeMountsSetValue(t, ctx, schemaResp, []map[string]tftypes.Value{{"source": str("/missing"), "target": str("/data")}})
			}
			plan := makeInstanceResourceValue(t, ctx, schemaResp, vals)
			resp := &resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}}
			r.Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan{Raw: plan, Schema: schemaResp.Schema}}, resp)

			if !resp.Diagnostics.HasError() {
				t.Fatal("expected an error")
			}
			if resp.State.Raw.IsNull() {
				t.Fatal("launched instance was not saved to state")
			}
			if !resp.State.Raw.IsFullyKnown() {
				t.Fatalf("state contains unknown values: %s", resp.State.Raw)
			}
			var got InstanceResourceModel
			if diags := resp.State.Get(ctx, &got); diags.HasError() {
				t.Fatal(diags)
			}
			if got.Id.ValueString() != "vm" {
				t.Fatalf("id = %v, want vm", got.Id)
			}
		})
	}

	t.Run("launch failure saves nothing", func(t *testing.T) {
		vm := &fakeVM{fail: "launch"}
		r, schemaResp := newInstanceResourceWithRunner(t, vm.run)
		plan := makeInstanceResourceValue(t, ctx, schemaResp, map[string]tftypes.Value{"name": str("vm")})
		resp := &resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}}
		r.Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan{Raw: plan, Schema: schemaResp.Schema}}, resp)
		if !resp.Diagnostics.HasError() || !resp.State.Raw.IsNull() {
			t.Fatal("expected an error and no saved state")
		}
	})
}

func TestInstanceResourceUpdatePowerTransitions(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name, state, desired, cpu, fail string
		want                            []string
		wantErr                         bool
	}{
		{name: "resize suspended", state: "Suspended", desired: "Suspended", cpu: "2",
			want: []string{"start vm", "stop vm", "set local.vm.cpus=2", "start vm", "suspend vm"}},
		{name: "suspended to stopped", state: "Suspended", desired: "Stopped", cpu: "1",
			want: []string{"start vm", "stop vm"}},
		{name: "failed resize restarts", state: "Running", desired: "Running", cpu: "2", fail: "set", wantErr: true,
			want: []string{"stop vm", "set local.vm.cpus=2", "start vm"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			vm := &fakeVM{state: tc.state, fail: tc.fail}
			r, schemaResp := newInstanceResourceWithRunner(t, vm.run)
			prior := makeInstanceResourceValue(t, ctx, schemaResp, map[string]tftypes.Value{
				"id": str("vm"), "name": str("vm"), "cpu": str("1"), "desired_state": str(tc.state),
				"state": str(tc.state), "release": str(""), "image_hash": str("h1"),
				"ipv4": tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, []tftypes.Value{}),
			})
			plan := makeInstanceResourceValue(t, ctx, schemaResp, map[string]tftypes.Value{
				"name": str("vm"), "cpu": str(tc.cpu), "desired_state": str(tc.desired),
			})
			resp := &resource.UpdateResponse{State: tfsdk.State{Raw: prior, Schema: schemaResp.Schema}}
			r.Update(ctx, resource.UpdateRequest{
				State: tfsdk.State{Raw: prior, Schema: schemaResp.Schema},
				Plan:  tfsdk.Plan{Raw: plan, Schema: schemaResp.Schema},
			}, resp)
			if resp.Diagnostics.HasError() != tc.wantErr {
				t.Fatalf("diagnostics = %v, wantErr %v", resp.Diagnostics, tc.wantErr)
			}
			if !reflect.DeepEqual(vm.calls, tc.want) {
				t.Fatalf("calls = %q, want %q", vm.calls, tc.want)
			}
		})
	}
}

type fakeRunnerProvider struct {
	MultipassProvider
	runner CommandRunner
}

func (p *fakeRunnerProvider) Configure(_ context.Context, _ provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	resp.ResourceData = NewMultipassClientWithRunner("multipass", p.runner)
}

// protoInstance drives the resource through the plugin protocol, as OpenTofu does,
// so that private state is carried between operations.
type protoInstance struct {
	t       *testing.T
	server  tfprotov6.ProviderServer
	typ     tftypes.Type
	schema  resource.SchemaResponse
	state   *tfprotov6.DynamicValue
	private []byte
}

const instanceType = "multipass_instance"

func importInstance(t *testing.T, vm *fakeVM) *protoInstance {
	t.Helper()
	ctx := context.Background()
	_, schemaResp := newInstanceResourceWithRunner(t, nil)
	p := &protoInstance{
		t: t, schema: schemaResp, typ: schemaResp.Schema.Type().TerraformType(ctx),
		server: providerserver.NewProtocol6(&fakeRunnerProvider{runner: vm.run})(),
	}
	cfgType := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"binary_path": tftypes.String}}
	cfg, err := tfprotov6.NewDynamicValue(cfgType, tftypes.NewValue(cfgType, map[string]tftypes.Value{"binary_path": tftypes.NewValue(tftypes.String, nil)}))
	p.check(err, nil)
	conf, err := p.server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: &cfg})
	p.check(err, conf.Diagnostics)

	imp, err := p.server.ImportResourceState(ctx, &tfprotov6.ImportResourceStateRequest{TypeName: instanceType, ID: "vm"})
	p.check(err, imp.Diagnostics)
	read, err := p.server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{
		TypeName: instanceType, CurrentState: imp.ImportedResources[0].State, Private: imp.ImportedResources[0].Private,
	})
	p.check(err, read.Diagnostics)
	p.state, p.private = read.NewState, read.Private
	return p
}

func (p *protoInstance) check(err error, diags []*tfprotov6.Diagnostic) {
	p.t.Helper()
	if err != nil {
		p.t.Fatal(err)
	}
	for _, d := range diags {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			p.t.Fatalf("%s: %s", d.Summary, d.Detail)
		}
	}
}

func (p *protoInstance) config(vals map[string]tftypes.Value) *tfprotov6.DynamicValue {
	p.t.Helper()
	ctx := context.Background()
	all := map[string]tftypes.Value{
		"id": tftypes.NewValue(tftypes.String, nil), "name": str("vm"), "state": tftypes.NewValue(tftypes.String, nil),
		"release": tftypes.NewValue(tftypes.String, nil), "image_hash": tftypes.NewValue(tftypes.String, nil),
		"ipv4": tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, nil),
	}
	for k, v := range vals {
		all[k] = v
	}
	dv, err := tfprotov6.NewDynamicValue(p.typ, makeInstanceResourceValue(p.t, ctx, p.schema, all))
	p.check(err, nil)
	return &dv
}

func (p *protoInstance) plan(vals map[string]tftypes.Value) *tfprotov6.PlanResourceChangeResponse {
	p.t.Helper()
	cfg := p.config(vals)
	resp, err := p.server.PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{
		TypeName: instanceType, PriorState: p.state, ProposedNewState: cfg, Config: cfg, PriorPrivate: p.private,
	})
	p.check(err, resp.Diagnostics)
	return resp
}

func (p *protoInstance) apply(vals map[string]tftypes.Value) {
	p.t.Helper()
	planned := p.plan(vals)
	if len(planned.RequiresReplace) > 0 {
		p.t.Fatalf("plan replaces the instance because of %v", planned.RequiresReplace)
	}
	resp, err := p.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{
		TypeName: instanceType, PriorState: p.state, PlannedState: planned.PlannedState, Config: p.config(vals), PlannedPrivate: planned.PlannedPrivate,
	})
	p.check(err, resp.Diagnostics)
	p.state, p.private = resp.NewState, resp.Private
}

func TestInstanceResourceImportAdoptsConfiguration(t *testing.T) {
	ctx := context.Background()
	newVM := func() *fakeVM {
		return &fakeVM{state: "Running", settings: map[string]string{"cpus": "2", "memory": "2.0GiB", "disk": "10.0GiB"}}
	}
	_, schemaResp := newInstanceResourceWithRunner(t, nil)
	netType := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object).AttributeTypes["networks"].(tftypes.List)
	networks := tftypes.NewValue(netType, []tftypes.Value{tftypes.NewValue(netType.ElementType, map[string]tftypes.Value{
		"name": str("en0"), "mode": tftypes.NewValue(tftypes.String, nil), "mac": tftypes.NewValue(tftypes.String, nil),
	})})
	full := func() map[string]tftypes.Value {
		return map[string]tftypes.Value{
			"image": str("22.04"), "cpu": str("2"), "memory": str("2048M"), "disk": str("10G"),
			"cloud_init_content": str("#cloud-config\n"), "bridged": tftypes.NewValue(tftypes.Bool, false), "networks": networks,
		}
	}

	t.Run("matching config leaves the VM untouched", func(t *testing.T) {
		vm := newVM()
		p := importInstance(t, vm)
		planned := p.plan(full())
		if len(planned.RequiresReplace) > 0 {
			t.Fatalf("plan replaces the imported instance because of %v", planned.RequiresReplace)
		}
		var warned []string
		for _, d := range planned.Diagnostics {
			warned = append(warned, d.Attribute.String())
		}
		for _, name := range []string{"image", "cloud_init_content", "bridged", "networks"} {
			if !slices.ContainsFunc(warned, func(s string) bool { return strings.Contains(s, `"`+name+`"`) }) {
				t.Errorf("no warning for %s, got %v", name, warned)
			}
		}
		p.apply(full())
		if len(vm.calls) > 0 {
			t.Fatalf("unexpected commands: %q", vm.calls)
		}

		changed := full()
		changed["image"] = str("24.04")
		if len(p.plan(changed).RequiresReplace) == 0 {
			t.Error("image change after adoption should replace the instance")
		}
	})

	t.Run("normal rules apply after adoption", func(t *testing.T) {
		p := importInstance(t, newVM())
		p.apply(map[string]tftypes.Value{"cpu": str("2")})
		for name, v := range map[string]string{"image": "22.04", "disk": "10G"} {
			if len(p.plan(map[string]tftypes.Value{"cpu": str("2"), name: str(v)}).RequiresReplace) == 0 {
				t.Errorf("adding %s after adoption should replace the instance", name)
			}
		}
	})

	t.Run("different size is applied in place", func(t *testing.T) {
		vm := newVM()
		p := importInstance(t, vm)
		cfg := full()
		cfg["disk"] = str("20G")
		p.apply(cfg)
		if want := []string{"stop vm", "set local.vm.disk=20G", "start vm"}; !reflect.DeepEqual(vm.calls, want) {
			t.Fatalf("calls = %q, want %q", vm.calls, want)
		}
	})

	t.Run("existing mounts", func(t *testing.T) {
		for target, want := range map[string][]string{
			"/same":  nil,
			"/other": {"umount vm:/other", "mount /src vm:/other"},
			"/new":   {"mount /src vm:/new"},
		} {
			vm := newVM()
			vm.mounts = `{"/same":{"source_path":"/src"},"/other":{"source_path":"/old"}}`
			p := importInstance(t, vm)
			p.apply(map[string]tftypes.Value{"mounts": makeMountsSetValue(t, ctx, schemaResp, []map[string]tftypes.Value{{"source": str("/src"), "target": str(target)}})})
			if !reflect.DeepEqual(vm.calls, want) {
				t.Errorf("%s: calls = %q, want %q", target, vm.calls, want)
			}
		}
	})
}
