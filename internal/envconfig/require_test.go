package envconfig_test

import (
	"reflect"
	"testing"

	"discord-minecraft-server/internal/envconfig"
)

type requireResult struct {
	Values map[string]string
	Err    string
}

// 条件: 必須の環境変数がすべてある／1 つ欠けている
// 内容: すべてあれば名前と値の組を返し、欠けていれば最初に欠けた名前を示すエラーを返す
func TestRequire_Envs_ReturnsValuesOrMissingName(t *testing.T) {
	cases := []struct {
		name string
		set  map[string]string
		want requireResult
	}{
		{"すべてある", map[string]string{"ENV_A": "a", "ENV_B": "b"}, requireResult{Values: map[string]string{"ENV_A": "a", "ENV_B": "b"}}},
		{"ENV_B が空", map[string]string{"ENV_A": "a", "ENV_B": ""}, requireResult{Err: "ENV_B is not set"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for name, value := range tc.set {
				t.Setenv(name, value)
			}

			values, err := envconfig.Require("ENV_A", "ENV_B")

			got := requireResult{Values: values}
			if err != nil {
				got.Err = err.Error()
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}
