package sgfirewall_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"net/netip"
	"reflect"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/smithy-go"

	"discord-minecraft-server/internal/allowlist"
	"discord-minecraft-server/internal/lifecycle"
	"discord-minecraft-server/internal/sgfirewall"
	"discord-minecraft-server/test/ec2fake"
)

const (
	groupID       = "sg-minecraft"
	otherGroupID  = "sg-other"
	protocolTCP   = "tcp"
	protocolUDP   = "udp"
	sshPort       = 22
	playerSource  = "203.0.113.7/32"
	anywhere      = "0.0.0.0/0"
	otherSource   = "198.51.100.0/24"
	ipv6Source    = "2001:db8::/32"
	smallPageSize = 2
)

var _ allowlist.Firewall = (*sgfirewall.Firewall)(nil)

func newFirewall(t *testing.T) (*sgfirewall.Firewall, *ec2fake.Server, *ec2.Client) {
	t.Helper()
	fake := ec2fake.New()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	cfg := aws.Config{Region: "ap-northeast-1", Credentials: credentials.NewStaticCredentialsProvider("test", "test", "")}
	client := ec2.NewFromConfig(cfg, func(o *ec2.Options) { o.BaseEndpoint = aws.String(server.URL) })
	return sgfirewall.New(client, groupID), fake, client
}

func gameRule(cidr string) ec2fake.Rule {
	return ec2fake.Rule{Protocol: protocolTCP, FromPort: lifecycle.GamePort, ToPort: lifecycle.GamePort, CIDRv4: cidr}
}

func mustPrefix(t *testing.T, s string) netip.Prefix {
	t.Helper()
	return netip.MustParsePrefix(s)
}

// 条件: ルールが 3 ページにまたがり、IPv6 の inbound と egress、別のグループのルールが混ざっている
// 内容: 自分のグループの IPv4 inbound の送信元だけを、全ページ分、追加順に返す
func TestAllowed_MultiplePages_ReturnsAllIPv4IngressSources(t *testing.T) {
	firewall, fake, _ := newFirewall(t)
	fake.SetRulesPageSize(smallPageSize)
	fake.SeedRule(groupID, gameRule(anywhere))
	fake.SeedRule(groupID, ec2fake.Rule{Protocol: protocolTCP, FromPort: lifecycle.GamePort, ToPort: lifecycle.GamePort, CIDRv6: ipv6Source})
	fake.SeedRule(groupID, gameRule(playerSource))
	fake.SeedRule(groupID, ec2fake.Rule{Egress: true, Protocol: "-1", CIDRv4: anywhere})
	fake.SeedRule(groupID, gameRule(otherSource))
	fake.SeedRule(otherGroupID, gameRule("192.0.2.1/32"))

	got, err := firewall.Allowed(context.Background())

	if err != nil {
		t.Fatal(err)
	}
	want := []netip.Prefix{mustPrefix(t, anywhere), mustPrefix(t, playerSource), mustPrefix(t, otherSource)}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// 条件: 許可されていない送信元を Allow する
// 内容: ゲームポートの tcp を許可するルールが 1 件追加される
func TestAllow_NewSource_AddsTcpGamePortRule(t *testing.T) {
	firewall, fake, _ := newFirewall(t)

	err := firewall.Allow(context.Background(), mustPrefix(t, playerSource))

	if err != nil {
		t.Fatal(err)
	}
	got := fake.Rules(groupID)
	want := []ec2fake.Rule{{Protocol: protocolTCP, FromPort: 25565, ToPort: 25565, CIDRv4: playerSource}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// 条件: 既に許可済みの送信元を Allow する（EC2 は InvalidPermission.Duplicate を返す）
// 内容: エラーにならず、ルールは増えない
func TestAllow_Duplicate_Succeeds(t *testing.T) {
	firewall, fake, _ := newFirewall(t)
	fake.SeedRule(groupID, gameRule(playerSource))

	err := firewall.Allow(context.Background(), mustPrefix(t, playerSource))

	if err != nil {
		t.Fatal(err)
	}
	got := fake.Rules(groupID)
	want := []ec2fake.Rule{gameRule(playerSource)}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// 条件: 許可済みの送信元を Revoke する
// 内容: そのルールだけが消え、他のルールは残る
func TestRevoke_ExistingSource_RemovesRule(t *testing.T) {
	firewall, fake, _ := newFirewall(t)
	fake.SeedRule(groupID, gameRule(playerSource))
	fake.SeedRule(groupID, gameRule(otherSource))

	err := firewall.Revoke(context.Background(), mustPrefix(t, playerSource))

	if err != nil {
		t.Fatal(err)
	}
	got := fake.Rules(groupID)
	want := []ec2fake.Rule{gameRule(otherSource)}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// 条件: 許可されていない送信元を Revoke する（EC2 は InvalidPermission.NotFound を返す）
// 内容: エラーにならず、ルールは変わらない
func TestRevoke_Missing_Succeeds(t *testing.T) {
	firewall, fake, _ := newFirewall(t)
	fake.SeedRule(groupID, gameRule(otherSource))

	err := firewall.Revoke(context.Background(), mustPrefix(t, playerSource))

	if err != nil {
		t.Fatal(err)
	}
	got := fake.Rules(groupID)
	want := []ec2fake.Rule{gameRule(otherSource)}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func gamePermission(cidr string) []types.IpPermission {
	return []types.IpPermission{{
		IpProtocol: aws.String(protocolTCP),
		FromPort:   aws.Int32(lifecycle.GamePort),
		ToPort:     aws.Int32(lifecycle.GamePort),
		IpRanges:   []types.IpRange{{CidrIp: aws.String(cidr)}},
	}}
}

// 条件: fake に対して、重複の追加と不在の取り消しを SDK で直接呼ぶ
// 内容: SDK の smithy.APIError から、それぞれ InvalidPermission.Duplicate と InvalidPermission.NotFound が取れる
func TestFake_DuplicateAndMissing_ReturnEC2ErrorCodes(t *testing.T) {
	_, fake, client := newFirewall(t)
	fake.SeedRule(groupID, gameRule(playerSource))

	_, duplicateErr := client.AuthorizeSecurityGroupIngress(context.Background(), &ec2.AuthorizeSecurityGroupIngressInput{
		GroupId: aws.String(groupID), IpPermissions: gamePermission(playerSource),
	})
	_, missingErr := client.RevokeSecurityGroupIngress(context.Background(), &ec2.RevokeSecurityGroupIngressInput{
		GroupId: aws.String(groupID), IpPermissions: gamePermission(otherSource),
	})

	got := []string{errorCode(duplicateErr), errorCode(missingErr)}
	want := []string{"InvalidPermission.Duplicate", "InvalidPermission.NotFound"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func errorCode(err error) string {
	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		return ""
	}
	return apiErr.ErrorCode()
}

// 条件: 同じ CIDR に、tcp の 22 番ポートと udp のゲームポートのルールがある
// 内容: ゲームポートの tcp 以外のルールは返さない
func TestAllowed_NonGamePortRules_ExcludesThem(t *testing.T) {
	firewall, fake, _ := newFirewall(t)
	fake.SeedRule(groupID, ec2fake.Rule{Protocol: protocolTCP, FromPort: sshPort, ToPort: sshPort, CIDRv4: otherSource})
	fake.SeedRule(groupID, ec2fake.Rule{Protocol: protocolUDP, FromPort: lifecycle.GamePort, ToPort: lifecycle.GamePort, CIDRv4: otherSource})
	fake.SeedRule(groupID, gameRule(playerSource))

	got, err := firewall.Allowed(context.Background())

	if err != nil {
		t.Fatal(err)
	}
	want := []netip.Prefix{mustPrefix(t, playerSource)}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
