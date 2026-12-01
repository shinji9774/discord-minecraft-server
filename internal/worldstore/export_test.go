package worldstore

import "io/fs"

// SetWalkDir は走査の実体を差し替え、元に戻す関数を返す。
func SetWalkDir(f func(string, fs.WalkDirFunc) error) (restore func()) {
	original := walkDir
	walkDir = f
	return func() { walkDir = original }
}
