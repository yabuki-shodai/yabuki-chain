package config

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const sample = "../../configs/genesis.json"

func sampleGenesis(t *testing.T) Genesis {
	t.Helper()
	g, err := LoadGenesis(sample)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestParseGenesis(t *testing.T) {
	want := sampleGenesis(t)
	want.Timestamp = 0
	want.Validators[0], want.Validators[2] = want.Validators[2], want.Validators[0]
	// map から項目名順の JSON を作り、公開鍵の配列順と時刻0を維持することを確認する。
	fields := map[string]any{
		"validators": want.Validators, "chain_id": want.ChainID, "version": want.Version,
		"admin_address": want.AdminAddress, "timestamp": want.Timestamp,
	}
	data, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	padded := append(data, bytes.Repeat([]byte(" "), maxGenesisSize-len(data))...)
	got, err := ParseGenesis(padded)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("読込結果が一致しません %v %v", got, err)
	}
	for _, key := range []string{"version", "chain_id", "timestamp", "admin_address", "validators"} {
		original := fields[key]
		delete(fields, key)
		for _, label := range []string{"欠落", "null"} {
			raw, err := json.Marshal(fields)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ParseGenesis(raw); err == nil {
				t.Errorf("%s の %s を受理しました", key, label)
			}
			fields[key] = nil
		}
		fields[key] = original
	}
}

func TestInvalidGenesis(t *testing.T) {
	g := sampleGenesis(t)
	encoded, err := json.Marshal(g)
	if err != nil {
		t.Fatal(err)
	}
	raw := string(encoded)
	for _, input := range []string{
		"", "null", "[]", raw[:len(raw)-1], raw + "{}", raw + "!",
		`{"extra":0,` + raw[1:], `{"timestamp":0,` + raw[1:],
		`{"\u0076ersion":1,` + raw[1:],
		strings.Replace(raw, "chain_id", "CHAIN_ID", 1),
		strings.Replace(raw, `"version":1`, `"version":"1"`, 1),
	} {
		if _, err := ParseGenesis([]byte(input)); err == nil {
			t.Errorf("不正な JSON を受理しました %s", input)
		}
	}
	for _, change := range []func(*Genesis){
		func(g *Genesis) { g.Version = 2 },
		func(g *Genesis) { g.ChainID = "" },
		func(g *Genesis) { g.Timestamp = -1 },
		func(g *Genesis) { g.AdminAddress = g.Validators[0] },
		func(g *Genesis) { g.Validators = g.Validators[:2] },
		func(g *Genesis) { g.Validators = append(g.Validators, strings.Repeat("a", 64)) },
		func(g *Genesis) { g.Validators[2] = g.Validators[0] },
		func(g *Genesis) { g.Validators[1] = strings.Repeat("B", 64) },
		func(g *Genesis) { g.Validators[0] = strings.Repeat("a", 63) },
	} {
		bad := sampleGenesis(t)
		change(&bad)
		if bad.Validate() == nil {
			t.Errorf("不正な設定を受理しました %v", bad)
		}
	}
}

func TestLoadGenesisErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "genesis.json")
	if _, err := LoadGenesis(path); err == nil {
		t.Fatal("ファイルがないのに成功しました")
	}
	data, err := json.Marshal(sampleGenesis(t))
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, bytes.Repeat([]byte(" "), maxGenesisSize+1-len(data))...)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadGenesis(path); err == nil {
		t.Fatal("サイズ上限を超えるファイルを受理しました")
	}
}
