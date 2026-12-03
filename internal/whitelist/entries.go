// Package whitelist は Minecraft のホワイトリスト（whitelist.json）を扱う。
package whitelist

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Entry はホワイトリストに載る 1 アカウント。
type Entry struct {
	UUID          string `json:"uuid"`
	Name          string `json:"name"`
	DiscordUserID string `json:"discordUserId,omitempty"` // 紐づけが無ければ ""
}

// serverEntry は Minecraft サーバが読む whitelist.json の 1 件。
type serverEntry struct {
	UUID string `json:"uuid"`
	Name string `json:"name"`
}

// List はホワイトリストのエントリ一覧。変更系のメソッドは元の List を変えず、新しい List を返す。
type List []Entry

// FindByUUID は UUID が一致するエントリを返す。
func (l List) FindByUUID(uuid string) (Entry, bool) {
	for _, e := range l {
		if e.UUID == uuid {
			return e, true
		}
	}
	return Entry{}, false
}

// FindByName はアカウント名が一致するエントリを返す。Minecraft のアカウント名は大文字小文字を区別しない。
func (l List) FindByName(name string) (Entry, bool) {
	for _, e := range l {
		if strings.EqualFold(e.Name, name) {
			return e, true
		}
	}
	return Entry{}, false
}

// IsLinkedTo は discordUserID に紐づくエントリがあるかを返す。空の ID には常に false を返す。
func (l List) IsLinkedTo(discordUserID string) bool {
	if discordUserID == "" {
		return false
	}
	for _, e := range l {
		if e.DiscordUserID == discordUserID {
			return true
		}
	}
	return false
}

// LinkedUserIDs はエントリに紐づく Discord ユーザー ID の集合を返す。未紐づけは含めない。
func (l List) LinkedUserIDs() map[string]struct{} {
	ids := make(map[string]struct{})
	for _, e := range l {
		if e.DiscordUserID != "" {
			ids[e.DiscordUserID] = struct{}{}
		}
	}
	return ids
}

// Added は末尾に e を加えた List を返す。
func (l List) Added(e Entry) List {
	added := make(List, 0, len(l)+1)
	added = append(added, l...)
	return append(added, e)
}

// Removed は UUID が一致するエントリを除いた List を返す。
func (l List) Removed(uuid string) List {
	kept := make(List, 0, len(l))
	for _, e := range l {
		if e.UUID != uuid {
			kept = append(kept, e)
		}
	}
	return kept
}

// Decode は whitelist.json の内容を List にする。空のバイト列は空の List として扱う。
func Decode(data []byte) (List, error) {
	if len(data) == 0 {
		return List{}, nil
	}
	var list List
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, fmt.Errorf("decode whitelist: %w", err)
	}
	return list, nil
}

// Encode は List を whitelist.json の内容にする。nil や空でも JSON 配列（[]）になる。
func (l List) Encode() []byte {
	if l == nil {
		l = List{}
	}
	// Entry は文字列だけの構造体なので Marshal は失敗しない
	data, _ := json.Marshal(l)
	return data
}

// EncodeForServer は List を Minecraft サーバが読む whitelist.json の内容にする。Discord ユーザーとの紐づけは含めない。
func (l List) EncodeForServer() []byte {
	entries := make([]serverEntry, 0, len(l))
	for _, e := range l {
		entries = append(entries, serverEntry{UUID: e.UUID, Name: e.Name})
	}
	// serverEntry は文字列だけの構造体なので Marshal は失敗しない
	data, _ := json.Marshal(entries)
	return data
}
