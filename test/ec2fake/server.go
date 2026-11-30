// Package ec2fake は EC2 の DescribeNetworkInterfaces を再現する HTTP fake である。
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
	mu       sync.Mutex
	publicIP string
	requests []string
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
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil || r.Form.Get("Action") != actionDescribeNetworkInterfaces {
		writeXML(w, http.StatusBadRequest, errorResponse{Code: "InvalidAction", Message: "unsupported action", RequestID: fakeRequestID})
		return
	}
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

func writeXML(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "text/xml;charset=UTF-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(body)
}
