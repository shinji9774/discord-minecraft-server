// Package mojangfake は Mojang API のプロフィール照会（名前 → UUID）の HTTP fake を提供する。
package mojangfake

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

const lookupPathPrefix = "/minecraft/profile/lookup/name/"

type profile struct {
	id   string
	name string
}

type profileBody struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Server は名前の照会に応える http.Handler。
type Server struct {
	mu         sync.Mutex
	profiles   map[string]profile // 小文字にした名前 → プロフィール
	failStatus int                // 0 でなければ、すべての問い合わせにこの状態コードを返す
	paths      []string
}

func New() *Server {
	s := &Server{}
	s.Reset()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.paths = append(s.paths, r.URL.EscapedPath())
	if s.failStatus != 0 {
		w.WriteHeader(s.failStatus)
		return
	}
	escaped, ok := strings.CutPrefix(r.URL.EscapedPath(), lookupPathPrefix)
	if !ok {
		http.NotFound(w, r)
		return
	}
	name, err := url.PathUnescape(escaped)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	p, ok := s.profiles[strings.ToLower(name)]
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(profileBody{ID: p.id, Name: p.name})
}

// Register はアカウントを登録する。id はハイフンなし。照合は大文字と小文字を区別せず、応答の name は name の表記のままにする。
func (s *Server) Register(name, id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.profiles[strings.ToLower(name)] = profile{id: id, name: name}
}

// FailWith は、以後すべての問い合わせに status を返す。Reset まで続く。
func (s *Server) FailWith(status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failStatus = status
}

// Paths は受けたリクエストのエスケープ済みパスを、受けた順に返す。
func (s *Server) Paths() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.paths...)
}

// Reset は登録・FailWith の指定・リクエストの記録をすべて消す。
func (s *Server) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.profiles = map[string]profile{}
	s.failStatus = 0
	s.paths = nil
}
