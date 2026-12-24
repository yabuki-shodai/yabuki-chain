// Package localnet はローカル3ノード用の公開設定と各ノード専用の鍵を管理する。
package localnet

import (
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/yabuki-shodai/yabuki-chain/internal/config"
	"github.com/yabuki-shodai/yabuki-chain/internal/crypto"
	"github.com/yabuki-shodai/yabuki-chain/internal/transaction"
)

const oneYBK = 100_000_000

type Config struct {
	Genesis   config.Genesis
	Peers     []string
	Validator ed25519.PrivateKey
	Identity  ed25519.PrivateKey
}

// Init は空の専用ディレクトリだけを初期化する。途中で失敗した場合も
// 次回は検証だけを行い、鍵や既存の DB を別のチェーンと混在させない。
func Init(root string) error {
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	dirs := []string{"public", "admin", "node1", "node2", "node3"}
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	existing := false
	for _, entry := range entries {
		if !slices.Contains(dirs, entry.Name()) {
			existing = true
			continue
		}
		if !entry.IsDir() {
			return fmt.Errorf("%s は専用ディレクトリではありません", entry.Name())
		}
		files, err := os.ReadDir(filepath.Join(root, entry.Name()))
		if err != nil {
			return err
		}
		existing = existing || len(files) > 0
	}
	if existing {
		return verify(root)
	}
	for _, dir := range dirs {
		if err := os.MkdirAll(filepath.Join(root, dir), 0700); err != nil {
			return err
		}
	}
	admin, pub, err := generate(filepath.Join(root, "admin", "admin.key"))
	if err != nil {
		return err
	}
	address, err := crypto.Address(pub)
	if err != nil {
		return err
	}
	g := config.Genesis{Version: 1, Timestamp: time.Now().Unix(), AdminAddress: address}
	var peers []string
	for i := 1; i <= 3; i++ {
		dir := filepath.Join(root, fmt.Sprintf("node%d", i))
		_, validator, err := generate(filepath.Join(dir, "validator.key"))
		if err != nil {
			return err
		}
		_, peer, err := generate(filepath.Join(dir, "identity.key"))
		if err != nil {
			return err
		}
		g.Validators = append(g.Validators, validator)
		peers = append(peers, peer)
	}
	g.ChainID = chainID(g, peers)
	tx, err := demo(g, admin)
	if err != nil {
		return err
	}
	for name, value := range map[string]any{"genesis.json": g, "peers.json": peers, "demo.json": tx} {
		data, err := json.MarshalIndent(value, "", "  ")
		if err != nil {
			return err
		}
		if err := create(filepath.Join(root, "public", name), append(data, '\n'), 0644); err != nil {
			return err
		}
	}
	return verify(root)
}

func create(path string, data []byte, mode os.FileMode) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return errors.Join(err, f.Close())
}

func generate(path string) (ed25519.PrivateKey, string, error) {
	pub, key, err := crypto.GenerateKey()
	if err != nil {
		return nil, "", err
	}
	return key, hex.EncodeToString(pub), create(path, key, 0600)
}

func readKey(path string) (ed25519.PrivateKey, string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, "", err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() != ed25519.PrivateKeySize {
		return nil, "", fmt.Errorf("%s の鍵形式またはアクセス権が不正です", path)
	}
	key, err := os.ReadFile(path)
	if err != nil {
		return nil, "", err
	}
	pub, err := crypto.PublicKey(key)
	return key, pub, err
}

// ランダム生成した公開鍵と時刻を含め、別の環境からの設定の混入を検出する。
func chainID(g config.Genesis, peers []string) string {
	fields := []string{crypto.Uint(uint64(g.Timestamp)), g.AdminAddress}
	fields = append(fields, g.Validators...)
	fields = append(fields, peers...)
	return "local-" + crypto.Hash("localnet", fields...)[:32]
}

func demo(g config.Genesis, admin ed25519.PrivateKey) (transaction.Transaction, error) {
	to, err := crypto.Address(g.Validators[0])
	if err != nil {
		return transaction.Transaction{}, err
	}
	return transaction.New(admin, g.ChainID, to, oneYBK, transaction.MinFee, 0)
}

func verify(root string) error {
	public := filepath.Join(root, "public")
	var g config.Genesis
	for i := 1; i <= 3; i++ {
		c, err := Load(public, filepath.Join(root, fmt.Sprintf("node%d", i)), i)
		if err != nil {
			return err
		}
		g = c.Genesis
	}
	key, pub, err := readKey(filepath.Join(root, "admin", "admin.key"))
	if err != nil {
		return err
	}
	addr, err := crypto.Address(pub)
	if err != nil || addr != g.AdminAddress {
		return errors.New("管理者鍵が Genesis と一致しません")
	}
	tx, err := demo(g, key)
	if err != nil {
		return err
	}
	want, err := json.MarshalIndent(tx, "", "  ")
	if err != nil {
		return err
	}
	data, err := os.ReadFile(filepath.Join(public, "demo.json"))
	if err != nil {
		return err
	}
	if !bytes.Equal(data, append(want, '\n')) {
		return errors.New("デモ取引が生成時の内容と一致しません")
	}
	return nil
}

// Load は公開設定と指定された1台の専用ディレクトリだけを参照する。
func Load(publicDir, nodeDir string, index int) (Config, error) {
	if index < 1 || index > 3 {
		return Config{}, errors.New("ノード番号は1〜3で指定してください")
	}
	g, err := config.LoadGenesis(filepath.Join(publicDir, "genesis.json"))
	if err != nil {
		return Config{}, err
	}
	data, err := os.ReadFile(filepath.Join(publicDir, "peers.json"))
	if err != nil {
		return Config{}, err
	}
	var peers []string
	if err := json.Unmarshal(data, &peers); err != nil {
		return Config{}, err
	}
	if len(peers) != 3 || g.ChainID != chainID(g, peers) {
		return Config{}, errors.New("ピア一覧と Genesis が整合しません")
	}
	for i, peer := range peers {
		if !crypto.ValidPublicKey(peer) || slices.Contains(peers[:i], peer) || slices.Contains(g.Validators, peer) {
			return Config{}, errors.New("P2P 公開鍵が不正または重複しています")
		}
	}
	validator, pub, err := readKey(filepath.Join(nodeDir, "validator.key"))
	if err != nil {
		return Config{}, err
	}
	if pub != g.Validators[index-1] {
		return Config{}, errors.New("バリデータ鍵が Genesis と一致しません")
	}
	identity, peer, err := readKey(filepath.Join(nodeDir, "identity.key"))
	if err != nil {
		return Config{}, err
	}
	if peer != peers[index-1] {
		return Config{}, errors.New("P2P 鍵がピア一覧と一致しません")
	}
	return Config{Genesis: g, Peers: peers, Validator: validator, Identity: identity}, nil
}
