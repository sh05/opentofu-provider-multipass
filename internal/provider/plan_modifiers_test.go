package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func nonNullStateAndPlan(t *testing.T) (tfsdk.State, tfsdk.Plan) {
	t.Helper()
	objType := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"v": tftypes.String}}
	raw := tftypes.NewValue(objType, map[string]tftypes.Value{"v": tftypes.NewValue(tftypes.String, "x")})
	return tfsdk.State{Raw: raw}, tfsdk.Plan{Raw: raw}
}

func TestRequiresReplaceIfRemoved(t *testing.T) {
	m := requiresReplaceIfRemoved{}
	ctx := context.Background()
	state, plan := nonNullStateAndPlan(t)

	tests := []struct {
		name        string
		stateVal    types.String
		planVal     types.String
		wantReplace bool
	}{
		{name: "value changed", stateVal: types.StringValue("2"), planVal: types.StringValue("4"), wantReplace: false},
		{name: "unset to set", stateVal: types.StringNull(), planVal: types.StringValue("2"), wantReplace: false},
		{name: "removed resets to default", stateVal: types.StringValue("2"), planVal: types.StringNull(), wantReplace: true},
		{name: "both null", stateVal: types.StringNull(), planVal: types.StringNull(), wantReplace: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var resp planmodifier.StringResponse
			m.PlanModifyString(ctx, planmodifier.StringRequest{
				State:      state,
				Plan:       plan,
				StateValue: tc.stateVal,
				PlanValue:  tc.planVal,
			}, &resp)
			if resp.RequiresReplace != tc.wantReplace {
				t.Fatalf("got RequiresReplace=%v, want %v", resp.RequiresReplace, tc.wantReplace)
			}
		})
	}
}

func TestDiskRequiresReplaceOnShrink(t *testing.T) {
	m := diskRequiresReplaceOnShrink{}
	ctx := context.Background()
	state, plan := nonNullStateAndPlan(t)

	tests := []struct {
		name        string
		stateVal    types.String
		planVal     types.String
		wantReplace bool
	}{
		{name: "expand 10G to 20G", stateVal: types.StringValue("10G"), planVal: types.StringValue("20G"), wantReplace: false},
		{name: "equivalent 10G to 10240M", stateVal: types.StringValue("10G"), planVal: types.StringValue("10240M"), wantReplace: false},
		{name: "shrink 20G to 10G", stateVal: types.StringValue("20G"), planVal: types.StringValue("10G"), wantReplace: true},
		{name: "null to 10G replaces safely", stateVal: types.StringNull(), planVal: types.StringValue("10G"), wantReplace: true},
		{name: "10G to null replaces safely", stateVal: types.StringValue("10G"), planVal: types.StringNull(), wantReplace: true},
		{name: "unchanged", stateVal: types.StringValue("10G"), planVal: types.StringValue("10G"), wantReplace: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var resp planmodifier.StringResponse
			m.PlanModifyString(ctx, planmodifier.StringRequest{
				State:      state,
				Plan:       plan,
				StateValue: tc.stateVal,
				PlanValue:  tc.planVal,
			}, &resp)
			if resp.RequiresReplace != tc.wantReplace {
				t.Fatalf("got RequiresReplace=%v, want %v", resp.RequiresReplace, tc.wantReplace)
			}
		})
	}
}
