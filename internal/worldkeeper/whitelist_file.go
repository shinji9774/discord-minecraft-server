package worldkeeper

import (
	"fmt"
	"os"
	"path/filepath"
)

// whitelistFileMode は Minecraft が自分で書く whitelist.json と同じモードにそろえる。
// CreateTemp の 0600 のままだと、サーバが別ユーザーで動く構成で読めない。
const whitelistFileMode os.FileMode = 0o644

// OSWhitelistFile は path のファイルを、同じディレクトリの一時ファイルからの rename で置き換える。
type OSWhitelistFile struct {
	path string
}

var _ WhitelistFile = (*OSWhitelistFile)(nil)

func NewOSWhitelistFile(path string) *OSWhitelistFile {
	return &OSWhitelistFile{path: path}
}

func (f *OSWhitelistFile) Write(data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(f.path), filepath.Base(f.path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	if err := writeAndClose(tmp, data); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Chmod(tmp.Name(), whitelistFileMode); err != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("chmod %s: %w", tmp.Name(), err)
	}
	if err := os.Rename(tmp.Name(), f.path); err != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("rename to %s: %w", f.path, err)
	}
	return nil
}

func writeAndClose(file *os.File, data []byte) error {
	if _, err := file.Write(data); err != nil {
		file.Close()
		return fmt.Errorf("write %s: %w", file.Name(), err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close %s: %w", file.Name(), err)
	}
	return nil
}
