// Package mcfake は Minecraft の Server List Ping に応答する TCP fake である。
package mcfake

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"sync"
	"time"
)

const (
	packetIDStatus    = 0x00
	protocolVersion   = 767
	fakeName          = "fake"
	defaultMaxPlayers = 20
	connectionTimeout = 5 * time.Second
)

type status struct {
	Version     version     `json:"version"`
	Players     players     `json:"players"`
	Description description `json:"description"`
}

type version struct {
	Name     string `json:"name"`
	Protocol int    `json:"protocol"`
}

type players struct {
	Max    int `json:"max"`
	Online int `json:"online"`
}

type description struct {
	Text string `json:"text"`
}

type Server struct {
	listener net.Listener
	mu       sync.Mutex
	players  players
}

// Listen は addr で待ち受けを始める。既定は 0/20 人。
func Listen(addr string) (*Server, error) {
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	s := &Server{listener: listener, players: players{Max: defaultMaxPlayers}}
	go s.serve()
	return s, nil
}

func (s *Server) Addr() string {
	return s.listener.Addr().String()
}

func (s *Server) SetPlayers(online, max int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.players = players{Online: online, Max: max}
}

func (s *Server) Close() error {
	return s.listener.Close()
}

func (s *Server) serve() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		go s.handle(conn)
	}
}

func (s *Server) handle(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(connectionTimeout))
	r := bufio.NewReader(conn)
	if _, err := readPacket(r); err != nil { // handshake
		return
	}
	if _, err := readPacket(r); err != nil { // status request
		return
	}
	if err := writePacket(conn, s.statusPacket()); err != nil {
		return
	}
	ping, err := readPacket(r)
	if err != nil {
		return
	}
	_ = writePacket(conn, ping)
}

// statusPacket は status response（ID と JSON 文字列）を作る。
func (s *Server) statusPacket() []byte {
	s.mu.Lock()
	body, _ := json.Marshal(status{
		Version:     version{Name: fakeName, Protocol: protocolVersion},
		Players:     s.players,
		Description: description{Text: fakeName},
	})
	s.mu.Unlock()
	packet := []byte{packetIDStatus}
	packet = binary.AppendUvarint(packet, uint64(len(body)))
	return append(packet, body...)
}

func readPacket(r *bufio.Reader) ([]byte, error) {
	length, err := binary.ReadUvarint(r)
	if err != nil {
		return nil, err
	}
	packet := make([]byte, length)
	_, err = io.ReadFull(r, packet)
	return packet, err
}

func writePacket(w io.Writer, packet []byte) error {
	frame := binary.AppendUvarint(nil, uint64(len(packet)))
	_, err := w.Write(append(frame, packet...))
	return err
}
