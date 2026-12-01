package worldstore

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"sort"
	"time"
)

// Manifest は保管先のワールドの目次である。
type Manifest struct {
	SavedAt time.Time   `json:"savedAt"`
	Files   []FileEntry `json:"files"`
}

// FileEntry は目次の 1 ファイル分である。Path はワールドのディレクトリからの相対パス（/ 区切り）。
type FileEntry struct {
	Path    string    `json:"path"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"modTime"`
	SHA256  string    `json:"sha256"`
}

// SavePlan は 1 回の退避で、書き込むマニフェストと、増減するオブジェクトを表す。
type SavePlan struct {
	Next         Manifest
	Upload       []FileEntry
	DeleteHashes []string
}

// PlanSave は前回のマニフェストと走査結果から、次のマニフェストと転送の差分を求める。
// サイズと更新時刻が前回と同じファイルは、中身を読まずに前回のハッシュを使う。
func PlanSave(prev Manifest, scanned []ScannedFile, hash func(path string) (string, error), savedAt time.Time) (SavePlan, error) {
	prevByPath := make(map[string]FileEntry, len(prev.Files))
	prevHashes := make(map[string]bool, len(prev.Files))
	for _, entry := range prev.Files {
		prevByPath[entry.Path] = entry
		prevHashes[entry.SHA256] = true
	}

	files := make([]FileEntry, 0, len(scanned))
	nextHashes := make(map[string]bool, len(scanned))
	uploadByHash := make(map[string]FileEntry)
	for _, file := range scanned {
		entry, err := entryFor(file, prevByPath, hash)
		if err != nil {
			return SavePlan{}, err
		}
		files = append(files, entry)
		nextHashes[entry.SHA256] = true
		if !prevHashes[entry.SHA256] {
			if _, queued := uploadByHash[entry.SHA256]; !queued {
				uploadByHash[entry.SHA256] = entry
			}
		}
	}

	var upload []FileEntry
	for _, entry := range uploadByHash {
		upload = append(upload, entry)
	}
	sort.Slice(upload, func(i, j int) bool { return upload[i].SHA256 < upload[j].SHA256 })

	var deleteHashes []string
	for prevHash := range prevHashes {
		if !nextHashes[prevHash] {
			deleteHashes = append(deleteHashes, prevHash)
		}
	}
	sort.Strings(deleteHashes)

	return SavePlan{
		Next:         Manifest{SavedAt: savedAt, Files: files},
		Upload:       upload,
		DeleteHashes: deleteHashes,
	}, nil
}

func entryFor(file ScannedFile, prevByPath map[string]FileEntry, hash func(path string) (string, error)) (FileEntry, error) {
	if before, ok := prevByPath[file.Path]; ok && before.Size == file.Size && before.ModTime.Equal(file.ModTime) {
		return FileEntry{Path: file.Path, Size: file.Size, ModTime: file.ModTime, SHA256: before.SHA256}, nil
	}
	sum, err := hash(file.Path)
	if err != nil {
		return FileEntry{}, fmt.Errorf("hash %s: %w", file.Path, err)
	}
	return FileEntry{Path: file.Path, Size: file.Size, ModTime: file.ModTime, SHA256: sum}, nil
}

// HashFile はファイルの中身の SHA-256 を 16 進小文字で返す。
func HashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func objectKey(hash string) string {
	return ObjectKeyPrefix + hash
}
