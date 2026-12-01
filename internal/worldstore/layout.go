// Package worldstore はワールドの保管形式（S3 のキー配置）と、その読み書きを持つ。
package worldstore

const (
	ManifestKey     = "world/manifest.json"
	ObjectKeyPrefix = "world/objects/"
	RunRecordKey    = "world/run-record.json"

	// TransferConcurrency はオブジェクト転送の並列数である。
	TransferConcurrency = 8

	// ExcludedFileName は退避の対象にしないファイル名である。
	ExcludedFileName = "session.lock"
)
