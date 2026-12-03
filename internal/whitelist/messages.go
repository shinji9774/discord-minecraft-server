package whitelist

import (
	"fmt"
	"strings"
)

// 実行者だけに見える応答。アカウント名は、`_` が Discord の書式にならないようバッククォートで囲む。
const (
	MsgListEmpty           = "ホワイトリストは空です。`/whitelist add <アカウント名> <Discord ユーザー>` で追加できます。"
	MsgDiscordUserRequired = "Discord ユーザーの指定が必要です。`user` の項目が出ない場合は、コマンドの登録し直しが必要です。"

	// LabelUnlinked は Discord ユーザーに紐づいていないアカウントの一覧での表示。
	LabelUnlinked = "未紐づけ"

	msgAccountAddedFormat      = "`%s` をホワイトリストに追加し、<@%s> と紐づけました。%s"
	msgAccountNotFoundFormat   = "`%s` という Minecraft アカウントは見つかりませんでした。ホワイトリストは変えていません。"
	msgAlreadyListedFormat     = "`%s` は既にホワイトリストに登録されています。紐づけを変えるには、`/whitelist remove` してから `/whitelist add` し直してください。"
	msgLookupUnavailableFormat = "`%s` が存在するかを確かめられなかったため、追加しませんでした。時間をおいてやり直してください。"
	msgNotListedFormat         = "`%s` はホワイトリストに登録されていません。"
	msgAccountRemovedFormat    = "`%s` をホワイトリストから外しました。%s"
	msgListHeaderFormat        = "ホワイトリスト（%d 件）:"
	msgListLinkedLineFormat    = "\n- `%s`: <@%s>"
	msgListUnlinkedLineFormat  = "\n- `%s`: %s"
)

func MsgAccountAdded(name, discordUserID, note string) string {
	return fmt.Sprintf(msgAccountAddedFormat, name, discordUserID, note)
}

func MsgAccountNotFound(name string) string { return fmt.Sprintf(msgAccountNotFoundFormat, name) }

func MsgAlreadyListed(name string) string { return fmt.Sprintf(msgAlreadyListedFormat, name) }

func MsgLookupUnavailable(name string) string { return fmt.Sprintf(msgLookupUnavailableFormat, name) }

func MsgNotListed(name string) string { return fmt.Sprintf(msgNotListedFormat, name) }

func MsgAccountRemoved(name, note string) string {
	return fmt.Sprintf(msgAccountRemovedFormat, name, note)
}

// MsgList は件数の見出しに続けて、アカウントを 1 行に 1 つずつ、紐づく Discord ユーザーのメンションとともに並べる。
func MsgList(entries List) string {
	var b strings.Builder
	fmt.Fprintf(&b, msgListHeaderFormat, len(entries))
	for _, e := range entries {
		if e.DiscordUserID == "" {
			fmt.Fprintf(&b, msgListUnlinkedLineFormat, e.Name, LabelUnlinked)
			continue
		}
		fmt.Fprintf(&b, msgListLinkedLineFormat, e.Name, e.DiscordUserID)
	}
	return b.String()
}
