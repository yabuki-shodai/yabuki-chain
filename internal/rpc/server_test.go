package rpc

import (
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yabuki-shodai/yabuki-chain/internal/blockchain"
	"github.com/yabuki-shodai/yabuki-chain/internal/config"
	"github.com/yabuki-shodai/yabuki-chain/internal/crypto"
	"github.com/yabuki-shodai/yabuki-chain/internal/node"
	"github.com/yabuki-shodai/yabuki-chain/internal/storage"
	"github.com/yabuki-shodai/yabuki-chain/internal/transaction"
)

type peers []string

func (p peers) Peers() []string { return p }

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func setup(t *testing.T) (http.Handler, config.Genesis, []transaction.Transaction, string) {
	t.Helper()
	g := config.Genesis{Version: 1, ChainID: "rpc-test"}
	var keys []ed25519.PrivateKey
	for range 3 {
		_, k, err := crypto.GenerateKey()
		check(t, err)
		pub, err := crypto.PublicKey(k)
		check(t, err)
		g.Validators = append(g.Validators, pub)
		keys = append(keys, k)
	}
	admin, err := crypto.Address(g.Validators[0])
	check(t, err)
	g.AdminAddress = admin
	store, err := storage.Open(filepath.Join(t.TempDir(), "rpc.db"), g)
	check(t, err)
	t.Cleanup(func() { check(t, store.Close()) })
	first, state, err := store.Snapshot()
	check(t, err)
	var txs []transaction.Transaction
	for i := range 3 {
		tx, err := transaction.New(keys[0], g.ChainID, admin, 1, transaction.MinFee, uint64(i))
		check(t, err)
		txs = append(txs, tx)
	}
	b, err := blockchain.Build(g, first, state, 5, txs[:2], keys[0])
	check(t, err)
	for _, k := range keys {
		check(t, b.Approve(k))
	}
	check(t, store.Append(b))
	n, err := node.New(g, store, keys[0], 5*time.Second)
	check(t, err)
	return New(g, store, n, peers{"peer"}), g, txs, b.Hash
}

func post(h http.Handler, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/rpc", strings.NewReader(body)))
	return w
}

type reply struct {
	ID     json.RawMessage `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *rpcError       `json:"error"`
}

func TestMethods(t *testing.T) {
	h, g, txs, hash := setup(t)
	call := func(method string, params any, code int) string {
		t.Helper()
		body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": method, "params": params, "id": "test"})
		check(t, err)
		w := post(h, string(body))
		var r reply
		check(t, json.Unmarshal(w.Body.Bytes(), &r))
		if string(r.ID) != `"test"` || (code == 0 && (r.Error != nil || r.Result == nil)) ||
			(code != 0 && (r.Error == nil || r.Error.Code != code || r.Result != nil)) {
			t.Fatalf("%s の応答エラー %s", method, w.Body.String())
		}
		return string(r.Result)
	}
	p := map[string]any{}
	admin := map[string]any{"address": g.AdminAddress}
	unknown := map[string]any{"address": "ybk" + strings.Repeat("0", 64)}
	if call("getBlockHeight", p, 0) != "1" || call("getNonce", admin, 0) != "2" ||
		call("getBalance", admin, 0) != "2100000000000000" || call("getBalance", unknown, 0) != "0" ||
		call("getNonce", unknown, 0) != "0" || call("getPeers", p, 0) != `["peer"]` ||
		!strings.Contains(call("getValidators", p, 0), g.Validators[1]) {
		t.Fatal("照会結果が不正です")
	}
	if call("getBlockByHeight", map[string]any{"height": 1}, 0) != call("getBlockByHash", map[string]any{"hash": hash}, 0) {
		t.Fatal("高さとハッシュによる検索が不一致です")
	}
	if !strings.Contains(call("getTransaction", map[string]any{"hash": txs[0].Hash}, 0), txs[0].Hash) {
		t.Fatal("取引が不一致です")
	}
	for i := range 2 {
		var page storage.Page
		data := call("getTransactions", map[string]any{"offset": i, "limit": 1, "address": g.AdminAddress}, 0)
		check(t, json.Unmarshal([]byte(data), &page))
		if len(page.Items) != 1 || page.Items[0].Transaction != txs[1-i] || page.More != (i == 0) {
			t.Fatal("自己送金履歴の重複、並び順または続きが不正です")
		}
	}
	if call("getTransactions", unknown, 0) != `{"items":[],"more":false}` {
		t.Fatal("空の履歴が不正です")
	}
	send := map[string]any{"transaction": txs[2]}
	if call("sendTransaction", send, 0) != fmt.Sprintf("%q", txs[2].Hash) {
		t.Fatal("送金 ID が不正です")
	}
	call("sendTransaction", send, -32010)
	var info chainInfo
	check(t, json.Unmarshal([]byte(call("getChainInfo", p, 0)), &info))
	if info.TPS != 0.4 || info.BlockInterval != 5 || info.PendingCount != 1 || info.PeerCount != 1 || info.Hash != hash {
		t.Fatal("統計が不正です")
	}
	call("getBlockByHeight", map[string]any{"height": 3}, -32004)
	call("getBlockByHeight", map[string]any{"height": -1}, -32602)
	call("getTransactions", map[string]any{"limit": 101}, -32602)
	call("sendTransaction", map[string]any{"private_key": "dummy"}, -32602)
	call("getNonce", map[string]any{"address": "bad"}, -32602)
	call("bad", p, -32601)
}

func TestProtocol(t *testing.T) {
	h, _, _, _ := setup(t)
	for data, code := range map[string]int{
		"{": -32700, `[]`: -32600, `null`: -32600, `{"jsonrpc":"1.0","method":"x"}`: -32600,
		`{"jsonrpc":"2.0","method":"x","id":true}`:                 -32600,
		`{"jsonrpc":"2.0","id":1,"id":2,"method":"x"}`:             -32600,
		`{"jsonrpc":"2.0","method":"getNonce","id":1,"params":[]}`: -32602,
		"[" + strings.Repeat("1,", maxBatch) + "1]":                -32600,
	} {
		var r reply
		w := post(h, data)
		check(t, json.Unmarshal(w.Body.Bytes(), &r))
		if r.Error == nil || r.Error.Code != code {
			t.Fatalf("%s のコードが不正です", data)
		}
	}
	const note = `{"jsonrpc":"2.0","method":"getPeers"}`
	if post(h, note).Code != 204 || post(h, "["+note+"]").Code != 204 {
		t.Fatal("通知に応答しました")
	}
	w := post(h, "["+note+`,{"jsonrpc":"2.0","method":"getBlockHeight","id":9007199254740993},null]`)
	var batch []reply
	check(t, json.Unmarshal(w.Body.Bytes(), &batch))
	if len(batch) != 2 || string(batch[0].ID) != "9007199254740993" || batch[1].Error == nil {
		t.Fatal("バッチ応答が不正です")
	}
	if post(h, strings.Repeat("x", maxBody+1)).Code != 413 {
		t.Fatal("サイズ制限がありません")
	}
	s := h.(*server)
	s.window = time.Now()
	s.calls = maxCalls
	if post(h, note).Code != 429 {
		t.Fatal("レート制限がありません")
	}
}
