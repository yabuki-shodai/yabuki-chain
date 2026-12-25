// Package config はチェーンの起動設定を読み込み、検証する。
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"

	"github.com/yabuki-shodai/yabuki-chain/internal/crypto"
)

const maxGenesisSize = 64 << 10

// Genesis の Validators はブロック高1からの提案順で保持する。
type Genesis struct {
	Version      uint64   `json:"version"`
	ChainID      string   `json:"chain_id"`
	Timestamp    int64    `json:"timestamp"`
	AdminAddress string   `json:"admin_address"`
	Validators   []string `json:"validators"`
}

func (g Genesis) Validate() error {
	switch {
	case g.Version != 1:
		return errors.New("Genesis の version は 1 が必要です")
	case !crypto.ValidChainID(g.ChainID):
		return errors.New("Genesis の chain_id が不正です")
	case g.Timestamp < 0:
		return errors.New("Genesis の timestamp は0以上の整数が必要です")
	case !crypto.ValidAddress(g.AdminAddress):
		return errors.New("Genesis の admin_address が不正です")
	case len(g.Validators) != 3:
		return errors.New("Genesis には3名のバリデータが必要です")
	}
	for i, key := range g.Validators {
		if !crypto.ValidPublicKey(key) || slices.Contains(g.Validators[:i], key) {
			return fmt.Errorf("Genesis の validators[%d] が不正または重複しています", i)
		}
	}
	return nil
}

func LoadGenesis(path string) (Genesis, error) {
	f, err := os.Open(path)
	if err != nil {
		return Genesis{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxGenesisSize+1))
	if err != nil {
		return Genesis{}, err
	}
	return ParseGenesis(data)
}

// ParseGenesis は必須項目を厳密に1回ずつ読み取り、未知の項目や末尾データを拒否する。
func ParseGenesis(data []byte) (Genesis, error) {
	if len(data) > maxGenesisSize {
		return Genesis{}, errors.New("Genesis 設定が64 KiBを超えています")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if start, err := dec.Token(); err != nil || start != json.Delim('{') {
		return Genesis{}, errors.New("Genesis 設定には JSON オブジェクトが必要です")
	}
	// null は Go の数値を変更しないため、0 が有効な時刻のみ負値から始める。
	g := Genesis{Timestamp: -1}
	remaining := map[string]any{
		"version":       &g.Version,
		"chain_id":      &g.ChainID,
		"timestamp":     &g.Timestamp,
		"admin_address": &g.AdminAddress,
		"validators":    &g.Validators,
	}
	for dec.More() {
		token, err := dec.Token()
		if err != nil {
			return Genesis{}, err
		}
		key, _ := token.(string)
		dest, ok := remaining[key]
		if !ok {
			return Genesis{}, fmt.Errorf("Genesis に未知または重複した項目 %q があります", key)
		}
		if err := dec.Decode(dest); err != nil {
			return Genesis{}, fmt.Errorf("Genesis の %s を読み込めません: %w", key, err)
		}
		delete(remaining, key)
	}
	if _, err := dec.Token(); err != nil {
		return Genesis{}, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return Genesis{}, errors.New("Genesis 設定の末尾に余分なデータがあります")
	}
	if len(remaining) != 0 {
		return Genesis{}, errors.New("Genesis 設定に必須項目が不足しています")
	}
	if err := g.Validate(); err != nil {
		return Genesis{}, err
	}
	return g, nil
}
