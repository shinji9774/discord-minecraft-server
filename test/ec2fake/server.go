// Package ec2fake は EC2 の DescribeNetworkInterfaces と Security Group のルール操作を再現する HTTP fake である。
package ec2fake

import (
	"encoding/xml"
	"net/http"
	"sync"
)

const (
	actionDescribeNetworkInterfaces = "DescribeNetworkInterfaces"
	paramNetworkInterfaceID         = "NetworkInterfaceId.1"
	xmlNamespace                    = "http://ec2.amazonaws.com/doc/2016-11-15/"
	fakeRequestID                   = "00000000-0000-0000-0000-000000000000"
	errorCodeInvalidAction          = "InvalidAction"
	errorMessageUnsupportedAction   = "unsupported action"
)

type describeResponse struct {
	XMLName   xml.Name           `xml:"DescribeNetworkInterfacesResponse"`
	Xmlns     string             `xml:"xmlns,attr"`
	RequestID string             `xml:"requestId"`
	Items     []networkInterface `xml:"networkInterfaceSet>item"`
}

type networkInterface struct {
	NetworkInterfaceID string       `xml:"networkInterfaceId"`
	Association        *association `xml:"association,omitempty"`
}

type association struct {
	PublicIP string `xml:"publicIp"`
}

type errorResponse struct {
	XMLName   xml.Name `xml:"Response"`
	Code      string   `xml:"Errors>Error>Code"`
	Message   string   `xml:"Errors>Error>Message"`
	RequestID string   `xml:"RequestID"`
}

// Server は、どの ENI にも同じパブリック IP を返す。
type Server struct {
	mu            sync.Mutex
	publicIP      string
	requests      []string
	rules         map[string][]Rule
	rulesPageSize int
}

func New() *Server {
	return &Server{}
}

// SetPublicIP は ENI に割り当てるパブリック IP を決める。空ならパブリック IP なしとして返す。
func (s *Server) SetPublicIP(ip string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.publicIP = ip
}

// Requests は問い合わせを受けた ENI の ID を順に返す。
func (s *Server) Requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.requests...)
}

func (s *Server) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.publicIP = ""
	s.requests = nil
	s.rules = nil
	s.rulesPageSize = 0
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		writeError(w, errorCodeInvalidAction, errorMessageUnsupportedAction)
		return
	}
	switch r.Form.Get("Action") {
	case actionDescribeNetworkInterfaces:
		s.describeNetworkInterfaces(w, r)
	case actionDescribeSecurityGroupRules:
		s.describeSecurityGroupRules(w, r)
	case actionAuthorizeSecurityGroupIngress:
		s.authorizeSecurityGroupIngress(w, r)
	case actionRevokeSecurityGroupIngress:
		s.revokeSecurityGroupIngress(w, r)
	default:
		writeError(w, errorCodeInvalidAction, errorMessageUnsupportedAction)
	}
}

func (s *Server) describeNetworkInterfaces(w http.ResponseWriter, r *http.Request) {
	eni := r.Form.Get(paramNetworkInterfaceID)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = append(s.requests, eni)
	item := networkInterface{NetworkInterfaceID: eni}
	if s.publicIP != "" {
		item.Association = &association{PublicIP: s.publicIP}
	}
	writeXML(w, http.StatusOK, describeResponse{Xmlns: xmlNamespace, RequestID: fakeRequestID, Items: []networkInterface{item}})
}

func writeError(w http.ResponseWriter, code, message string) {
	writeXML(w, http.StatusBadRequest, errorResponse{Code: code, Message: message, RequestID: fakeRequestID})
}

func writeXML(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "text/xml;charset=UTF-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(body)
}
