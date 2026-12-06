package utils

import (
	"fmt"
	"net"
	"net/url"
	"testing"

	"github.com/muety/wakapi/config"
	"github.com/stretchr/testify/suite"
)

type WakatimeUtilsTestSuite struct {
	suite.Suite
	Cfg     *config.Config
	lookups []string
}

// fixedAnswers stands in for DNS, so these tests give the same result on any network.
var fixedAnswers = map[string][]net.IP{
	"api.wakatime.com": {net.ParseIP("104.21.12.35")},
	"wakatime.com":     {net.ParseIP("104.21.12.34")},
	"localhost":        {net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
	"rebound.example":  {net.ParseIP("104.21.12.34"), net.ParseIP("10.0.0.7")},
	"unspecified.test": {net.ParseIP("::")},
	"mydev.local":      {net.ParseIP("192.168.1.20")},
}

func (suite *WakatimeUtilsTestSuite) fixedLookup(host string) ([]net.IP, error) {
	suite.lookups = append(suite.lookups, host)
	if ip := net.ParseIP(host); ip != nil {
		return []net.IP{ip}, nil // like net.LookupIP, an IP literal resolves to itself
	}
	if ips, ok := fixedAnswers[host]; ok {
		return ips, nil
	}
	return nil, fmt.Errorf("lookup %s: no such host", host)
}

func TestWakatimeUtils(t *testing.T) {
	suite.Run(t, new(WakatimeUtilsTestSuite))
}

func (suite *WakatimeUtilsTestSuite) SetupSuite() {
}

func (suite *WakatimeUtilsTestSuite) TearDownSuite() {
	LookupIP = net.LookupIP
}

func (suite *WakatimeUtilsTestSuite) BeforeTest(suiteName, testName string) {
	suite.lookups = nil
	LookupIP = suite.fixedLookup
	config.Set(config.Empty())
	suite.Cfg = config.Get()
	suite.Cfg.Env = "production"

	publicUrl, _ := url.Parse("https://wakapi.dev")
	suite.Cfg.Server.PublicNetUrl = publicUrl
}

func (suite *WakatimeUtilsTestSuite) TestValidateWakatimeUrl_ValidExternalUrl() {
	suite.Nil(ValidateWakatimeUrl("https://wakatime.com/api/v1/"))
}

func (suite *WakatimeUtilsTestSuite) TestValidateWakatimeUrl_EmptyUrlUsesDefault() {
	suite.Nil(ValidateWakatimeUrl(""))
}

func (suite *WakatimeUtilsTestSuite) TestValidateWakatimeUrl_InvalidUrl() {
	suite.Error(ValidateWakatimeUrl("https://192.168.0.%31/")) // an invalid url containing control character
}

func (suite *WakatimeUtilsTestSuite) TestValidateWakatimeUrl_SelfReferencingHost() {
	suite.Error(ValidateWakatimeUrl("https://wakapi.dev/api"))
}

func (suite *WakatimeUtilsTestSuite) TestValidateWakatimeUrl_PrivateIp() {
	suite.Error(ValidateWakatimeUrl("https://192.168.1.1/api"))
	suite.Error(ValidateWakatimeUrl("https://localhost:3000/api"))
	suite.Error(ValidateWakatimeUrl("https://127.0.0.1/api"))
	suite.Error(ValidateWakatimeUrl("https://169.254.10.20/api"))
	suite.Error(ValidateWakatimeUrl("https://0.0.0.0/api"))
}

func (suite *WakatimeUtilsTestSuite) TestValidateWakatimeUrl_PrivateIp_Dev() {
	suite.Cfg.Env = "dev"
	suite.Cfg.Server.PublicNetUrl, _ = url.Parse("http://mydev.local:3000")

	suite.Nil(ValidateWakatimeUrl("https://192.168.1.1/api"))
	suite.Nil(ValidateWakatimeUrl("https://localhost:3000/api"))
	suite.Nil(ValidateWakatimeUrl("https://127.0.0.1/api"))
	suite.Nil(ValidateWakatimeUrl("https://169.254.10.20/api"))
	suite.Nil(ValidateWakatimeUrl("https://0.0.0.0/api"))
	suite.Error(ValidateWakatimeUrl("https://mydev.local:3000/api")) // self-referencing is still blocked
}

func (suite *WakatimeUtilsTestSuite) TestValidateWakatimeUrl_NoHttps() {
	suite.Error(ValidateWakatimeUrl("http://wakatime.com/api"))
}

func (suite *WakatimeUtilsTestSuite) TestValidateWakatimeUrl_NoHttps_Dev() {
	suite.Cfg.Env = "dev"
	suite.Nil(ValidateWakatimeUrl("http://wakatime.com/api"))
}

func (suite *WakatimeUtilsTestSuite) TestValidateWakatimeUrl_RawIpBlockInProduction() {
	suite.Error(ValidateWakatimeUrl("https://8.8.8.8/api"))
}

func (suite *WakatimeUtilsTestSuite) TestValidateWakatimeUrl_HostResolvingToPrivateIp() {
	err := ValidateWakatimeUrl("https://rebound.example/api")
	suite.ErrorContains(err, "cannot use private ip")
	suite.ErrorContains(ValidateWakatimeUrl("https://unspecified.test/api"), "cannot use private ip")

	suite.Cfg.Env = "dev"
	suite.Nil(ValidateWakatimeUrl("https://rebound.example/api"))
}

func (suite *WakatimeUtilsTestSuite) TestValidateWakatimeUrl_UnresolvableHost() {
	suite.ErrorContains(ValidateWakatimeUrl("https://nowhere.invalid/api"), "failed to resolve ip")
}

func (suite *WakatimeUtilsTestSuite) TestValidateWakatimeUrl_ChecksBeforeResolving() {
	suite.Error(ValidateWakatimeUrl("http://wakatime.com/api"))
	suite.Error(ValidateWakatimeUrl("https://wakapi.dev/api"))
	suite.Empty(suite.lookups, "scheme and self-reference checks run before any lookup")

	suite.Nil(ValidateWakatimeUrl("https://wakatime.com/api/v1/"))
	suite.Equal([]string{"wakatime.com"}, suite.lookups)
}
