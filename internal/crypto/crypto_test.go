package crypto

import (
	"crypto/ed25519"
	"encoding/hex"
	"math"
	"strings"
	"testing"
)

func TestEncoding(t *testing.T) {
	if Hash("tx", "あ", "") != "ebe7d86bbbf1869dd033767f7765d76658435ff8da912ab04c26068528388bbc" {
		t.Fatal("ハッシュの固定値と不一致")
	}
	if Hash("tx", "ab", "c") == Hash("tx", "a", "bc") || Hash("tx", "abc") == Hash("txa", "bc") {
		t.Fatal("フィールドの境界が反映されていません")
	}
	if Uint(0) != "0" || Uint(math.MaxUint64) != "18446744073709551615" {
		t.Fatal("10進表現が不正です")
	}
	const key = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"
	addr, err := Address(key)
	if err != nil || addr != "ybk630dcd2966c4336691125448bbb25b4ff412a49c732db2c8abc1b8581bd710dd" || !ValidAddress(addr) {
		t.Fatalf("アドレスの固定値と不一致 %s %v", addr, err)
	}
	if ValidAddress("YBK"+key) || ValidAddress(key) {
		t.Fatal("不正な接頭辞を受理しました")
	}
	for _, s := range []string{"", key[:63], key + "0", strings.ToUpper(key), "g" + key[1:]} {
		if _, err := Address(s); err == nil || ValidPublicKey(s) || ValidHash(s) || ValidAddress("ybk"+s) {
			t.Errorf("不正な表現を受理しました %q", s)
		}
	}
}

func TestChainID(t *testing.T) {
	for _, id := range []string{"0", "ybk-1", strings.Repeat("a", 64)} {
		if !ValidChainID(id) {
			t.Errorf("有効な ID を拒否しました %q", id)
		}
	}
	for _, id := range []string{"", "-a", "A", "a_b", "a\n", strings.Repeat("a", 65)} {
		if ValidChainID(id) {
			t.Errorf("不正な ID を受理しました %q", id)
		}
	}
}

func TestSignature(t *testing.T) {
	pub, private, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	key, err := PublicKey(private)
	if err != nil || key != hex.EncodeToString(pub) {
		t.Fatalf("公開鍵の不一致 %v", err)
	}
	digest := Hash("tx", "1")
	sig, err := Sign(private, digest)
	if err != nil {
		t.Fatal(err)
	}
	msg, err := hex.DecodeString(digest)
	if err != nil {
		t.Fatal(err)
	}
	if sig != hex.EncodeToString(ed25519.Sign(private, msg)) || !Verify(key, digest, sig) {
		t.Fatal("署名の不一致")
	}
	if Verify(key, Hash("tx", "2"), sig) || Verify("", digest, sig) || Verify(key, "", sig) ||
		Verify(key, digest, sig[:127]) || Verify(key, digest, "A"+sig[1:]) || Verify(key, digest, strings.Repeat("0", 128)) {
		t.Fatal("不正な署名を受理しました")
	}
	if _, err := Sign(private, strings.ToUpper(digest)); err == nil {
		t.Fatal("非正規のハッシュを受理しました")
	}
	private[63] ^= 1
	for _, bad := range []ed25519.PrivateKey{nil, private[:63], private} {
		if _, err := PublicKey(bad); err == nil {
			t.Error("不正な秘密鍵から公開鍵を取得できました")
		}
		if _, err := Sign(bad, digest); err == nil {
			t.Error("不正な秘密鍵で署名できました")
		}
	}
}
