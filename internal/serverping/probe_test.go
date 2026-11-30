package serverping_test

import (
	"context"
	"errors"
	"testing"

	"discord-minecraft-server/internal/lifecycle"
	"discord-minecraft-server/internal/serverping"
	"discord-minecraft-server/test/mcfake"
)

const localAddr = "127.0.0.1:0"

// 条件: サーバが Server List Ping に 2/20 人と応答する
// 内容: 接続中の人数と最大人数を返す
func TestProbe_ServerResponds_ReturnsPlayers(t *testing.T) {
	server, err := mcfake.Listen(localAddr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { server.Close() })
	server.SetPlayers(2, 20)

	players, err := serverping.NewProbe(serverping.ProbeTimeout).Probe(context.Background(), server.Addr())

	if err != nil {
		t.Fatal(err)
	}
	if want := (lifecycle.Players{Online: 2, Max: 20}); players != want {
		t.Errorf("got %+v, want %+v", players, want)
	}
}

// 条件: 接続先で何も待ち受けていない
// 内容: ErrServerNotReady を返す
func TestProbe_NothingListening_ReturnsErrServerNotReady(t *testing.T) {
	server, err := mcfake.Listen(localAddr)
	if err != nil {
		t.Fatal(err)
	}
	closedAddr := server.Addr()
	server.Close()

	_, err = serverping.NewProbe(serverping.ProbeTimeout).Probe(context.Background(), closedAddr)

	if !errors.Is(err, lifecycle.ErrServerNotReady) {
		t.Errorf("err = %v, want ErrServerNotReady", err)
	}
}
