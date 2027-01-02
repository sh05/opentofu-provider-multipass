package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
)

// importedPrivateKey marks, in private state, an imported instance whose configuration
// has not been applied yet.
const importedPrivateKey = "imported"

type privateStateGetter interface {
	GetKey(ctx context.Context, key string) ([]byte, diag.Diagnostics)
}

func isImported(ctx context.Context, private privateStateGetter) (bool, diag.Diagnostics) {
	value, diags := private.GetKey(ctx, importedPrivateKey)
	return len(value) > 0, diags
}

// replaceUnlessImported decides whether a launch-time attribute change replaces the VM.
// Multipass does not report these attributes, so they are null after import. Replacing
// would destroy the imported VM, so the configured value is only recorded, with a warning.
func replaceUnlessImported(ctx context.Context, private privateStateGetter, attrPath path.Path, stateIsNull bool) (bool, diag.Diagnostics) {
	if !stateIsNull {
		return true, nil
	}
	imported, diags := isImported(ctx, private)
	if diags.HasError() || !imported {
		return true, diags
	}
	diags.AddAttributeWarning(
		attrPath,
		"Imported Instance Attribute Not Verified",
		fmt.Sprintf("Multipass does not report how the imported instance was launched, so %q is recorded in state without being checked or applied. Make sure it matches the existing instance.", attrPath),
	)
	return false, diags
}

const replaceUnlessImportedDescription = "Requires replacement when changed, except when first adopting configuration for an imported instance."

func replaceStringUnlessImported() planmodifier.String {
	return stringplanmodifier.RequiresReplaceIf(func(ctx context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
		resp.RequiresReplace, resp.Diagnostics = replaceUnlessImported(ctx, req.Private, req.Path, req.StateValue.IsNull())
	}, replaceUnlessImportedDescription, replaceUnlessImportedDescription)
}

func replaceBoolUnlessImported() planmodifier.Bool {
	return boolplanmodifier.RequiresReplaceIf(func(ctx context.Context, req planmodifier.BoolRequest, resp *boolplanmodifier.RequiresReplaceIfFuncResponse) {
		resp.RequiresReplace, resp.Diagnostics = replaceUnlessImported(ctx, req.Private, req.Path, req.StateValue.IsNull())
	}, replaceUnlessImportedDescription, replaceUnlessImportedDescription)
}

func replaceListUnlessImported() planmodifier.List {
	return listplanmodifier.RequiresReplaceIf(func(ctx context.Context, req planmodifier.ListRequest, resp *listplanmodifier.RequiresReplaceIfFuncResponse) {
		resp.RequiresReplace, resp.Diagnostics = replaceUnlessImported(ctx, req.Private, req.Path, req.StateValue.IsNull())
	}, replaceUnlessImportedDescription, replaceUnlessImportedDescription)
}

// requiresReplaceIfRemoved forces replacement only when a previously configured
// attribute is removed (reset to null), allowing in-place updates otherwise.
type requiresReplaceIfRemoved struct{}

func (m requiresReplaceIfRemoved) Description(_ context.Context) string {
	return "Requires replacement only when the attribute is removed from configuration."
}

func (m requiresReplaceIfRemoved) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m requiresReplaceIfRemoved) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	if req.PlanValue.IsNull() && !req.StateValue.IsNull() {
		resp.RequiresReplace = true
	}
}

// diskRequiresReplaceOnShrink allows disk expansion in place via `multipass set`
// and forces replacement when shrinking, removing, or changing from an unset default size.
type diskRequiresReplaceOnShrink struct{}

func (m diskRequiresReplaceOnShrink) Description(_ context.Context) string {
	return "Allows in-place disk expansion; requires replacement if shrinking or removing the explicit disk size."
}

func (m diskRequiresReplaceOnShrink) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m diskRequiresReplaceOnShrink) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	if req.PlanValue.IsUnknown() || req.StateValue.IsUnknown() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	if req.StateValue.IsNull() {
		// The current size of an imported instance is unknown here. Update compares it with
		// Multipass, which rejects shrinking, so the imported disk is never destroyed.
		imported, diags := isImported(ctx, req.Private)
		resp.Diagnostics.Append(diags...)
		resp.RequiresReplace = !imported
		return
	}
	if req.PlanValue.IsNull() {
		resp.RequiresReplace = true
		return
	}

	oldBytes, err := parseSizeToBytes(req.StateValue.ValueString())
	if err != nil {
		return
	}
	newBytes, err := parseSizeToBytes(req.PlanValue.ValueString())
	if err != nil {
		return
	}
	if newBytes.Cmp(oldBytes) < 0 {
		resp.RequiresReplace = true
	}
}
