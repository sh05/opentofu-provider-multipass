package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
)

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

func (m diskRequiresReplaceOnShrink) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	if req.PlanValue.IsUnknown() || req.StateValue.IsUnknown() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	if req.StateValue.IsNull() || req.PlanValue.IsNull() {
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
