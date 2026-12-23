//go:generate go tool packer-sdc struct-markdown
//go:generate go tool packer-sdc mapstructure-to-hcl2 -type Config,ConfigBlockVolume

package scaleway

import (
	"errors"
	"log"
	"os"
	"strings"
	"time"

	"github.com/hashicorp/packer-plugin-sdk/common"
	"github.com/hashicorp/packer-plugin-sdk/communicator"
	packersdk "github.com/hashicorp/packer-plugin-sdk/packer"
	"github.com/hashicorp/packer-plugin-sdk/template/config"
	"github.com/hashicorp/packer-plugin-sdk/template/interpolate"
	"github.com/hashicorp/packer-plugin-sdk/useragent"
	"github.com/hashicorp/packer-plugin-sdk/uuid"
	"github.com/mitchellh/mapstructure"
	"github.com/scaleway/packer-plugin-scaleway/version"
	"github.com/scaleway/scaleway-sdk-go/api/instance/v1"
	"github.com/scaleway/scaleway-sdk-go/scw"
)

const (
	defaultInstanceSnapshotWaitTimeout     = 1 * time.Hour
	defaultInstanceImageWaitTimeout        = 1 * time.Hour
	defaultInstanceServerWaitTimeout       = 10 * time.Minute
	defaultUserDataWaitTimeout             = 0 * time.Second
	defaultCleanupMachineRelatedDataStatus = "false"
)

type ConfigBlockVolume struct {
	// The name of the created volume. Default packer-UUID
	Name string `mapstructure:"name"`
	// ID of the snapshot to create the volume from
	SnapshotID string `mapstructure:"snapshot_id"`
	// Size of the newly created volume
	SizeInGB uint64 `mapstructure:"size_in_gb"`
	// IOPS is the number of requested iops for the server's volume. This will not impact created snapshot.
	IOPS *uint32 `mapstructure:"iops"`
	// The name of the resulting snapshot that will appear in your account. Default packer-TIMESTAMP
	SnapshotName string `mapstructure:"snapshot_name" required:"false"`
}

type Config struct {
	common.PackerConfig `mapstructure:",squash"`
	Comm                communicator.Config `mapstructure:",squash"`
	// The AccessKey corresponding to the secret key.
	// Will be fetched first from the [scaleway configuration file](https://github.com/scaleway/scaleway-sdk-go/blob/master/scw/README.md).
	// It can also be specified via the environment variable SCW_ACCESS_KEY.
	AccessKey string `mapstructure:"access_key" required:"true"`
	// The SecretKey to authenticate against the Scaleway API.
	// Will be fetched first from the [scaleway configuration file](https://github.com/scaleway/scaleway-sdk-go/blob/master/scw/README.md).
	// It can also be specified via the environment variable SCW_SECRET_KEY.
	SecretKey string `mapstructure:"secret_key" required:"true"`
	// The Project ID in which the instances, volumes and snapshots will be created.
	// Will be fetched first from the [scaleway configuration file](https://github.com/scaleway/scaleway-sdk-go/blob/master/scw/README.md).
	// It can also be specified via the environment variable SCW_DEFAULT_PROJECT_ID.
	ProjectID string `mapstructure:"project_id" required:"true"`
	// The Zone in which the instances, volumes and snapshots will be created.
	// Will be fetched first from the [scaleway configuration file](https://github.com/scaleway/scaleway-sdk-go/blob/master/scw/README.md).
	// It can also be specified via the environment variable SCW_DEFAULT_ZONE
	Zone string `mapstructure:"zone" required:"true"`
	// The Scaleway API URL to use
	// Will be fetched first from the [scaleway configuration file](https://github.com/scaleway/scaleway-sdk-go/blob/master/scw/README.md).
	// It can also be specified via the environment variable SCW_API_URL
	APIURL string `mapstructure:"api_url"`

	// The UUID of the base image to use. This is the image
	// that will be used to launch a new server and provision it. See
	// the images list
	// get the complete list of the accepted image UUID.
	// The marketplace image label (eg `ubuntu_focal`) also works.
	Image string `mapstructure:"image" required:"true"`
	// The name of the server commercial type:
	// DEV1-S, DEV1-M, DEV1-L, DEV1-XL,
	// PLAY2-PICO, PLAY2-NANO, PLAY2-MICRO,
	// PRO2-XXS, PRO2-XS, PRO2-S, PRO2-M, PRO2-L,
	// GP1-XS, GP1-S, GP1-M, GP1-L, GP1-XL,
	// GPU-3070-S, RENDER-S, STARDUST1-S,
	CommercialType string `mapstructure:"commercial_type" required:"true"`
	// The name of the resulting image that will appear in
	// your account. Default packer-TIMESTAMP
	ImageName string `mapstructure:"image_name" required:"false"`
	// The name assigned to the server. Default
	// packer-UUID
	ServerName string `mapstructure:"server_name" required:"false"`
	// The id of an existing bootscript to use when
	// booting the server.
	Bootscript string `mapstructure:"bootscript" required:"false"`
	// The type of boot, can be either local or
	// bootscript, Default bootscript
	BootType string `mapstructure:"boottype" required:"false"`

	// RemoveVolume remove the temporary volumes created before running the server
	RemoveVolume bool `mapstructure:"remove_volume"`
	// KeepServer prevents the termination of the temporary server after the build. Used for testing purposes.
	KeepServer bool `mapstructure:"keep_server"`

	// RootVolumeType lets you configure the root volume
	// See the [RootVolume](#root-volume-configuration) documentation for fields.
	RootVolume ConfigRootVolume `mapstructure:"root_volume" required:"false"`

	// BlockVolumes define block volumes attached to the server alongside the default volume
	// See the [BlockVolumes](#block-volumes-configuration) documentation for fields.
	BlockVolumes []ConfigBlockVolume `mapstructure:"block_volume"`

	// This value allows the user to remove information
	// that is particular to the instance used to build the image
	CleanupMachineRelatedData string `mapstructure:"cleanup_machine_related_data" required:"false"`

	// The time to wait for snapshot creation. Defaults to "1h"
	SnapshotCreationTimeout time.Duration `mapstructure:"snapshot_creation_timeout" required:"false"`
	// The time to wait for image creation. Defaults to "1h"
	ImageCreationTimeout time.Duration `mapstructure:"image_creation_timeout" required:"false"`
	// The time to wait for server creation. Defaults to "10m"
	ServerCreationTimeout time.Duration `mapstructure:"server_creation_timeout" required:"false"`
	// The time to wait for server shutdown. Defaults to "10m"
	ServerShutdownTimeout time.Duration `mapstructure:"server_shutdown_timeout" required:"false"`

	// User data to apply when launching the instance
	UserData map[string]string `mapstructure:"user_data" required:"false"`
	// A custom timeout for user data to assure its completion. Defaults to "0s"
	UserDataTimeout time.Duration `mapstructure:"user_data_timeout" required:"false"`

	// A list of tags to apply on the created image, volumes, and snapshots
	Tags []string `mapstructure:"tags" required:"false"`
	// A list of tags to apply on the temporary server
	ServerTags []string `mapstructure:"server_tags" required:"false"`

	// A list of private network IDs to attach to the instance during the build
	PrivateNetworkIDs []string `mapstructure:"private_network_ids" required:"false"`

	// Create the server without a public IP. Implies `use_private_ip`, so the
	// machine running Packer must be able to reach the first private network
	DisablePublicIP bool `mapstructure:"disable_public_ip" required:"false"`

	// Connect the communicator to the server's IP on the first
	// private network of `private_network_ids` instead of its public IP
	// IPv4 is preferred over IPv6
	UsePrivateIP bool `mapstructure:"use_private_ip" required:"false"`

	// The ID of the security group to attach to the temporary server.
	// Defaults to the project's default security group
	SecurityGroupID string `mapstructure:"security_group_id" required:"false"`

	// The ID of the SSH Key used to encrypt the admin password on Windows instances
	AdminPasswordEncryptionSSHKeyID string `mapstructure:"admin_password_encryption_ssh_key_id" required:"false"`

	UserAgent string `mapstructure-to-hcl2:",skip"`
	ctx       interpolate.Context

	// Deprecated configs

	// The token to use to authenticate with your account. It can also be specified via environment variable
	// SCALEWAY_API_TOKEN. You can see and generate tokens in the "Credentials" section of the control panel.

	// Deprecated: use SecretKey instead
	Token string `mapstructure:"api_token" required:"false"`

	// The organization id to use to identify your organization. It can also be specified via environment variable
	// SCALEWAY_ORGANIZATION. Your organization id is available in the "Account" section of the control panel.
	// Previously named: api_access_key with environment variable: SCALEWAY_API_ACCESS_KEY

	// Deprecated: use ProjectID instead
	Organization string `mapstructure:"organization_id" required:"false"`

	// The name of the region to launch the server in (par1 or ams1). Consequently, this is the region where the
	// snapshot will be available.

	// Deprecated: use Zone instead
	Region string `mapstructure:"region" required:"false"`
}

func (c *Config) Prepare(raws ...any) ([]string, error) { //nolint:gocyclo
	var md mapstructure.Metadata

	err := config.Decode(c, &config.DecodeOpts{
		Metadata:           &md,
		PluginType:         BuilderID,
		Interpolate:        true,
		InterpolateContext: &c.ctx,
		InterpolateFilter: &interpolate.RenderFilter{
			Exclude: []string{
				"run_command",
			},
		},
	}, raws...)
	if err != nil {
		return nil, err
	}

	var warnings []string

	c.UserAgent = useragent.String(version.PluginVersion.FormattedVersion())

	configFile, err := scw.LoadConfig()
	// If the config file do not exist, don't return an error as we may find config in ENV or flags.
	var configFileNotFoundError *scw.ConfigFileNotFoundError
	if errors.As(err, &configFileNotFoundError) {
		configFile = &scw.Config{}
	} else if err != nil {
		return nil, err
	}

	activeProfile, err := configFile.GetActiveProfile()
	if err != nil {
		return nil, err
	}

	envProfile := scw.LoadEnvProfile()
	profile := scw.MergeProfiles(activeProfile, envProfile)

	// Deprecated variables
	if c.Organization == "" {
		if os.Getenv("SCALEWAY_ORGANIZATION") != "" {
			c.Organization = os.Getenv("SCALEWAY_ORGANIZATION")
		} else {
			log.Printf("Deprecation warning: Use SCALEWAY_ORGANIZATION environment variable and organization_id argument instead of api_access_key argument and SCALEWAY_API_ACCESS_KEY environment variable.")

			c.Organization = os.Getenv("SCALEWAY_API_ACCESS_KEY")
		}
	}

	if c.Organization != "" && c.ProjectID == "" && profile.DefaultProjectID == nil {
		warnings = append(warnings, "organization_id is deprecated in favor of project_id")
		c.ProjectID = c.Organization
	}

	if c.Token == "" {
		c.Token = os.Getenv("SCALEWAY_API_TOKEN")
	}

	if c.Token != "" {
		warnings = append(warnings, "token is deprecated in favor of secret_key")
		c.SecretKey = c.Token
	}

	if c.Region != "" {
		warnings = append(warnings, "region is deprecated in favor of zone")
		c.Zone = c.Region
	}

	if c.AccessKey == "" {
		if profile.AccessKey != nil {
			c.AccessKey = *profile.AccessKey
		}
	}

	if c.SecretKey == "" {
		if profile.SecretKey != nil {
			c.SecretKey = *profile.SecretKey
		}
	}

	if c.ProjectID == "" {
		if profile.DefaultProjectID != nil {
			c.ProjectID = *profile.DefaultProjectID
		}
	}

	if c.Zone == "" {
		if profile.DefaultZone != nil {
			c.Zone = *profile.DefaultZone
		}
	}

	if c.APIURL == "" {
		if profile.APIURL != nil {
			c.APIURL = *profile.APIURL
		}
	}

	if c.ImageName == "" {
		def, err := interpolate.Render("packer-{{timestamp}}", nil)
		if err != nil {
			panic(err)
		}

		c.ImageName = def
	}

	if c.ServerName == "" {
		// Default to packer-[time-ordered-uuid]
		c.ServerName = "packer-" + uuid.TimeOrderedUUID()
	}

	if c.BootType == "" {
		c.BootType = instance.BootTypeLocal.String()
	}

	var errs *packersdk.MultiError
	if es := c.Comm.Prepare(&c.ctx); len(es) > 0 {
		errs = packersdk.MultiErrorAppend(errs, es...)
	}

	if c.ProjectID == "" {
		errs = packersdk.MultiErrorAppend(
			errs, errors.New("scaleway Project ID must be specified"))
	}

	if c.SecretKey == "" {
		errs = packersdk.MultiErrorAppend(
			errs, errors.New("scaleway Secret Key must be specified"))
	}

	if c.AccessKey == "" {
		warnings = append(warnings, "access_key will be required in future versions")
		c.AccessKey = "SCWXXXXXXXXXXXXXXXXX"
	}

	if c.Zone == "" {
		errs = packersdk.MultiErrorAppend(
			errs, errors.New("zone is required"))
	}

	if c.CommercialType == "" {
		errs = packersdk.MultiErrorAppend(
			errs, errors.New("commercial type is required"))
	}

	if c.Image == "" {
		errs = packersdk.MultiErrorAppend(
			errs, errors.New("image is required"))
	}

	if c.ServerShutdownTimeout == 0 {
		c.ServerShutdownTimeout = defaultInstanceServerWaitTimeout
	}

	if c.ServerCreationTimeout == 0 {
		c.ServerCreationTimeout = defaultInstanceServerWaitTimeout
	}

	if c.SnapshotCreationTimeout == 0 {
		c.SnapshotCreationTimeout = defaultInstanceSnapshotWaitTimeout
	}

	if c.ImageCreationTimeout == 0 {
		c.ImageCreationTimeout = defaultInstanceImageWaitTimeout
	}

	if c.UserDataTimeout == 0 {
		c.UserDataTimeout = defaultUserDataWaitTimeout
	}

	if c.CleanupMachineRelatedData == "" {
		c.CleanupMachineRelatedData = defaultCleanupMachineRelatedDataStatus
	}

	c.RootVolume.Prepare()

	if len(c.BlockVolumes) > 0 {
		blockErrors := prepareBlockVolumes(c.BlockVolumes)
		if blockErrors != nil {
			errs = packersdk.MultiErrorAppend(errs, blockErrors.Errors...)
		}
	}

	for _, id := range c.PrivateNetworkIDs {
		if strings.TrimSpace(id) == "" {
			errs = packersdk.MultiErrorAppend(
				errs, errors.New("private_network_ids must not contain empty values"))

			break
		}
	}

	if c.DisablePublicIP {
		c.UsePrivateIP = true
	}

	if c.UsePrivateIP && len(c.PrivateNetworkIDs) == 0 {
		errs = packersdk.MultiErrorAppend(errs, errors.New("at least one private network must be defined when using use_private_ip or disable_public_ip"))
	}

	if errs != nil && len(errs.Errors) > 0 {
		return warnings, errs
	}

	packersdk.LogSecretFilter.Set(c.Token)
	packersdk.LogSecretFilter.Set(c.SecretKey)

	return warnings, nil
}
