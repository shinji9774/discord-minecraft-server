package ec2fake

import (
	"encoding/xml"
	"net/http"
	"strconv"
)

const (
	actionDescribeSecurityGroupRules    = "DescribeSecurityGroupRules"
	actionAuthorizeSecurityGroupIngress = "AuthorizeSecurityGroupIngress"
	actionRevokeSecurityGroupIngress    = "RevokeSecurityGroupIngress"
	paramGroupID                        = "GroupId"
	paramFilterName                     = "Filter.1.Name"
	paramFilterValue                    = "Filter.1.Value.1"
	paramMaxResults                     = "MaxResults"
	paramNextToken                      = "NextToken"
	paramIPProtocol                     = "IpPermissions.1.IpProtocol"
	paramFromPort                       = "IpPermissions.1.FromPort"
	paramToPort                         = "IpPermissions.1.ToPort"
	paramCIDRv4                         = "IpPermissions.1.IpRanges.1.CidrIp"
	filterNameGroupID                   = "group-id"
	errorCodeInvalidPermissionDuplicate = "InvalidPermission.Duplicate"
	errorCodeInvalidPermissionNotFound  = "InvalidPermission.NotFound"
	errorCodeInvalidParameterValue      = "InvalidParameterValue"
	errorMessageDuplicateRule           = "the specified rule already exists"
	errorMessageMissingRule             = "the specified rule does not exist"
	errorMessageInvalidParameter        = "invalid parameter"
	decimalBase                         = 10
	int32Bits                           = 32
)

// Rule は Security Group のルール 1 件である。CIDRv4 と CIDRv6 はどちらか一方だけを入れる。
type Rule struct {
	Egress           bool
	Protocol         string
	FromPort, ToPort int32
	CIDRv4, CIDRv6   string
}

type describeRulesResponse struct {
	XMLName   xml.Name            `xml:"DescribeSecurityGroupRulesResponse"`
	Xmlns     string              `xml:"xmlns,attr"`
	RequestID string              `xml:"requestId"`
	Items     []securityGroupRule `xml:"securityGroupRuleSet>item"`
	NextToken string              `xml:"nextToken,omitempty"`
}

type securityGroupRule struct {
	GroupID    string `xml:"groupId"`
	IsEgress   bool   `xml:"isEgress"`
	IPProtocol string `xml:"ipProtocol"`
	FromPort   int32  `xml:"fromPort"`
	ToPort     int32  `xml:"toPort"`
	CIDRv4     string `xml:"cidrIpv4,omitempty"`
	CIDRv6     string `xml:"cidrIpv6,omitempty"`
}

type mutateResponse struct {
	XMLName   xml.Name
	Xmlns     string `xml:"xmlns,attr"`
	RequestID string `xml:"requestId"`
	Return    bool   `xml:"return"`
}

// SeedRule は groupID のグループにルールを末尾へ加える。
func (s *Server) SeedRule(groupID string, r Rule) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.addRule(groupID, r)
}

// Rules は groupID のグループのルールを追加順に返す。
func (s *Server) Rules(groupID string) []Rule {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Rule(nil), s.rules[groupID]...)
}

// SetRulesPageSize は DescribeSecurityGroupRules の 1 ページの件数を決める。0 なら MaxResults に従う。
func (s *Server) SetRulesPageSize(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rulesPageSize = n
}

func (s *Server) addRule(groupID string, r Rule) {
	if s.rules == nil {
		s.rules = map[string][]Rule{}
	}
	s.rules[groupID] = append(s.rules[groupID], r)
}

func (s *Server) describeSecurityGroupRules(w http.ResponseWriter, r *http.Request) {
	if r.Form.Get(paramFilterName) != filterNameGroupID {
		writeError(w, errorCodeInvalidParameterValue, errorMessageInvalidParameter)
		return
	}
	groupID := r.Form.Get(paramFilterValue)
	s.mu.Lock()
	defer s.mu.Unlock()
	rules := s.rules[groupID]
	start := parseNonNegative(r.Form.Get(paramNextToken))
	end := len(rules)
	if size := s.pageSize(r); size > 0 && start+size < end {
		end = start + size
	}
	if start > end {
		start = end
	}
	resp := describeRulesResponse{Xmlns: xmlNamespace, RequestID: fakeRequestID}
	for _, rule := range rules[start:end] {
		resp.Items = append(resp.Items, securityGroupRule{
			GroupID: groupID, IsEgress: rule.Egress, IPProtocol: rule.Protocol,
			FromPort: rule.FromPort, ToPort: rule.ToPort, CIDRv4: rule.CIDRv4, CIDRv6: rule.CIDRv6,
		})
	}
	if end < len(rules) {
		resp.NextToken = strconv.Itoa(end)
	}
	writeXML(w, http.StatusOK, resp)
}

// pageSize は SetRulesPageSize を MaxResults より優先する。呼び出し側が s.mu を持つ。
func (s *Server) pageSize(r *http.Request) int {
	if s.rulesPageSize > 0 {
		return s.rulesPageSize
	}
	return parseNonNegative(r.Form.Get(paramMaxResults))
}

func parseNonNegative(v string) int {
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func (s *Server) authorizeSecurityGroupIngress(w http.ResponseWriter, r *http.Request) {
	groupID := r.Form.Get(paramGroupID)
	rule, ok := ingressRuleFrom(r)
	if !ok {
		writeError(w, errorCodeInvalidParameterValue, errorMessageInvalidParameter)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ruleIndex(groupID, rule) >= 0 {
		writeError(w, errorCodeInvalidPermissionDuplicate, errorMessageDuplicateRule)
		return
	}
	s.addRule(groupID, rule)
	writeXML(w, http.StatusOK, mutateResponse{XMLName: xml.Name{Local: actionAuthorizeSecurityGroupIngress + "Response"}, Xmlns: xmlNamespace, RequestID: fakeRequestID, Return: true})
}

func (s *Server) revokeSecurityGroupIngress(w http.ResponseWriter, r *http.Request) {
	groupID := r.Form.Get(paramGroupID)
	rule, ok := ingressRuleFrom(r)
	if !ok {
		writeError(w, errorCodeInvalidParameterValue, errorMessageInvalidParameter)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.ruleIndex(groupID, rule)
	if i < 0 {
		writeError(w, errorCodeInvalidPermissionNotFound, errorMessageMissingRule)
		return
	}
	s.rules[groupID] = append(s.rules[groupID][:i], s.rules[groupID][i+1:]...)
	writeXML(w, http.StatusOK, mutateResponse{XMLName: xml.Name{Local: actionRevokeSecurityGroupIngress + "Response"}, Xmlns: xmlNamespace, RequestID: fakeRequestID, Return: true})
}

// ruleIndex は同じルールの位置を返す。無ければ -1 を返す。呼び出し側が s.mu を持つ。
func (s *Server) ruleIndex(groupID string, rule Rule) int {
	for i, existing := range s.rules[groupID] {
		if existing == rule {
			return i
		}
	}
	return -1
}

func ingressRuleFrom(r *http.Request) (Rule, bool) {
	from, errFrom := strconv.ParseInt(r.Form.Get(paramFromPort), decimalBase, int32Bits)
	to, errTo := strconv.ParseInt(r.Form.Get(paramToPort), decimalBase, int32Bits)
	cidr := r.Form.Get(paramCIDRv4)
	if errFrom != nil || errTo != nil || cidr == "" {
		return Rule{}, false
	}
	return Rule{Protocol: r.Form.Get(paramIPProtocol), FromPort: int32(from), ToPort: int32(to), CIDRv4: cidr}, true
}
