package quality

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yabuki-shodai/yabuki-chain/internal/account"
	"github.com/yabuki-shodai/yabuki-chain/internal/localnet"
	"github.com/yabuki-shodai/yabuki-chain/internal/node"
	"github.com/yabuki-shodai/yabuki-chain/internal/rpc"
	"github.com/yabuki-shodai/yabuki-chain/internal/storage"
)

type noPeers struct{}

func (noPeers) Peers() []string { return nil }

// 合成した Genesis と一時 DB を共有し、ハンドラごとに流量制限を独立させる。
func fixture(t testing.TB) (func() http.Handler, string) {
	t.Helper()
	dir := t.TempDir()
	if err := localnet.Init(dir); err != nil {
		t.Fatal(err)
	}
	c, err := localnet.Load(filepath.Join(dir, "public"), filepath.Join(dir, "node1"), 1)
	if err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(filepath.Join(dir, "test.db"), c.Genesis)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	n, err := node.New(c.Genesis, store, c.Validator, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return func() http.Handler { return rpc.New(c.Genesis, store, n, noPeers{}) }, c.Genesis.AdminAddress
}

func invoke(h http.Handler, body []byte) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/rpc", bytes.NewReader(body)))
	return w
}

func FuzzRPC(f *testing.F) {
	newHandler, _ := fixture(f)
	for _, seed := range []string{
		`{"jsonrpc":"2.0","method":"getChainInfo","id":1}`,
		`{"jsonrpc":"2.0","method":"getValidators"}`,
		`{"jsonrpc":"2.0","method":"sendTransaction","params":{"transaction":{}},"id":"a"}`,
		`[{"jsonrpc":"2.0","method":"getBlockByHeight","params":{"height":0},"id":0},null]`,
		`{"id":1,"id":2}`, `[`, ``,
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, body []byte) {
		resp := invoke(newHandler(), body)
		if len(body) > 64<<10 && resp.Code != http.StatusRequestEntityTooLarge {
			t.Fatal("要求サイズ上限を超えました")
		}
		if resp.Code == http.StatusNoContent {
			if resp.Body.Len() != 0 || !json.Valid(body) {
				t.Fatal("通知の処理が不正です")
			}
			return
		}
		if resp.Code != http.StatusOK && resp.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("予期しないステータス %d", resp.Code)
		}
		type reply struct {
			JSONRPC string
			ID      json.RawMessage
			Result  json.RawMessage
			Error   json.RawMessage
		}
		var replies []reply
		if json.Unmarshal(resp.Body.Bytes(), &replies) != nil {
			replies = make([]reply, 1)
			if err := json.Unmarshal(resp.Body.Bytes(), &replies[0]); err != nil {
				t.Fatal(err)
			}
		}
		if len(replies) == 0 || len(replies) > 16 {
			t.Fatal("応答数が不正です")
		}
		for _, r := range replies {
			if r.JSONRPC != "2.0" || r.ID == nil || (r.Result == nil) == (r.Error == nil) {
				t.Fatal("JSON-RPC 応答形式が不正です")
			}
		}
	})
}

// 読み込みを停止して同時要求枠を埋める。処理速度やスリープに依存しない。
type blockedBody struct {
	ready   chan<- struct{}
	release <-chan struct{}
	*strings.Reader
}

func (b *blockedBody) Read(p []byte) (int, error) {
	if b.ready != nil {
		b.ready <- struct{}{}
		b.ready = nil
		<-b.release
	}
	return b.Reader.Read(p)
}

func TestConcurrentLimit(t *testing.T) {
	newHandler, _ := fixture(t)
	h := newHandler()
	const body = `{"jsonrpc":"2.0","method":"getBlockHeight","id":1}`
	ready, release, done := make(chan struct{}, 8), make(chan struct{}), make(chan int, 8)
	for range 8 {
		go func() {
			req := httptest.NewRequest(http.MethodPost, "/rpc", &blockedBody{ready, release, strings.NewReader(body)})
			resp := httptest.NewRecorder()
			h.ServeHTTP(resp, req)
			done <- resp.Code
		}()
	}
	timeout := time.After(5 * time.Second)
	for range 8 {
		select {
		case <-ready:
		case <-timeout:
			close(release)
			t.Fatal("8件の受付を確認できません")
		}
	}
	resp := invoke(h, []byte(body))
	close(release)
	for range 8 {
		if code := <-done; code != 200 {
			t.Errorf("先行要求が失敗しました %d", code)
		}
	}
	if resp.Code != 429 || !strings.Contains(resp.Body.String(), `"code":-32029`) || invoke(h, []byte(body)).Code != 200 {
		t.Fatal("同時要求の制限または枠の解放が不正です")
	}
}

// 共通 DB への並列読み取りを計測する。429 の応答速度を混ぜないため
// 各ワーカーは100要求ごとにハンドラを交換し、正しい残高を毎回確認する。
func BenchmarkParallelBalance(b *testing.B) {
	newHandler, addr := fixture(b)
	body := []byte(fmt.Sprintf(`{"jsonrpc":"2.0","method":"getBalance","params":{"address":%q},"id":1}`, addr))
	want := []byte(fmt.Sprintf(`"result":%d`, account.TotalSupply))
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		var h http.Handler
		for i := 0; pb.Next(); i++ {
			if i%100 == 0 {
				h = newHandler()
			}
			resp := invoke(h, body)
			if resp.Code != 200 || !bytes.Contains(resp.Body.Bytes(), want) {
				b.Error("残高の取得に失敗しました")
				return
			}
		}
	})
}
