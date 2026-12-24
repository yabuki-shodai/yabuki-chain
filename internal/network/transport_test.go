package network

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"net"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p/core/peer"

	"github.com/yabuki-shodai/yabuki-chain/internal/crypto"
)

type endpoint struct {
	key        ed25519.PrivateKey
	id, listen string
}

func fixture(t *testing.T) endpoint {
	t.Helper()
	return bindFixture(t, "tcp4", "127.0.0.1:0", "/ip4/127.0.0.1")
}

func bindFixture(t *testing.T, family, address, prefix string) endpoint {
	t.Helper()
	pub, key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	id, err := ID(key)
	if err != nil {
		t.Fatal(err)
	}
	if decoded, err := PublicID(hex.EncodeToString(pub)); err != nil || decoded != id {
		t.Fatalf("公開鍵から求めたピア ID が一致しません %v", err)
	}
	listener, err := net.Listen(family, address)
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	return endpoint{key, id, prefix + "/tcp/" + strconv.Itoa(port)}
}

func TestIPv6(t *testing.T) {
	a := bindFixture(t, "tcp6", "[::1]:0", "/ip6/::1")
	b := bindFixture(t, "tcp6", "[::1]:0", "/ip6/::1")
	c := bindFixture(t, "tcp6", "[::1]:0", "/ip6/::1")
	hash := crypto.Hash("genesis")
	echo := func(_ string, data []byte) ([]byte, error) { return data, nil }
	client := a.start(t, hash, echo, b.seed(), c.seed())
	b.start(t, hash, echo, a.seed(), c.seed())
	awaitPeer(t, client, b.id, true)
	data, err := client.Call(context.Background(), b.id, []byte("IPv6"))
	if err != nil || string(data) != "IPv6" {
		t.Fatalf("IPv6 通信に失敗しました %v", err)
	}
}

func (e endpoint) seed() string { return e.listen + "/p2p/" + e.id }

func (e endpoint) start(t *testing.T, hash string, handle Handler, seeds ...string) *Transport {
	t.Helper()
	tr, err := New(context.Background(), e.key, e.listen, seeds, hash, handle)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := tr.Close(); err != nil {
			t.Error(err)
		}
	})
	return tr
}

func TestConfiguration(t *testing.T) {
	a, b, c := fixture(t), fixture(t), fixture(t)
	if _, err := ID(nil); err == nil {
		t.Fatal("不正な秘密鍵を受理しました")
	}
	if _, err := PublicID("bad"); err == nil {
		t.Fatal("不正な公開鍵を受理しました")
	}
	for _, seeds := range [][]string{
		{b.seed()}, {b.seed(), b.seed()}, {a.seed(), b.seed()}, {b.seed(), "bad"},
		{b.seed(), "/p2p/" + c.id}, {b.seed(), "/ip4/127.0.0.1/tcp/0/p2p/" + c.id},
		{b.seed(), strings.Replace(c.seed(), "/tcp/", "/udp/", 1)},
	} {
		if _, _, err := parseSeeds(a.id, seeds); err == nil {
			t.Errorf("無効なシードを受理しました %v", seeds)
		}
	}
	for _, listen := range []string{"", "/udp/4001", "/ip4/0.0.0.0/udp/4001"} {
		if _, err := New(context.Background(), a.key, listen, []string{b.seed(), c.seed()}, crypto.Hash("genesis"),
			func(string, []byte) ([]byte, error) { return nil, nil }); err == nil {
			t.Errorf("無効な待受先を受理しました %s", listen)
		}
	}
}

func TestReadMessageLimit(t *testing.T) {
	input := bytes.NewReader(make([]byte, MaxMessageSize+100))
	if _, err := readMessage(input); err == nil || input.Len() != 99 {
		t.Fatal("受信上限を超えるメッセージを遮断できませんでした")
	}
}

func awaitPeer(t *testing.T, tr *Transport, id string, connected bool) {
	t.Helper()
	until := time.Now().Add(15 * time.Second)
	for slices.Contains(tr.Peers(), id) != connected {
		if time.Now().After(until) {
			t.Fatalf("ピアの状態が変わりません %s %v", id, tr.Peers())
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func TestTransport(t *testing.T) {
	ctx := context.Background()
	a, b, c, stranger := fixture(t), fixture(t), fixture(t), fixture(t)
	hash := crypto.Hash("genesis")
	echo := func(_ string, data []byte) ([]byte, error) { return data, nil }
	handle := func(sender string, data []byte) ([]byte, error) {
		if sender != a.id || bytes.Equal(data, []byte("reject")) {
			return nil, errors.New("拒否")
		}
		if bytes.Equal(data, []byte("oversize")) {
			return make([]byte, MaxMessageSize+1), nil
		}
		return data, nil
	}
	dns := strings.Replace(b.seed(), "/ip4/127.0.0.1", "/dns4/localhost", 1)
	client := a.start(t, hash, echo, dns, c.seed())
	server := b.start(t, hash, handle, a.seed(), c.seed())
	awaitPeer(t, client, b.id, true)
	awaitPeer(t, server, a.id, true)
	assertEcho := func(data []byte) {
		t.Helper()
		got, err := client.Call(ctx, b.id, data)
		if err != nil || !bytes.Equal(data, got) {
			t.Fatalf("往復の結果が一致しません %d %v", len(got), err)
		}
	}
	assertEcho(bytes.Repeat([]byte{1}, MaxMessageSize))
	for _, data := range [][]byte{[]byte("reject"), []byte("oversize"), make([]byte, MaxMessageSize+1)} {
		if _, err := client.Call(ctx, b.id, data); err == nil {
			t.Error("拒否すべき要求または応答が通りました")
		}
	}
	if _, err := client.Call(ctx, stranger.id, nil); err == nil {
		t.Fatal("未登録の相手へ送信できました")
	}
	other := c.start(t, crypto.Hash("other"), echo, a.seed(), b.seed())
	awaitPeer(t, other, a.id, true)
	if _, err := other.Call(ctx, a.id, []byte("wrong genesis")); err == nil {
		t.Fatal("別の Genesis の通信が通りました")
	}
	// 登録されていない鍵のノードから、正しいプロトコルで接続を試みる。
	unknown := stranger.start(t, hash, echo, a.seed(), b.seed())
	target, err := peer.AddrInfoFromString(a.seed())
	if err != nil {
		t.Fatal(err)
	}
	dial, cancel := context.WithTimeout(ctx, 3*time.Second)
	err = unknown.host.Connect(dial, *target)
	cancel()
	if err == nil {
		if _, err := unknown.Call(ctx, a.id, []byte("unregistered")); err == nil {
			t.Fatal("未登録の接続元から通信できました")
		}
	}
	if err := server.Close(); err != nil {
		t.Fatal(err)
	}
	awaitPeer(t, client, b.id, false)
	b.start(t, hash, handle, a.seed(), c.seed())
	awaitPeer(t, client, b.id, true)
	assertEcho([]byte("restart"))
}

func TestConcurrencyAndCancellation(t *testing.T) {
	a, b, c := fixture(t), fixture(t), fixture(t)
	hash := crypto.Hash("genesis")
	entered := make(chan struct{}, maxHandlers)
	release := make(chan struct{})
	defer close(release)
	wait := func(_ string, data []byte) ([]byte, error) {
		entered <- struct{}{}
		<-release
		return data, nil
	}
	client := a.start(t, hash, wait, b.seed(), c.seed())
	b.start(t, hash, wait, a.seed(), c.seed())
	awaitPeer(t, client, b.id, true)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, maxHandlers)
	for range maxHandlers {
		go func() {
			_, err := client.Call(ctx, b.id, []byte("wait"))
			done <- err
		}()
	}
	timeout := time.After(3 * time.Second)
	for range maxHandlers {
		select {
		case <-entered:
		case err := <-done:
			t.Fatalf("上限以内の要求が失敗しました %v", err)
		case <-timeout:
			t.Fatal("ハンドラが起動しません")
		}
	}
	if _, err := client.Call(ctx, b.id, []byte("overflow")); err == nil || len(entered) != 0 {
		t.Fatal("上限を超えてハンドラが起動しました")
	}
	cancel()
	for range maxHandlers {
		select {
		case err := <-done:
			if err == nil {
				t.Fatal("キャンセルした要求が成功しました")
			}
		case <-timeout:
			t.Fatal("キャンセルで通信が中断されません")
		}
	}
}
