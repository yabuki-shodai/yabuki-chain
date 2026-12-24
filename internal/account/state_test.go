package account

import (
	"crypto/ed25519"
	"maps"
	"math"
	"strings"
	"testing"

	"github.com/yabuki-shodai/yabuki-chain/internal/crypto"
	"github.com/yabuki-shodai/yabuki-chain/internal/transaction"
)

func TestInitialStateAndRoot(t *testing.T) {
	a := "ybk" + strings.Repeat("a", 64)
	b := "ybk" + strings.Repeat("b", 64)
	if _, err := New("invalid"); err == nil {
		t.Fatal("不正な管理アドレスを受理しました")
	}
	s, err := New(b)
	if err != nil || !maps.Equal(s, State{b: {Balance: 2_100_000_000_000_000}}) {
		t.Fatalf("初期状態が不正です %v %v", s, err)
	}
	s[a] = Account{Nonce: 1}
	want := crypto.Hash("state", a, "0", "1", b, "2100000000000000", "0")
	if s.Root() != want || (State{a: s[a], b: s[b]}).Root() != want {
		t.Fatal("状態ルートがアドレス順のハッシュと一致しません")
	}
}

func senderKey(t *testing.T) (ed25519.PrivateKey, string) {
	t.Helper()
	_, key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	pub, err := crypto.PublicKey(key)
	if err != nil {
		t.Fatal(err)
	}
	addr, err := crypto.Address(pub)
	if err != nil {
		t.Fatal(err)
	}
	return key, addr
}

func TestApply(t *testing.T) {
	key, from := senderKey(t)
	to := "ybk" + strings.Repeat("1", 64)
	admin := "ybk" + strings.Repeat("2", 64)
	const fee = transaction.MinFee
	for _, tc := range []struct {
		name, to, admin string
		want            State
	}{
		{"全額引落", to, admin, State{from: {Nonce: 1}, to: {Balance: 1}, admin: {Balance: fee}}},
		{"管理者から送金", to, from, State{from: {Balance: fee, Nonce: 1}, to: {Balance: 1}}},
		{"管理者へ送金", admin, admin, State{from: {Nonce: 1}, admin: {Balance: fee + 1}}},
		{"自己送金", from, admin, State{from: {Balance: 1, Nonce: 1}, admin: {Balance: fee}}},
		{"管理者の自己送金", from, from, State{from: {Balance: fee + 1, Nonce: 1}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := State{from: {Balance: fee + 1}}
			tx, err := transaction.New(key, "test", tc.to, 1, fee, 0)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.Apply(tx, "test", tc.admin); err != nil || !maps.Equal(s, tc.want) {
				t.Fatalf("送金後の状態が不正です %v %v", s, err)
			}
			if err := s.Apply(tx, "test", tc.admin); err == nil || !maps.Equal(s, tc.want) {
				t.Fatal("再送を拒否できませんでした")
			}
		})
	}
}

func TestApplyFailurePreservesState(t *testing.T) {
	key, from := senderKey(t)
	to := "ybk" + strings.Repeat("1", 64)
	admin := "ybk" + strings.Repeat("2", 64)
	const fee = transaction.MinFee
	for _, tc := range []struct {
		name  string
		admin string
		nonce uint64
		s     State
	}{
		{"未登録", admin, 0, State{}},
		{"管理アドレス", "", 0, State{from: {Balance: fee + 1}}},
		{"手数料不足", from, 0, State{from: {Balance: fee}}},
		{"連番飛び", admin, 2, State{from: {Balance: fee + 1}}},
		{"連番上限", admin, math.MaxUint64, State{from: {Balance: fee + 1, Nonce: math.MaxUint64}}},
		{"受取先上限", admin, 0, State{from: {Balance: fee + 1}, to: {Balance: math.MaxUint64}}},
		{"管理者上限", admin, 0, State{from: {Balance: fee + 1}, admin: {Balance: math.MaxUint64}}},
		{"受取先と管理者の上限", to, 0, State{from: {Balance: fee + 1}, to: {Balance: math.MaxUint64 - fee}}},
		{"不正署名", admin, 0, State{from: {Balance: fee + 1}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := maps.Clone(tc.s)
			tx, err := transaction.New(key, "test", to, 1, fee, tc.nonce)
			if err != nil {
				t.Fatal(err)
			}
			if tc.name == "不正署名" {
				tx.Signature = ""
			}
			if err := tc.s.Apply(tx, "test", tc.admin); err == nil || !maps.Equal(tc.s, before) {
				t.Fatalf("送金失敗時に状態を維持できませんでした %v %v", tc.s, err)
			}
		})
	}
}
