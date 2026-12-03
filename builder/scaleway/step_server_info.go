package scaleway

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/packer-plugin-sdk/multistep"
	packersdk "github.com/hashicorp/packer-plugin-sdk/packer"
	"github.com/scaleway/scaleway-sdk-go/api/instance/v1"
	"github.com/scaleway/scaleway-sdk-go/api/ipam/v1"
	"github.com/scaleway/scaleway-sdk-go/scw"
)

type stepServerInfo struct{}

func (s *stepServerInfo) Run(ctx context.Context, state multistep.StateBag) multistep.StepAction {
	instanceAPI := instance.NewAPI(state.Get("client").(*scw.Client))
	c := state.Get("config").(*Config)
	ui := state.Get("ui").(packersdk.Ui)
	serverID := state.Get("server_id").(string)

	ui.Say("Waiting for server to become active...")

	instanceResp, err := instanceAPI.WaitForServer(&instance.WaitForServerRequest{
		ServerID:      serverID,
		Zone:          scw.Zone(c.Zone),
		RetryInterval: waitRetryInterval(state),
	}, scw.WithContext(ctx))
	if err != nil {
		return putErrorAndHalt(state, ui, fmt.Errorf("error waiting for server to become booted: %w", err))
	}

	if instanceResp.State != instance.ServerStateRunning {
		return putErrorAndHalt(state, ui, fmt.Errorf("server is in state %s", instanceResp.State.String()))
	}

	if instanceResp.PublicIP == nil && !c.UsePrivateIP {
		return putErrorAndHalt(state, ui, errors.New("server does not have a public IP"))
	}

	if c.UsePrivateIP {
		privateIP, err := getPrivateIP(ctx, state.Get("client").(*scw.Client), c, instanceResp)
		if err != nil {
			return putErrorAndHalt(state, ui, err)
		}

		ui.Say("Using private IP " + privateIP)
		state.Put("server_ip", privateIP)
	} else {
		state.Put("server_ip", instanceResp.PublicIP.Address.String())
	}

	state.Put("server", instanceResp)

	volumes := []*instance.VolumeServer(nil)
	for _, volume := range instanceResp.Volumes {
		volumes = append(volumes, volume)
	}

	state.Put("volumes", volumes)

	return multistep.ActionContinue
}

// getPrivateIP returns the server's IP on the first configured private network
func getPrivateIP(ctx context.Context, client *scw.Client, c *Config, server *instance.Server) (string, error) {
	pnID := c.PrivateNetworkIDs[0]

	var nic *instance.PrivateNIC

	for _, n := range server.PrivateNics {
		if n.PrivateNetworkID == pnID {
			nic = n

			break
		}
	}

	if nic == nil {
		return "", fmt.Errorf("no private NIC found for private network %s", pnID)
	}

	if len(nic.IpamIPIDs) == 0 {
		return "", fmt.Errorf("private NIC %s has no IP", nic.ID)
	}

	region, err := scw.Zone(c.Zone).Region()
	if err != nil {
		return "", fmt.Errorf("getting region from zone %s: %w", c.Zone, err)
	}

	resp, err := ipam.NewAPI(client).ListIPs(&ipam.ListIPsRequest{
		Region: region,
		IPIDs:  nic.IpamIPIDs,
	}, scw.WithContext(ctx), scw.WithAllPages())
	if err != nil {
		return "", fmt.Errorf("error listing IPs of private NIC %s: %w", nic.ID, err)
	}

	// Prefer IPv4, falling back to IPv6
	var ipv6 string

	for _, ip := range resp.IPs {
		if !ip.IsIPv6 {
			return ip.Address.IP.String(), nil
		}

		if ipv6 == "" {
			ipv6 = ip.Address.IP.String()
		}
	}

	if ipv6 == "" {
		return "", fmt.Errorf("no IP found for private NIC %s", nic.ID)
	}

	return ipv6, nil
}

func (s *stepServerInfo) Cleanup(_ multistep.StateBag) {
	// no cleanup
}
