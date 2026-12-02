package whitelist

import (
	"fmt"
	"strings"
)

// 実行者だけに見える応答。アカウント名は、`_` が Discord の書式にならないようバッククォートで囲む。
const (
	MsgListEmpty = "ホワイトリストは空です。`/whitelist add <アカウント名>` で追加できます。"

	msgAccountAddedFormat      = "`%s` をホワイトリストに追加しました。%s"
	msgAccountNotFoundFormat   = "`%s` という Minecraft アカウントは見つかりませんでした。ホワイトリストは変えていません。"
	msgAlreadyListedFormat     = "`%s` は既にホワイトリストに登録されています。"
	msgLookupUnavailableFormat = "`%s` が存在するかを確かめられなかったため、追加しませんでした。時間をおいてやり直してください。"
	msgNotListedFormat         = "`%s` はホワイトリストに登録されていません。"
	msgAccountRemovedFormat    = "`%s` をホワイトリストから外しました。%s"
	msgListHeaderFormat        = "ホワイトリスト（%d 件）:"
	msgListLineFormat          = "\n- `%s`"
)

func MsgAccountAdded(name, note string) string { return fmt.Sprintf(msgAccountAddedFormat, name, note) }

func MsgAccountNotFound(name string) string { return fmt.Sprintf(msgAccountNotFoundFormat, name) }

func MsgAlreadyListed(name string) string { return fmt.Sprintf(msgAlreadyListedFormat, name) }

func MsgLookupUnavailable(name string) string { return fmt.Sprintf(msgLookupUnavailableFormat, name) }

func MsgNotListed(name string) string { return fmt.Sprintf(msgNotListedFormat, name) }

func MsgAccountRemoved(name, note string) string {
	return fmt.Sprintf(msgAccountRemovedFormat, name, note)
}

// MsgList は件数の見出しに続けて、名前を 1 行に 1 つずつ並べる。
func MsgList(names []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, msgListHeaderFormat, len(names))
	for _, name := range names {
		fmt.Fprintf(&b, msgListLineFormat, name)
	}
	return b.String()
}
