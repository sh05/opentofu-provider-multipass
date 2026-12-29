package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

var _ datasource.DataSource = &NetworksDataSource{}

func NewNetworksDataSource() datasource.DataSource {
	return &NetworksDataSource{}
}

// NetworksDataSource queries host network devices available to Multipass.
type NetworksDataSource struct {
	client *MultipassClient
}

// NetworksDataSourceModel describes the multipass_networks data source model.
type NetworksDataSourceModel struct {
	Id       types.String   `tfsdk:"id"`
	Networks []NetworkEntry `tfsdk:"networks"`
}

// NetworkEntry represents a single host network device.
type NetworkEntry struct {
	Name        types.String `tfsdk:"name"`
	Type        types.String `tfsdk:"type"`
	Description types.String `tfsdk:"description"`
}

func (d *NetworksDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_networks"
}

func (d *NetworksDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists host network devices available for Multipass instances (`multipass networks`).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Data source identifier",
				Computed:            true,
			},
			"networks": schema.ListNestedAttribute{
				MarkdownDescription: "Available host network devices.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							MarkdownDescription: "Network interface name.",
							Computed:            true,
						},
						"type": schema.StringAttribute{
							MarkdownDescription: "Network interface type (e.g. 'ethernet', 'wifi', 'bridge').",
							Computed:            true,
						},
						"description": schema.StringAttribute{
							MarkdownDescription: "Human-readable description of the network interface.",
							Computed:            true,
						},
					},
				},
			},
		},
	}
}

func (d *NetworksDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	client, ok := req.ProviderData.(*MultipassClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Data Source Configure Type",
			fmt.Sprintf("Expected *MultipassClient, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}

	d.client = client
}

func (d *NetworksDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	tflog.Trace(ctx, "listing multipass host networks")

	networks, err := d.client.ListNetworks(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to list networks, got error: %s", err))
		return
	}

	entries := make([]NetworkEntry, len(networks))
	for i, n := range networks {
		entries[i] = NetworkEntry{
			Name:        types.StringValue(n.Name),
			Type:        types.StringValue(n.Type),
			Description: types.StringValue(n.Description),
		}
	}

	data := NetworksDataSourceModel{
		Id:       types.StringValue("networks"),
		Networks: entries,
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
