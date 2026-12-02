// Package mojang は Mojang API でアカウント名を Profile に解決する。
package mojang

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"discord-minecraft-server/internal/whitelist"
)

const (
	DefaultBaseURL   = "https://api.minecraftservices.com" // 名前から UUID を引く API の本番 URL
	EnvBaseURL       = "MOJANG_API_BASE_URL"               // テストで URL を差し替える環境変数名
	LookupTimeout    = 10 * time.Second                    // 1 回の問い合わせの上限
	maxResponseBytes = 64 << 10                            // 応答本文の読み取り上限（プロフィール 1 件の JSON は十分小さい）

	lookupPathFormat = "%s/minecraft/profile/lookup/name/%s"
	uuidFormat       = "%s-%s-%s-%s-%s"
)

// undashedUUID は、ハイフンなし 32 桁の 16 進。
var undashedUUID = regexp.MustCompile(`^[0-9a-fA-F]{32}$`)

// ProfileClient は whitelist.ProfileLookup を Mojang API で実装する。
type ProfileClient struct {
	baseURL    string
	httpClient *http.Client
}

// NewProfileClient は baseURL が "" なら DefaultBaseURL を使う。
func NewProfileClient(baseURL string, httpClient *http.Client) *ProfileClient {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	return &ProfileClient{baseURL: strings.TrimSuffix(baseURL, "/"), httpClient: httpClient}
}

type profileResponse struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Lookup は、404 なら ErrProfileNotFound を返す。それ以外の失敗は、存在を確かめられなかったことを表す別のエラーにする。
func (c *ProfileClient) Lookup(ctx context.Context, name string) (whitelist.Profile, error) {
	ctx, cancel := context.WithTimeout(ctx, LookupTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf(lookupPathFormat, c.baseURL, url.PathEscape(name)), nil)
	if err != nil {
		return whitelist.Profile{}, fmt.Errorf("build mojang request: %w", err)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return whitelist.Profile{}, fmt.Errorf("mojang lookup: %w", err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
		return decodeProfile(resp.Body)
	case http.StatusNotFound:
		return whitelist.Profile{}, whitelist.ErrProfileNotFound
	default:
		return whitelist.Profile{}, fmt.Errorf("mojang lookup: unexpected status %d", resp.StatusCode)
	}
}

// decodeProfile は 200 の本文を Profile にする。id が 32 桁の 16 進でなければ、存在しないとは言えないのでエラーにする。
func decodeProfile(body io.Reader) (whitelist.Profile, error) {
	var parsed profileResponse
	if err := json.NewDecoder(io.LimitReader(body, maxResponseBytes)).Decode(&parsed); err != nil {
		return whitelist.Profile{}, fmt.Errorf("decode mojang response: %w", err)
	}
	if !undashedUUID.MatchString(parsed.ID) {
		return whitelist.Profile{}, errors.New("mojang lookup: malformed id in response")
	}
	id := parsed.ID
	return whitelist.Profile{
		UUID: fmt.Sprintf(uuidFormat, id[:8], id[8:12], id[12:16], id[16:20], id[20:]),
		Name: parsed.Name,
	}, nil
}
