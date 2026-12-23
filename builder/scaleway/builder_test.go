package scaleway_test

import (
	"errors"
	"regexp"
	"strings"
	"testing"

	packersdk "github.com/hashicorp/packer-plugin-sdk/packer"
	"github.com/scaleway/packer-plugin-scaleway/builder/scaleway"
	"github.com/scaleway/scaleway-sdk-go/scw"
)

func testConfig() map[string]any {
	return map[string]any{
		"project_id":      testProjectID,
		"access_key":      "SCWABCXXXXXXXXXXXXXX",
		"secret_key":      testProjectID,
		"zone":            "fr-par-1",
		"commercial_type": testCommercialTypePRO2S,
		"ssh_username":    "root",
		"image":           "image-uuid",
	}
}

func TestBuilder_ImplementsBuilder(t *testing.T) {
	var raw any //nolint:staticcheck

	raw = &scaleway.Builder{}
	if _, ok := raw.(packersdk.Builder); !ok {
		t.Fatalf("Builder should be a builder")
	}
}

func TestBuilder_Prepare_BadType(t *testing.T) {
	b := &scaleway.Builder{}
	c := map[string]any{
		"api_token": []string{},
	}

	_, _, err := b.Prepare(c)
	if err == nil {
		t.Fatalf("prepare should fail")
	}
}

func TestBuilderPrepare(t *testing.T) {
	var b scaleway.Builder

	config := testConfig()

	_, warnings, err := b.Prepare(config)
	if len(warnings) > 0 {
		t.Fatalf("bad: %#v", warnings)
	}

	if err != nil {
		t.Fatal("should not have errors")
	}
}

func TestBuilderPrepare_InvalidKey(t *testing.T) {
	var b scaleway.Builder

	config := testConfig()

	config["i_should_not_be_valid"] = true

	_, warnings, err := b.Prepare(config)
	if len(warnings) > 0 {
		t.Fatalf("bad: %#v", warnings)
	}

	if err == nil {
		t.Fatal("should have error")
	}
}

func getClientDefaultZone() (*string, error) {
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

	return profile.DefaultZone, nil
}

func TestBuilderPrepare_Zone(t *testing.T) {
	var b scaleway.Builder

	config := testConfig()

	delete(config, "zone")

	_, warnings, err := b.Prepare(config)
	if len(warnings) > 0 {
		t.Fatalf("bad: %#v", warnings)
	}

	clientDefaultZone, defaultZoneErr := getClientDefaultZone()
	if defaultZoneErr == nil {
		if clientDefaultZone != nil && *clientDefaultZone != b.Config.Zone {
			t.Errorf("expected zone in config (%s) to be the same as client default zone (%s)", b.Config.Zone, *clientDefaultZone)
		}
	} else if err == nil {
		t.Fatalf("should error")
	}

	expected := "pl-waw-3"

	config["zone"] = expected
	b = scaleway.Builder{}

	_, warnings, err = b.Prepare(config)
	if len(warnings) > 0 {
		t.Fatalf("bad: %#v", warnings)
	}

	if err != nil {
		t.Fatalf("should not have error: %s", err)
	}

	if b.Config.Zone != expected {
		t.Errorf("found %s, expected %s", b.Config.Zone, expected)
	}
}

func TestBuilderPrepare_CommercialType(t *testing.T) {
	var b scaleway.Builder

	config := testConfig()

	delete(config, "commercial_type")

	_, warnings, err := b.Prepare(config)
	if len(warnings) > 0 {
		t.Fatalf("bad: %#v", warnings)
	}

	if err == nil {
		t.Fatalf("should error")
	}

	expected := testCommercialTypePRO2S

	config["commercial_type"] = expected
	b = scaleway.Builder{}

	_, warnings, err = b.Prepare(config)
	if len(warnings) > 0 {
		t.Fatalf("bad: %#v", warnings)
	}

	if err != nil {
		t.Fatalf("should not have error: %s", err)
	}

	if b.Config.CommercialType != expected {
		t.Errorf("found %s, expected %s", b.Config.CommercialType, expected)
	}
}

func TestBuilderPrepare_Image(t *testing.T) {
	var b scaleway.Builder

	config := testConfig()

	delete(config, "image")

	_, warnings, err := b.Prepare(config)
	if len(warnings) > 0 {
		t.Fatalf("bad: %#v", warnings)
	}

	if err == nil {
		t.Fatal("should error")
	}

	expected := testSnapshotUUID

	config["image"] = expected
	b = scaleway.Builder{}

	_, warnings, err = b.Prepare(config)
	if len(warnings) > 0 {
		t.Fatalf("bad: %#v", warnings)
	}

	if err != nil {
		t.Fatalf("should not have error: %s", err)
	}

	if b.Config.Image != expected {
		t.Errorf("found %s, expected %s", b.Config.Image, expected)
	}
}

func TestBuilderPrepare_ServerName(t *testing.T) {
	var b scaleway.Builder

	config := testConfig()

	_, warnings, err := b.Prepare(config)
	if len(warnings) > 0 {
		t.Fatalf("bad: %#v", warnings)
	}

	if err != nil {
		t.Fatalf("should not have error: %s", err)
	}

	if b.Config.ServerName == "" {
		t.Errorf("invalid: %s", b.Config.ServerName)
	}

	config["server_name"] = "foobar"
	b = scaleway.Builder{}

	_, warnings, err = b.Prepare(config)
	if len(warnings) > 0 {
		t.Fatalf("bad: %#v", warnings)
	}

	if err != nil {
		t.Fatalf("should not have error: %s", err)
	}

	config["server_name"] = "foobar-{{timestamp}}"
	b = scaleway.Builder{}

	_, warnings, err = b.Prepare(config)
	if len(warnings) > 0 {
		t.Fatalf("bad: %#v", warnings)
	}

	if err != nil {
		t.Fatalf("should not have error: %s", err)
	}

	config["server_name"] = "foobar-{{"
	b = scaleway.Builder{}

	_, warnings, err = b.Prepare(config)
	if len(warnings) > 0 {
		t.Fatalf("bad: %#v", warnings)
	}

	if err == nil {
		t.Fatal("should have error")
	}
}

func TestBuilderPrepare_PrivateNetworkIDs(t *testing.T) {
	var b scaleway.Builder

	config := testConfig()
	expected := []string{
		"11111111-1111-1111-1111-111111111111",
		"22222222-2222-2222-2222-222222222222",
	}
	config["private_network_ids"] = expected

	_, warnings, err := b.Prepare(config)
	if len(warnings) > 0 {
		t.Fatalf("bad: %#v", warnings)
	}

	if err != nil {
		t.Fatalf("should not have error: %s", err)
	}

	if len(b.Config.PrivateNetworkIDs) != len(expected) {
		t.Fatalf("found %d private networks, expected %d", len(b.Config.PrivateNetworkIDs), len(expected))
	}

	for i, want := range expected {
		if got := b.Config.PrivateNetworkIDs[i]; got != want {
			t.Fatalf("found %s, expected %s", got, want)
		}
	}
}

func TestBuilderPrepare_SecurityGroupID(t *testing.T) {
	var b scaleway.Builder

	config := testConfig()
	expected := "33333333-3333-3333-3333-333333333333"
	config["security_group_id"] = expected

	_, warnings, err := b.Prepare(config)
	if len(warnings) > 0 {
		t.Fatalf("bad: %#v", warnings)
	}

	if err != nil {
		t.Fatalf("should not have error: %s", err)
	}

	if b.Config.SecurityGroupID != expected {
		t.Fatalf("found %s, expected %s", b.Config.SecurityGroupID, expected)
	}
}

func TestBuilderPrepare_PrivateNetworkIDsRejectsEmptyValues(t *testing.T) {
	var b scaleway.Builder

	config := testConfig()
	config["private_network_ids"] = []string{"valid-id", " "}

	_, warnings, err := b.Prepare(config)
	if len(warnings) > 0 {
		t.Fatalf("bad: %#v", warnings)
	}

	if err == nil {
		t.Fatal("should have error")
	}
}

func TestBuilderPrepare_DefaultNames(t *testing.T) {
	var b scaleway.Builder

	_, warnings, err := b.Prepare(testConfig())
	if len(warnings) > 0 {
		t.Fatalf("bad: %#v", warnings)
	}

	if err != nil {
		t.Fatalf("should not have error: %s", err)
	}

	timestampName := regexp.MustCompile(`^packer-\d+$`)

	if !timestampName.MatchString(b.Config.ImageName) {
		t.Errorf("invalid default image name: %s", b.Config.ImageName)
	}

	if !timestampName.MatchString(b.Config.RootVolume.SnapshotName) {
		t.Errorf("invalid default root volume snapshot name: %s", b.Config.RootVolume.SnapshotName)
	}

	if !strings.HasPrefix(b.Config.RootVolume.Name, "packer-") {
		t.Errorf("invalid default root volume name: %s", b.Config.RootVolume.Name)
	}

	if !strings.HasPrefix(b.Config.ServerName, "packer-") {
		t.Errorf("invalid default server name: %s", b.Config.ServerName)
	}

	if b.Config.RootVolume.IsConfigured() {
		t.Error("root volume should not be configured by default names")
	}
}

func TestBuilderPrepare_DisablePublicIP(t *testing.T) {
	var b scaleway.Builder

	config := testConfig()
	expected := true
	config["disable_public_ip"] = expected

	pn := []string{
		"11111111-1111-1111-1111-111111111111",
		"22222222-2222-2222-2222-222222222222",
	}
	config["private_network_ids"] = pn

	_, warnings, err := b.Prepare(config)
	if len(warnings) > 0 {
		t.Fatalf("bad: %#v", warnings)
	}

	if err != nil {
		t.Fatalf("should not have error: %s", err)
	}

	if b.Config.DisablePublicIP != expected {
		t.Fatalf("disable_public_ip found %t, expected %t", b.Config.DisablePublicIP, expected)
	}

	if !b.Config.UsePrivateIP {
		t.Fatal("disable_public_ip should imply use_private_ip")
	}
}

func TestBuilderPrepare_PrivateIPRequiresPrivateNetwork(t *testing.T) {
	for _, key := range []string{"disable_public_ip", "use_private_ip"} {
		t.Run(key, func(t *testing.T) {
			var b scaleway.Builder

			config := testConfig()
			config[key] = true

			_, _, err := b.Prepare(config)
			if err == nil {
				t.Fatal("should have error")
			}
		})
	}
}

func TestBuilderPrepare_UsePrivateIP(t *testing.T) {
	var b scaleway.Builder

	config := testConfig()
	config["use_private_ip"] = true
	config["private_network_ids"] = []string{"11111111-1111-1111-1111-111111111111"}

	_, warnings, err := b.Prepare(config)
	if len(warnings) > 0 {
		t.Fatalf("bad: %#v", warnings)
	}

	if err != nil {
		t.Fatalf("should not have error: %s", err)
	}

	if !b.Config.UsePrivateIP {
		t.Fatal("use_private_ip should be true")
	}

	if b.Config.DisablePublicIP {
		t.Fatal("use_private_ip should not imply disable_public_ip")
	}
}
