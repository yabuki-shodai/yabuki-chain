package localnet

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yabuki-shodai/yabuki-chain/internal/crypto"
	"github.com/yabuki-shodai/yabuki-chain/internal/transaction"
)

func TestInitAndLoad(t *testing.T) {
	root := t.TempDir()
	public := filepath.Join(root, "public")
	for _, dir := range []string{"public", "admin", "node1", "node2", "node3"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	start := time.Now().Unix()
	if err := Init(root); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 3; i++ {
		dir := filepath.Join(root, fmt.Sprintf("node%d", i))
		cfg, err := Load(public, dir, i)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Genesis.Timestamp < start || cfg.Genesis.Timestamp > time.Now().Unix() {
			t.Fatal("Genesis の時刻が生成時刻と一致しません")
		}
		pub, err := crypto.PublicKey(cfg.Validator)
		if err != nil || pub != cfg.Genesis.Validators[i-1] {
			t.Fatal("バリデータ鍵が一致しません")
		}
		peer, err := crypto.PublicKey(cfg.Identity)
		if err != nil || peer != cfg.Peers[i-1] || peer == pub {
			t.Fatal("P2P 鍵が一致しないか、署名鍵を兼用しています")
		}
		files, err := os.ReadDir(dir)
		if err != nil || len(files) != 2 {
			t.Fatal("ノード専用の鍵2個以外のファイルがあります")
		}
	}
	node := filepath.Join(root, "node1")
	for _, index := range []int{-1, 0, 2, 4} {
		if _, err := Load(public, node, index); err == nil {
			t.Fatal("ノード番号の誤りを検出できません")
		}
	}
	c, err := Load(public, node, 1)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(public, "demo.json"))
	if err != nil {
		t.Fatal(err)
	}
	var tx transaction.Transaction
	if err := json.Unmarshal(data, &tx); err != nil {
		t.Fatal(err)
	}
	to, err := crypto.Address(c.Genesis.Validators[0])
	if err != nil || tx.Validate(c.Genesis.ChainID) != nil || tx.To != to || tx.From != c.Genesis.AdminAddress ||
		tx.Amount != 100_000_000 || tx.Fee != transaction.MinFee || tx.Nonce != 0 {
		t.Fatal("デモ取引の内容または署名が不正です")
	}
	if err := os.WriteFile(filepath.Join(node, "chain.db"), []byte("db"), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "admin", "admin.key")
	before, err := os.Stat(path)
	if err != nil || before.Mode().Perm() != 0600 {
		t.Fatal("管理者鍵の権限が不正です")
	}
	if err := Init(root); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(path)
	if err != nil || !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) {
		t.Fatal("管理者鍵が書き換えられました")
	}
	other := t.TempDir()
	if err := Init(other); err != nil {
		t.Fatal(err)
	}
	second, err := Load(filepath.Join(other, "public"), filepath.Join(other, "node1"), 1)
	if err != nil || c.Genesis.ChainID == second.Genesis.ChainID {
		t.Fatal("独立した環境のチェーン ID が一致しています")
	}
}

func TestIncomplete(t *testing.T) {
	root := t.TempDir()
	node := filepath.Join(root, "node1")
	if err := os.Mkdir(node, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(node, "chain.db"), []byte("db"), 0600); err != nil {
		t.Fatal(err)
	}
	if Init(root) == nil {
		t.Fatal("DB だけ残る環境を初期化しました")
	}
	if _, err := os.Stat(filepath.Join(root, "admin")); !os.IsNotExist(err) {
		t.Fatal("管理者ディレクトリが新設されました")
	}
}

func TestInvalidFiles(t *testing.T) {
	for _, path := range []string{"public/genesis.json", "public/peers.json", "public/demo.json", "admin/admin.key", "node1/validator.key", "node3/identity.key"} {
		t.Run(path, func(t *testing.T) {
			root := t.TempDir()
			if err := Init(root); err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(root, path)
			if err := os.WriteFile(file, []byte("invalid"), 0600); err != nil {
				t.Fatal(err)
			}
			if Init(root) == nil {
				t.Fatal("既存ファイルの破損を検出できません")
			}
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
			if Init(root) == nil {
				t.Fatal("ファイルの欠落を検出できません")
			}
			if _, err := os.Stat(file); !os.IsNotExist(err) {
				t.Fatal("欠落したファイルが再生成されました")
			}
		})
	}
}
