package wallet

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yabuki-shodai/yabuki-chain/internal/block"
	"github.com/yabuki-shodai/yabuki-chain/internal/crypto"
	"github.com/yabuki-shodai/yabuki-chain/internal/transaction"
)

func makeWallet(t *testing.T) (string, string, []byte) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "wallet.key")
	addr, err := Generate(path)
	if err != nil {
		t.Fatal(err)
	}
	key, err := os.ReadFile(path)
	if err != nil || len(key) != ed25519.PrivateKeySize {
		t.Fatal("鍵の長さが不正です")
	}
	return path, addr, key
}

func TestWallet(t *testing.T) {
	path, addr, key := makeWallet(t)
	if _, err := Generate(path); err == nil {
		t.Fatal("既存の鍵を上書きしました")
	}
	if got, err := Address(path); err != nil || got != addr || !crypto.ValidAddress(addr) {
		t.Fatal("アドレスが一致しません")
	}
	link := path + ".link"
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if _, err := Address(link); err == nil {
		t.Fatal("シンボリックリンクを受理しました")
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Address(path); err == nil {
		t.Fatal("過剰なアクセス権を許可しました")
	}
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	key[0] ^= 1
	for _, bad := range [][]byte{key[:63], append(key, 0), key} {
		if err := os.WriteFile(path, bad, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Address(path); err == nil {
			t.Fatal("不正な秘密鍵を受理しました")
		}
	}
}

func TestParseAmount(t *testing.T) {
	for s, want := range map[string]uint64{
		"0": 0, "0.00000001": 1, "1": 100_000_000, "12.30": 1_230_000_000,
		"184467440737.09551615": math.MaxUint64,
	} {
		if got, err := ParseAmount(s); err != nil || got != want {
			t.Errorf("%q の変換結果が不正です %d %v", s, got, err)
		}
	}
	for _, s := range []string{"", "-1", "+1", " 1", "1 ", "1e2", "1.", ".5", "01", "1.000000000", "184467440737.09551616"} {
		if _, err := ParseAmount(s); err == nil {
			t.Errorf("不正な金額を受理しました %q", s)
		}
	}
}

func TestClient(t *testing.T) {
	path, from, key := makeWallet(t)
	to := "ybk" + strings.Repeat("a", 64)
	want, err := transaction.New(key, "test", to, 52, transaction.MinFee, 3)
	if err != nil {
		t.Fatal(err)
	}
	b := block.Block{Version: 1, Height: 0, StateRoot: crypto.Hash("state"), Hash: crypto.Hash("genesis"), TransactionsRoot: block.TransactionsRoot(nil)}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" {
			t.Error("RPC リクエストが不正です")
			return
		}
		for _, secret := range [][]byte{key, key[:ed25519.SeedSize]} {
			if bytes.Contains(body, secret) || bytes.Contains(body, []byte(hex.EncodeToString(secret))) ||
				bytes.Contains(body, []byte(base64.StdEncoding.EncodeToString(secret))) || bytes.Contains(body, []byte(path)) {
				t.Error("秘密鍵またはパスが送信されました")
				return
			}
		}
		var req struct {
			Method  string
			Params  json.RawMessage
			JSONRPC string
			ID      int
		}
		if json.Unmarshal(body, &req) != nil || req.ID != 1 || req.JSONRPC != "2.0" {
			t.Error("RPC 形式が不正です")
			return
		}
		var result any
		var params any
		switch req.Method {
		case "getChainInfo":
			params = struct{}{}
			result = map[string]any{"chain_id": "test", "min_fee": transaction.MinFee}
		case "getBalance", "getNonce":
			params = map[string]string{"address": from}
			result = 3
			if req.Method == "getBalance" {
				result = uint64(math.MaxUint64)
			}
		case "sendTransaction":
			params = map[string]transaction.Transaction{"transaction": want}
			result = want.Hash
		case "getBlockByHeight":
			params = map[string]int{"height": 0}
			result = b
		default:
			t.Error("未知の RPC メソッドです")
			return
		}
		expected, err := json.Marshal(params)
		if err != nil || !bytes.Equal(expected, req.Params) {
			t.Errorf("%s の引数が一致しません", req.Method)
		}
		if err := json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "result": result}); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	client := NewClient(server.URL)
	if got, err := client.Balance(from); err != nil || got != math.MaxUint64 {
		t.Fatalf("残高の取得に失敗しました %v", err)
	}
	if got, err := client.BlockByHeight(0); err != nil || got.Hash != b.Hash {
		t.Fatalf("ブロック取得に失敗しました %v", err)
	}
	if _, err := client.Send(path, "other", to, 52); err == nil {
		t.Fatal("異なるチェーンへの送信を受理しました")
	}
	if got, err := client.Send(path, "test", to, 52); err != nil || got != want.Hash {
		t.Fatalf("送金に失敗しました %v", err)
	}
}

func TestInvalidReply(t *testing.T) {
	addr := "ybk" + strings.Repeat("b", 64)
	for _, data := range []string{
		`{}`, `{"jsonrpc":"2.0","id":2,"result":1}`, `{"jsonrpc":"1.0","id":1,"result":1}`,
		`{"jsonrpc":"2.0","id":1,"result":null}`, `{"jsonrpc":"2.0","id":1,"result":-1}`,
		`{"jsonrpc":"2.0","id":1,"error":{"code":-32602,"message":"invalid params"}}`,
		`{"jsonrpc":"2.0","id":1,"error":null,"result":1}`, `{"jsonrpc":"2.0","id":1,"result":1}{}`,
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, data)
		}))
		if _, err := NewClient(server.URL).Balance(addr); err == nil {
			t.Errorf("不正な応答を受理しました %s", data)
		}
		server.Close()
	}
}
