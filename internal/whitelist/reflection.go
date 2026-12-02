package whitelist

import (
	"context"

	"discord-minecraft-server/internal/lifecycle"
)

// 変更がサーバに反映される時期の一文。
const (
	NoteOnNextStart   = "サーバには次の起動時に反映されます。"
	NoteAfterStarting = "サーバには稼働を始めてからまもなく反映されます。"
	NoteWithinAMinute = "稼働中のサーバには 1 分ほどで反映されます。"
	NoteStatusUnknown = "稼働中のサーバには 1 分ほどで、停止中なら次の起動時に反映されます。"
)

// ReflectionNote はサーバの状態から反映時期の一文を決める。known が false なら状態は読めていない。
func ReflectionNote(status lifecycle.Status, known bool) string {
	if !known {
		return NoteStatusUnknown
	}
	switch status {
	case lifecycle.StatusStopped, lifecycle.StatusStopping:
		return NoteOnNextStart
	case lifecycle.StatusStarting:
		return NoteAfterStarting
	case lifecycle.StatusRunning:
		return NoteWithinAMinute
	default:
		return NoteStatusUnknown
	}
}

// reflectionNoteNow はサーバの状態を読んで反映時期の一文を返す。読めなければログを残し、読めなかったときの一文を返す。
func reflectionNoteNow(ctx context.Context, d Deps) string {
	snapshot, err := d.Status.Load(ctx)
	if err != nil {
		d.Logger.Warn("failed to read server status", "error", err.Error())
		return ReflectionNote("", false)
	}
	return ReflectionNote(snapshot.State.Status, true)
}
