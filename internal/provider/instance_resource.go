package provider

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/sh05/terraform-provider-multipass/internal/common"
)

// Ensure provider defined types fully satisfy framework interfaces.
var _ resource.Resource = &InstanceResource{}
var _ resource.ResourceWithImportState = &InstanceResource{}
var _ resource.ResourceWithValidateConfig = &InstanceResource{}

func NewInstanceResource() resource.Resource {
	return &InstanceResource{}
}

// InstanceResource defines the resource implementation.
type InstanceResource struct {
	client *MultipassClient
}

// MountModel describes a host-to-guest directory mount configuration.
type MountModel struct {
	Source types.String `tfsdk:"source"`
	Target types.String `tfsdk:"target"`
	Type   types.String `tfsdk:"type"`
	UIDMap types.List   `tfsdk:"uid_map"`
	GIDMap types.List   `tfsdk:"gid_map"`
}

// NetworkModel describes an additional network interface attached at launch time.
type NetworkModel struct {
	Name types.String `tfsdk:"name"`
	Mode types.String `tfsdk:"mode"`
	MAC  types.String `tfsdk:"mac"`
}

// InstanceResourceModel describes the resource data model.
type InstanceResourceModel struct {
	Id               types.String   `tfsdk:"id"`
	Name             types.String   `tfsdk:"name"`
	Image            types.String   `tfsdk:"image"`
	CPU              types.String   `tfsdk:"cpu"`
	Memory           types.String   `tfsdk:"memory"`
	Disk             types.String   `tfsdk:"disk"`
	CloudInit        types.String   `tfsdk:"cloud_init"`
	CloudInitContent types.String   `tfsdk:"cloud_init_content"`
	Bridged          types.Bool     `tfsdk:"bridged"`
	Networks         types.List     `tfsdk:"networks"`
	Mounts           types.Set      `tfsdk:"mounts"`
	DesiredState     types.String   `tfsdk:"desired_state"`
	State            types.String   `tfsdk:"state"`
	Release          types.String   `tfsdk:"release"`
	ImageHash        types.String   `tfsdk:"image_hash"`
	IPv4             types.List     `tfsdk:"ipv4"`
	Timeouts         timeouts.Value `tfsdk:"timeouts"`
}

func (r *InstanceResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_instance"
}

func (r *InstanceResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Multipass instance resource",

		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Instance identifier",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Instance name",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					instanceNameValidator{},
				},
			},
			"image": schema.StringAttribute{
				MarkdownDescription: "Ubuntu image to use (e.g. 'ubuntu', '22.04', '24.04')",
				Optional:            true,
				PlanModifiers: []planmodifier.String{
					replaceStringUnlessImported(),
				},
			},
			"cpu": schema.StringAttribute{
				MarkdownDescription: "Number of CPUs to allocate (minimum: 1). Changes are applied in place (stopping and restoring the instance if needed).",
				Optional:            true,
				PlanModifiers: []planmodifier.String{
					requiresReplaceIfRemoved{},
				},
				Validators: []validator.String{
					cpuValidator{},
				},
			},
			"memory": schema.StringAttribute{
				MarkdownDescription: "Amount of memory to allocate (e.g. '1G', '512M'; minimum: 512M). Changes are applied in place (stopping and restoring the instance if needed).",
				Optional:            true,
				PlanModifiers: []planmodifier.String{
					requiresReplaceIfRemoved{},
				},
				Validators: []validator.String{
					sizeValidator{minBytes: minMemoryBytes, minHuman: "512M", fieldName: "Memory"},
				},
			},
			"disk": schema.StringAttribute{
				MarkdownDescription: "Disk space to allocate (e.g. '5G', '10G'; minimum: 1G). Expansions are applied in place; shrinking requires replacement.",
				Optional:            true,
				PlanModifiers: []planmodifier.String{
					diskRequiresReplaceOnShrink{},
				},
				Validators: []validator.String{
					sizeValidator{minBytes: minDiskBytes, minHuman: "1G", fieldName: "Disk"},
				},
			},
			"cloud_init": schema.StringAttribute{
				MarkdownDescription: "Path or URL to a cloud-init configuration file. Conflicts with `cloud_init_content`.",
				Optional:            true,
				PlanModifiers: []planmodifier.String{
					replaceStringUnlessImported(),
				},
				Validators: []validator.String{
					cloudInitValidator{},
				},
			},
			"cloud_init_content": schema.StringAttribute{
				MarkdownDescription: "Inline cloud-init user-data YAML content passed to Multipass via stdin (`--cloud-init -`). Conflicts with `cloud_init`.",
				Optional:            true,
				PlanModifiers: []planmodifier.String{
					replaceStringUnlessImported(),
				},
				Validators: []validator.String{
					cloudInitContentValidator{},
				},
			},
			"bridged": schema.BoolAttribute{
				MarkdownDescription: "Attach the instance to the configured bridged network (`multipass launch --bridged`).",
				Optional:            true,
				PlanModifiers: []planmodifier.Bool{
					replaceBoolUnlessImported(),
				},
			},
			"networks": schema.ListNestedAttribute{
				MarkdownDescription: "Additional network interfaces to attach at launch time (`multipass launch --network`).",
				Optional:            true,
				PlanModifiers: []planmodifier.List{
					replaceListUnlessImported(),
				},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							MarkdownDescription: "Host network interface name (see `data.multipass_networks`), or `bridged`.",
							Required:            true,
							Validators: []validator.String{
								nonEmptyPathValidator{fieldName: "Network Name"},
							},
						},
						"mode": schema.StringAttribute{
							MarkdownDescription: "Network address mode: `auto` or `manual`.",
							Optional:            true,
							Validators: []validator.String{
								oneOfValidator{allowed: []string{"auto", "manual"}, fieldName: "Network Mode"},
							},
						},
						"mac": schema.StringAttribute{
							MarkdownDescription: "Optional 6-octet colon-separated MAC address (e.g. `52:54:00:ab:cd:ef`).",
							Optional:            true,
							Validators: []validator.String{
								macAddressValidator{},
							},
						},
					},
				},
			},
			"mounts": schema.SetNestedAttribute{
				MarkdownDescription: "Host directories to mount inside the instance. Managed in place via `multipass mount` and `multipass umount`.",
				Optional:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"source": schema.StringAttribute{
							MarkdownDescription: "Host directory path to mount.",
							Required:            true,
							Validators: []validator.String{
								nonEmptyPathValidator{fieldName: "Mount Source"},
							},
						},
						"target": schema.StringAttribute{
							MarkdownDescription: "Target mount path inside the instance.",
							Required:            true,
							Validators: []validator.String{
								nonEmptyPathValidator{fieldName: "Mount Target"},
							},
						},
						"type": schema.StringAttribute{
							MarkdownDescription: "Mount type: `classic` or `native`.",
							Optional:            true,
							Validators: []validator.String{
								oneOfValidator{allowed: []string{"classic", "native"}, fieldName: "Mount Type"},
							},
						},
						"uid_map": schema.ListAttribute{
							MarkdownDescription: "List of UID mappings in `<host>:<instance>` format.",
							Optional:            true,
							ElementType:         types.StringType,
						},
						"gid_map": schema.ListAttribute{
							MarkdownDescription: "List of GID mappings in `<host>:<instance>` format.",
							Optional:            true,
							ElementType:         types.StringType,
						},
					},
				},
			},
			"desired_state": schema.StringAttribute{
				MarkdownDescription: "Desired power state of the instance: `Running`, `Stopped`, or `Suspended`. When unset, power state is not actively enforced.",
				Optional:            true,
				Validators: []validator.String{
					oneOfValidator{allowed: []string{"Running", "Stopped", "Suspended"}, fieldName: "Desired State"},
				},
			},
			"state": schema.StringAttribute{
				MarkdownDescription: "Current state of the instance",
				Computed:            true,
			},
			"release": schema.StringAttribute{
				MarkdownDescription: "Ubuntu release running on the instance",
				Computed:            true,
			},
			"image_hash": schema.StringAttribute{
				MarkdownDescription: "Hash of the image used to launch the instance",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"ipv4": schema.ListAttribute{
				MarkdownDescription: "IPv4 addresses assigned to the instance",
				Computed:            true,
				ElementType:         types.StringType,
			},
		},

		Blocks: map[string]schema.Block{
			"timeouts": timeouts.Block(ctx, timeouts.Opts{
				Create: true,
				Read:   true,
				Update: true,
				Delete: true,
			}),
		},
	}
}

func (r *InstanceResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	// Prevent panic if the provider has not been configured.
	if req.ProviderData == nil {
		return
	}

	client, ok := req.ProviderData.(*MultipassClient)

	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *MultipassClient, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)

		return
	}

	r.client = client
}

func (r *InstanceResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var data InstanceResourceModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if !data.CloudInit.IsNull() && !data.CloudInit.IsUnknown() &&
		!data.CloudInitContent.IsNull() && !data.CloudInitContent.IsUnknown() {
		resp.Diagnostics.AddAttributeError(
			path.Root("cloud_init_content"),
			"Conflicting Cloud-Init Attributes",
			"`cloud_init` and `cloud_init_content` cannot both be specified. Set only one.",
		)
	}

	if !data.Mounts.IsNull() && !data.Mounts.IsUnknown() {
		mounts, diags := decodeMounts(ctx, data.Mounts)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}

		seenTargets := make(map[string]struct{}, len(mounts))
		for _, m := range mounts {
			if !m.Target.IsNull() && !m.Target.IsUnknown() {
				target := m.Target.ValueString()
				if _, exists := seenTargets[target]; exists {
					resp.Diagnostics.AddAttributeError(
						path.Root("mounts"),
						"Duplicate Mount Target",
						fmt.Sprintf("Mount target %q is specified more than once.", target),
					)
				}
				seenTargets[target] = struct{}{}
			}
			resp.Diagnostics.Append(validateIDMapList(ctx, m.UIDMap, "uid_map")...)
			resp.Diagnostics.Append(validateIDMapList(ctx, m.GIDMap, "gid_map")...)
		}
	}
}

func (r *InstanceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data InstanceResourceModel

	// Read Terraform plan data into the model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Create timeout with default of 15 minutes
	createTimeout, diags := data.Timeouts.Create(ctx, 15*time.Minute)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Create context with timeout
	ctx, cancel := context.WithTimeout(ctx, createTimeout)
	defer cancel()

	var networkOpts []common.NetworkOptions
	if !data.Networks.IsNull() && !data.Networks.IsUnknown() {
		var networks []NetworkModel
		resp.Diagnostics.Append(data.Networks.ElementsAs(ctx, &networks, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		networkOpts = make([]common.NetworkOptions, len(networks))
		for i, n := range networks {
			networkOpts[i] = common.NetworkOptions{
				Name: n.Name.ValueString(),
				Mode: n.Mode.ValueString(),
				MAC:  n.MAC.ValueString(),
			}
		}
	}

	opts := &common.LaunchOptions{
		Name:             data.Name.ValueString(),
		Image:            data.Image.ValueString(),
		CPU:              data.CPU.ValueString(),
		Memory:           data.Memory.ValueString(),
		Disk:             data.Disk.ValueString(),
		CloudInit:        data.CloudInit.ValueString(),
		CloudInitContent: data.CloudInitContent.ValueString(),
		Bridged:          data.Bridged.ValueBool(),
		Networks:         networkOpts,
		Timeout:          createTimeout.String(),
	}

	tflog.Trace(ctx, "launching multipass instance", map[string]any{"name": opts.Name})

	if err := r.client.Launch(ctx, opts); err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to create instance, got error: %s", err))
		return
	}

	data.Id = data.Name

	// The VM exists from here on. Save it to state before any further step can fail,
	// so that a later error marks the resource as tainted instead of orphaning the VM.
	data.State = types.StringNull()
	data.Release = types.StringNull()
	data.ImageHash = types.StringNull()
	data.IPv4 = types.ListValueMust(types.StringType, []attr.Value{})
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if !data.Mounts.IsNull() && !data.Mounts.IsUnknown() {
		resp.Diagnostics.Append(r.reconcileMounts(ctx, data.Name.ValueString(), types.SetNull(data.Mounts.ElementType(ctx)), data.Mounts)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}

	if !data.DesiredState.IsNull() && !data.DesiredState.IsUnknown() && data.DesiredState.ValueString() != "Running" {
		if err := r.reconcilePowerState(ctx, data.Name.ValueString(), "Running", data.DesiredState.ValueString()); err != nil {
			resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to set desired state after creation, got error: %s", err))
			return
		}
	}

	instance, err := r.client.GetInstance(ctx, data.Name.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to read instance after creation, got error: %s", err))
		return
	}

	r.updateModelFromInstance(&data, instance)

	tflog.Trace(ctx, "created multipass instance")

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *InstanceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data InstanceResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Read timeout with default of 5 minutes
	readTimeout, diags := data.Timeouts.Read(ctx, 5*time.Minute)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()

	instance, err := r.client.GetInstance(ctx, data.Name.ValueString())
	if err != nil {
		if errors.Is(err, ErrInstanceNotFound) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to read instance, got error: %s", err))
		return
	}

	data.Id = data.Name
	r.updateModelFromInstance(&data, instance)

	if !data.Mounts.IsNull() && !data.Mounts.IsUnknown() {
		mounts, diags := decodeMounts(ctx, data.Mounts)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}

		kept := make([]MountModel, 0, len(mounts))
		for _, m := range mounts {
			if info, ok := instance.Mounts[m.Target.ValueString()]; ok && info.SourcePath == m.Source.ValueString() {
				kept = append(kept, m)
			}
		}

		updatedSet, setDiags := types.SetValueFrom(ctx, data.Mounts.ElementType(ctx), kept)
		resp.Diagnostics.Append(setDiags...)
		if resp.Diagnostics.HasError() {
			return
		}
		data.Mounts = updatedSet
	}

	if !data.DesiredState.IsNull() && !data.DesiredState.IsUnknown() {
		switch instance.State {
		case "Running", "Stopped", "Suspended":
			data.DesiredState = types.StringValue(instance.State)
		}
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *InstanceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data InstanceResourceModel
	var state InstanceResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Update timeout with default of 10 minutes
	updateTimeout, diags := data.Timeouts.Update(ctx, 10*time.Minute)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	ctx, cancel := context.WithTimeout(ctx, updateTimeout)
	defer cancel()

	// Apply in-place updates for hardware sizing (stop -> set -> restore), mounts,
	// and desired power state, then refresh computed attributes from Multipass.
	name := data.Name.ValueString()
	data.Id = state.Id

	current, err := r.client.GetInstance(ctx, name)
	if err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to read instance during update, got error: %s", err))
		return
	}
	currentState := current.State

	imported, diags := isImported(ctx, req.Private)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	var changes []instanceSetting
	for _, c := range []struct {
		key         string
		plan, state types.String
	}{
		{"cpus", data.CPU, state.CPU},
		{"memory", data.Memory, state.Memory},
		{"disk", data.Disk, state.Disk},
	} {
		if c.plan.IsNull() || c.plan.Equal(c.state) {
			continue
		}
		// The size is not tracked in state yet (e.g. after import), so ask Multipass
		// before stopping the VM for a value that it already has.
		if c.state.IsNull() && r.settingMatches(ctx, name, c.key, c.plan.ValueString()) {
			continue
		}
		changes = append(changes, instanceSetting{key: c.key, value: c.plan.ValueString()})
	}
	needsResize := len(changes) > 0

	if needsResize {
		if err := r.reconcilePowerState(ctx, name, currentState, "Stopped"); err != nil {
			resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to stop instance for resize, got error: %s", err))
			return
		}
		currentState = "Stopped"

		for _, c := range changes {
			if err := r.client.SetInstanceConfig(ctx, name, c.key, c.value); err != nil {
				resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to update %s configuration, got error: %s", c.key, err))
				if err := r.reconcilePowerState(ctx, name, currentState, current.State); err != nil {
					resp.Diagnostics.AddWarning("Instance Left Stopped", fmt.Sprintf("Unable to restore instance %q to %s after the failed resize: %s", name, current.State, err))
				}
				return
			}
		}
	}

	priorMounts := state.Mounts
	if imported && priorMounts.IsNull() {
		priorMounts, diags = existingMountsForPlan(ctx, current, data.Mounts)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
	}

	resp.Diagnostics.Append(r.reconcileMounts(ctx, name, priorMounts, data.Mounts)...)
	if resp.Diagnostics.HasError() {
		return
	}

	targetState := ""
	if !data.DesiredState.IsNull() && !data.DesiredState.IsUnknown() {
		targetState = data.DesiredState.ValueString()
	} else if needsResize {
		targetState = current.State
	}

	if targetState != "" {
		if err := r.reconcilePowerState(ctx, name, currentState, targetState); err != nil {
			resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to reconcile instance power state, got error: %s", err))
			return
		}
	}

	refreshed, err := r.client.GetInstance(ctx, name)
	if err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to read instance after update, got error: %s", err))
		return
	}

	r.updateModelFromInstance(&data, refreshed)

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
	if imported && !resp.Diagnostics.HasError() {
		// The configuration has been adopted; normal replacement rules apply from now on.
		resp.Diagnostics.Append(resp.Private.SetKey(ctx, importedPrivateKey, nil)...)
	}
}

func (r *InstanceResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data InstanceResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Delete timeout with default of 10 minutes
	deleteTimeout, diags := data.Timeouts.Delete(ctx, 10*time.Minute)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	ctx, cancel := context.WithTimeout(ctx, deleteTimeout)
	defer cancel()

	tflog.Trace(ctx, "deleting multipass instance", map[string]any{"name": data.Name.ValueString()})

	if err := r.client.DeleteInstance(ctx, data.Name.ValueString(), true); err != nil {
		if errors.Is(err, ErrInstanceNotFound) {
			tflog.Trace(ctx, "multipass instance already deleted", map[string]any{"name": data.Name.ValueString()})
			return
		}
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to delete instance, got error: %s", err))
		return
	}

	tflog.Trace(ctx, "deleted multipass instance")
}

func (r *InstanceResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID == "" {
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			"Import ID must be a non-empty Multipass instance name.",
		)
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), req.ID)...)
	resp.Diagnostics.Append(resp.Private.SetKey(ctx, importedPrivateKey, []byte("true"))...)
}

// instanceSetting is a "local.<name>.<key>" value to apply with multipass set.
type instanceSetting struct {
	key   string
	value string
}

// settingMatches reports whether Multipass already has the wanted value. Any failure
// counts as a mismatch, so the caller falls back to applying the value.
func (r *InstanceResource) settingMatches(ctx context.Context, name, key, want string) bool {
	got, err := r.client.GetInstanceConfig(ctx, name, key)
	if err != nil {
		tflog.Debug(ctx, "unable to read instance setting", map[string]any{"name": name, "key": key, "error": err.Error()})
		return false
	}
	if key == "cpus" {
		return got == want
	}
	// Multipass prints sizes like "5.0GiB".
	gotBytes, err := parseSizeToBytes(strings.TrimSuffix(got, "iB"))
	if err != nil {
		return false
	}
	wantBytes, err := parseSizeToBytes(want)
	return err == nil && gotBytes.Cmp(wantBytes) == 0
}

// existingMountsForPlan returns the mounts already on an imported instance whose targets
// are also in the plan. Multipass refuses to mount over them, so they must be reconciled.
func existingMountsForPlan(ctx context.Context, instance *common.MultipassInstance, plan types.Set) (types.Set, diag.Diagnostics) {
	planMounts, diags := decodeMounts(ctx, plan)
	if diags.HasError() {
		return plan, diags
	}
	existing := []MountModel{}
	for _, m := range planMounts {
		if info, ok := instance.Mounts[m.Target.ValueString()]; ok {
			existing = append(existing, MountModel{
				Source: types.StringValue(info.SourcePath),
				Target: m.Target,
				UIDMap: types.ListNull(types.StringType),
				GIDMap: types.ListNull(types.StringType),
			})
		}
	}
	set, setDiags := types.SetValueFrom(ctx, plan.ElementType(ctx), existing)
	diags.Append(setDiags...)
	return set, diags
}

// updateModelFromInstance updates computed resource fields from a Multipass instance
// without overwriting user-configured launch attributes.
func (r *InstanceResource) updateModelFromInstance(data *InstanceResourceModel, instance *common.MultipassInstance) {
	if instance.Name != "" {
		data.Id = types.StringValue(instance.Name)
	}
	data.State = types.StringValue(instance.State)
	data.Release = types.StringValue(instance.Release)
	data.ImageHash = types.StringValue(instance.ImageHash)

	ipv4Values := make([]attr.Value, len(instance.IPv4))
	for i, ip := range instance.IPv4 {
		ipv4Values[i] = types.StringValue(ip)
	}
	data.IPv4 = types.ListValueMust(types.StringType, ipv4Values)
}

func decodeMounts(ctx context.Context, set types.Set) ([]MountModel, diag.Diagnostics) {
	if set.IsNull() || set.IsUnknown() {
		return nil, nil
	}
	var mounts []MountModel
	diags := set.ElementsAs(ctx, &mounts, false)
	return mounts, diags
}

func decodeStringList(ctx context.Context, list types.List) ([]string, diag.Diagnostics) {
	if list.IsNull() || list.IsUnknown() {
		return nil, nil
	}
	var out []string
	diags := list.ElementsAs(ctx, &out, false)
	return out, diags
}

func validateIDMapList(ctx context.Context, list types.List, attrName string) diag.Diagnostics {
	var diags diag.Diagnostics
	if list.IsNull() || list.IsUnknown() {
		return diags
	}
	vals, elemDiags := decodeStringList(ctx, list)
	diags.Append(elemDiags...)
	if diags.HasError() {
		return diags
	}
	for _, entry := range vals {
		if !idMapRegexp.MatchString(entry) {
			diags.AddAttributeError(
				path.Root("mounts"),
				fmt.Sprintf("Invalid %s Entry", attrName),
				fmt.Sprintf("%s entry %q must be in '<host>:<instance>' numeric format (e.g. '1000:1000').", attrName, entry),
			)
		}
	}
	return diags
}

func mountModelsEqual(ctx context.Context, a, b MountModel) bool {
	if !a.Source.Equal(b.Source) || !a.Target.Equal(b.Target) || !a.Type.Equal(b.Type) {
		return false
	}
	aUID, _ := decodeStringList(ctx, a.UIDMap)
	bUID, _ := decodeStringList(ctx, b.UIDMap)
	if !slices.Equal(aUID, bUID) {
		return false
	}
	aGID, _ := decodeStringList(ctx, a.GIDMap)
	bGID, _ := decodeStringList(ctx, b.GIDMap)
	return slices.Equal(aGID, bGID)
}

func (r *InstanceResource) reconcilePowerState(ctx context.Context, name, currentState, targetState string) error {
	if currentState == targetState {
		return nil
	}

	switch targetState {
	case "Running":
		return r.client.StartInstance(ctx, name)
	case "Stopped":
		if currentState == "Suspended" {
			// Multipass refuses to stop a suspended instance without --force, which would
			// discard the saved memory. Resume it first so the guest shuts down cleanly.
			if err := r.client.StartInstance(ctx, name); err != nil {
				return err
			}
		}
		return r.client.StopInstance(ctx, name)
	case "Suspended":
		if currentState == "Stopped" {
			if err := r.client.StartInstance(ctx, name); err != nil {
				return err
			}
		}
		return r.client.SuspendInstance(ctx, name)
	default:
		return fmt.Errorf("unsupported target state %q", targetState)
	}
}

func (r *InstanceResource) reconcileMounts(ctx context.Context, instanceName string, stateSet, planSet types.Set) diag.Diagnostics {
	var diags diag.Diagnostics

	stateMounts, sDiags := decodeMounts(ctx, stateSet)
	diags.Append(sDiags...)
	planMounts, pDiags := decodeMounts(ctx, planSet)
	diags.Append(pDiags...)
	if diags.HasError() {
		return diags
	}

	stateByTarget := make(map[string]MountModel, len(stateMounts))
	for _, m := range stateMounts {
		stateByTarget[m.Target.ValueString()] = m
	}
	planByTarget := make(map[string]MountModel, len(planMounts))
	for _, m := range planMounts {
		planByTarget[m.Target.ValueString()] = m
	}

	var toUnmount []string
	for target, sm := range stateByTarget {
		pm, exists := planByTarget[target]
		if !exists || !mountModelsEqual(ctx, sm, pm) {
			toUnmount = append(toUnmount, target)
		}
	}
	sort.Strings(toUnmount)

	for _, target := range toUnmount {
		if err := r.client.UnmountInstance(ctx, instanceName, target); err != nil {
			diags.AddError("Client Error", fmt.Sprintf("Unable to unmount %s:%s, got error: %s", instanceName, target, err))
			return diags
		}
	}

	var toMount []string
	for target, pm := range planByTarget {
		sm, exists := stateByTarget[target]
		if !exists || !mountModelsEqual(ctx, sm, pm) {
			toMount = append(toMount, target)
		}
	}
	sort.Strings(toMount)

	for _, target := range toMount {
		pm := planByTarget[target]
		uidMaps, uDiags := decodeStringList(ctx, pm.UIDMap)
		diags.Append(uDiags...)
		gidMaps, gDiags := decodeStringList(ctx, pm.GIDMap)
		diags.Append(gDiags...)
		if diags.HasError() {
			return diags
		}

		opts := common.MountOptions{
			Source:  pm.Source.ValueString(),
			Target:  pm.Target.ValueString(),
			Type:    pm.Type.ValueString(),
			UIDMaps: uidMaps,
			GIDMaps: gidMaps,
		}
		if err := r.client.MountInstance(ctx, instanceName, opts); err != nil {
			diags.AddError("Client Error", fmt.Sprintf("Unable to mount %s at %s:%s, got error: %s", opts.Source, instanceName, opts.Target, err))
			return diags
		}
	}

	return diags
}
