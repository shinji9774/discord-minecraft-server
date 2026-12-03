// Package sgfirewall は Security Group のインバウンドルールで、ゲームポートの受信元を管理する。
package sgfirewall

import (
	"context"
	"errors"
	"fmt"
	"net/netip"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/smithy-go"

	"discord-minecraft-server/internal/allowlist"
	"discord-minecraft-server/internal/lifecycle"
)

const (
	protocolTCP                 = "tcp"
	filterNameGroupID           = "group-id"
	errorCodeDuplicatePermit    = "InvalidPermission.Duplicate"
	errorCodeMissingPermit      = "InvalidPermission.NotFound"
	errorDetailDescribeRules    = "describe security group rules: %w"
	errorDetailParseSource      = "parse security group rule source %q: %w"
	errorDetailAuthorizeIngress = "authorize security group ingress: %w"
	errorDetailRevokeIngress    = "revoke security group ingress: %w"
)

var _ allowlist.Firewall = (*Firewall)(nil)

// Firewall は 1 つの Security Group のゲームポート向けインバウンドルールを読み書きする。
type Firewall struct {
	client  *ec2.Client
	groupID string
}

func New(client *ec2.Client, groupID string) *Firewall {
	return &Firewall{client: client, groupID: groupID}
}

// Allowed はグループの IPv4 インバウンドルールのうち、ゲームポートの tcp を許可するものの送信元を返す。
func (f *Firewall) Allowed(ctx context.Context) ([]netip.Prefix, error) {
	pager := ec2.NewDescribeSecurityGroupRulesPaginator(f.client, &ec2.DescribeSecurityGroupRulesInput{
		Filters: []types.Filter{{Name: aws.String(filterNameGroupID), Values: []string{f.groupID}}},
	})
	var sources []netip.Prefix
	for pager.HasMorePages() {
		page, err := pager.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf(errorDetailDescribeRules, err)
		}
		for _, rule := range page.SecurityGroupRules {
			if aws.ToBool(rule.IsEgress) || rule.CidrIpv4 == nil || !isGamePortRule(rule) {
				continue
			}
			source, err := netip.ParsePrefix(*rule.CidrIpv4)
			if err != nil {
				return nil, fmt.Errorf(errorDetailParseSource, *rule.CidrIpv4, err)
			}
			sources = append(sources, source)
		}
	}
	return sources, nil
}

// Allow は source からのゲームポートの受信を許可する。既にあれば成功する。
func (f *Firewall) Allow(ctx context.Context, source netip.Prefix) error {
	_, err := f.client.AuthorizeSecurityGroupIngress(ctx, &ec2.AuthorizeSecurityGroupIngressInput{
		GroupId:       aws.String(f.groupID),
		IpPermissions: gamePortPermission(source),
	})
	if err != nil && !hasErrorCode(err, errorCodeDuplicatePermit) {
		return fmt.Errorf(errorDetailAuthorizeIngress, err)
	}
	return nil
}

// Revoke は source からのゲームポートの受信許可を取り消す。無ければ成功する。
func (f *Firewall) Revoke(ctx context.Context, source netip.Prefix) error {
	_, err := f.client.RevokeSecurityGroupIngress(ctx, &ec2.RevokeSecurityGroupIngressInput{
		GroupId:       aws.String(f.groupID),
		IpPermissions: gamePortPermission(source),
	})
	if err != nil && !hasErrorCode(err, errorCodeMissingPermit) {
		return fmt.Errorf(errorDetailRevokeIngress, err)
	}
	return nil
}

func isGamePortRule(rule types.SecurityGroupRule) bool {
	return aws.ToString(rule.IpProtocol) == protocolTCP &&
		aws.ToInt32(rule.FromPort) == lifecycle.GamePort &&
		aws.ToInt32(rule.ToPort) == lifecycle.GamePort
}

func gamePortPermission(source netip.Prefix) []types.IpPermission {
	return []types.IpPermission{{
		IpProtocol: aws.String(protocolTCP),
		FromPort:   aws.Int32(lifecycle.GamePort),
		ToPort:     aws.Int32(lifecycle.GamePort),
		IpRanges:   []types.IpRange{{CidrIp: aws.String(source.String())}},
	}}
}

func hasErrorCode(err error, code string) bool {
	var apiErr smithy.APIError
	return errors.As(err, &apiErr) && apiErr.ErrorCode() == code
}
