// Package envconfig は、Lambda とコマンドの必須の環境変数を読む。
package envconfig

import (
	"fmt"
	"os"
)

// Require は names の環境変数を読む。空のものがあれば、その名前を示すエラーを返す。
func Require(names ...string) (map[string]string, error) {
	values := make(map[string]string, len(names))
	for _, name := range names {
		value := os.Getenv(name)
		if value == "" {
			return nil, fmt.Errorf("%s is not set", name)
		}
		values[name] = value
	}
	return values, nil
}
