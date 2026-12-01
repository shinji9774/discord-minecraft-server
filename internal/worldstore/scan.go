package worldstore

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

var walkDir = filepath.WalkDir

// ScannedFile は走査で見つけた通常ファイルである。Path はディレクトリからの相対パス（/ 区切り）。
type ScannedFile struct {
	Path    string
	Size    int64
	ModTime time.Time
}

// ScanDir は dir 配下の通常ファイルをパスの辞書順で返す。ExcludedFileName のファイルは除く。
// dir が無いときだけ空を返す。走査中にファイルが消えた場合を含め、それ以外のエラーは返す。
// 空を返すと呼び出し側が「ワールドの全ファイルが消えた」と解釈してしまうため、途中の不在は握りつぶさない。
func ScanDir(dir string) ([]ScannedFile, error) {
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var scanned []ScannedFile
	err := walkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.Type().IsRegular() || entry.Name() == ExcludedFileName {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		scanned = append(scanned, ScannedFile{Path: filepath.ToSlash(rel), Size: info.Size(), ModTime: info.ModTime()})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("scan %s: %w", dir, err)
	}
	return scanned, nil
}
