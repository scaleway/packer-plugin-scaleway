package scaleway

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/hashicorp/packer-plugin-sdk/multistep"
	packersdk "github.com/hashicorp/packer-plugin-sdk/packer"
	block "github.com/scaleway/scaleway-sdk-go/api/block/v1alpha1"
	"github.com/scaleway/scaleway-sdk-go/api/instance/v1"
	"github.com/scaleway/scaleway-sdk-go/scw"
)

type stepCreateServer struct {
	serverID string
}

func (s *stepCreateServer) Run(ctx context.Context, state multistep.StateBag) multistep.StepAction {
	instanceAPI := instance.NewAPI(state.Get("client").(*scw.Client))
	ui := state.Get("ui").(packersdk.Ui)
	c := state.Get("config").(*Config)

	// Add specific server_tags if provided, else apply the tags
	tags := c.ServerTags
	if len(tags) == 0 {
		tags = c.Tags
	}

	ui.Say("Creating server...")

	if c.Comm.SSHPublicKey != nil {
		tags = append(tags, "AUTHORIZED_KEY="+strings.ReplaceAll(strings.TrimSpace(string(c.Comm.SSHPublicKey)), " ", "_"))
	}

	bootType := instance.BootType(c.BootType)

	createServerReq := &instance.CreateServerRequest{
		BootType:          &bootType,
		CommercialType:    c.CommercialType,
		Name:              c.ServerName,
		Image:             new(c.Image),
		Tags:              tags,
		Zone:              scw.Zone(c.Zone),
		DynamicIPRequired: scw.BoolPtr(!c.DisablePublicIP),
	}

	if c.RootVolume.IsConfigured() {
		if createServerReq.Volumes == nil {
			createServerReq.Volumes = make(map[string]*instance.VolumeServerTemplate)
		}

		createServerReq.Volumes["0"] = c.RootVolume.VolumeServerTemplate()
	}

	if len(c.BlockVolumes) > 0 {
		if createServerReq.Volumes == nil {
			createServerReq.Volumes = make(map[string]*instance.VolumeServerTemplate)
		}

		createdVolumes := state.Get(StateKeyCreatedVolumes).([]*instance.VolumeServerTemplate)
		for i, blockVolume := range createdVolumes {
			volumeIndex := strconv.FormatInt(int64(i+1), 10)
			createServerReq.Volumes[volumeIndex] = blockVolume
		}
	}

	if c.AdminPasswordEncryptionSSHKeyID != "" {
		createServerReq.AdminPasswordEncryptionSSHKeyID = &c.AdminPasswordEncryptionSSHKeyID
	}

	if c.SecurityGroupID != "" {
		createServerReq.SecurityGroup = &c.SecurityGroupID
	}

	createServerResp, err := createServer(instanceAPI, createServerReq, scw.WithContext(ctx))
	if err != nil {
		return putErrorAndHalt(state, ui, fmt.Errorf("error creating server: %w", formatInstanceError(err)))
	}

	err = c.RootVolume.PostServerCreationSetup(ctx, instanceAPI, block.NewAPI(state.Get("client").(*scw.Client)), createServerResp.Server, c.ServerCreationTimeout, waitRetryInterval(state))
	if err != nil {
		return putErrorAndHalt(state, ui, fmt.Errorf("error during post server creation setup server: %w", err))
	}

	if len(c.UserData) > 0 {
		m := map[string]io.Reader{}
		for k, v := range c.UserData {
			m[k] = bytes.NewBufferString(v)
		}

		createUserDataReq := &instance.SetAllServerUserDataRequest{
			Zone:     scw.Zone(c.Zone),
			ServerID: createServerResp.Server.ID,
			UserData: m,
		}

		err = instanceAPI.SetAllServerUserData(createUserDataReq, scw.WithContext(ctx))
		if err != nil {
			return putErrorAndHalt(state, ui, fmt.Errorf("error creating server: %w", err))
		}
	}

	_, err = instanceAPI.ServerAction(&instance.ServerActionRequest{
		Action:   instance.ServerActionPoweron,
		ServerID: createServerResp.Server.ID,
	}, scw.WithContext(ctx))
	if err != nil {
		return putErrorAndHalt(state, ui, fmt.Errorf("error starting server: %w", err))
	}

	waitServerRequest := &instance.WaitForServerRequest{
		ServerID: createServerResp.Server.ID,
		Zone:     scw.Zone(c.Zone),
		Timeout:  &c.ServerCreationTimeout,
	}

	server, err := instanceAPI.WaitForServer(waitServerRequest)
	if err != nil {
		return putErrorAndHalt(state, ui, fmt.Errorf("server is not available: %w", err))
	}

	if server.State != instance.ServerStateRunning {
		return putErrorAndHalt(state, ui, errors.New("server is in error state"))
	}

	s.serverID = createServerResp.Server.ID

	state.Put("server_id", createServerResp.Server.ID)
	// instance_id is the generic term used so that users can have access to the
	// instance id inside the provisioners, used in step_provision.
	state.Put("instance_id", s.serverID)

	return multistep.ActionContinue
}

func (s *stepCreateServer) Cleanup(state multistep.StateBag) {
	if s.serverID == "" || state.Get("config").(*Config).KeepServer {
		return
	}

	instanceAPI := instance.NewAPI(state.Get("client").(*scw.Client))
	ui := state.Get("ui").(packersdk.Ui)

	ui.Say("Destroying server...")

	deleteErr := instanceAPI.DeleteServer(&instance.DeleteServerRequest{
		ServerID: s.serverID,
	})
	if deleteErr != nil {
		_, err := instanceAPI.ServerAction(&instance.ServerActionRequest{
			Action:   instance.ServerActionTerminate,
			ServerID: s.serverID,
		})
		if err != nil {
			ui.Error(fmt.Sprintf("Error deleting server: %s", deleteErr))
			ui.Error(fmt.Sprintf(
				"Error terminating server. Please destroy it manually: %s", err))
		}
	}
}
