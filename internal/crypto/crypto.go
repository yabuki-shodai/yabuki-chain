// Package crypto はチェーン上の鍵、署名、ハッシュの表現を統一する。
package crypto

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"regexp"
	"strconv"
	"strings"
)

const prefix = "ybk"

var chainID = regexp.MustCompile("^[a-z0-9][a-z0-9-]{0,63}$")

func GenerateKey() (ed25519.PublicKey, ed25519.PrivateKey, error) {
	return ed25519.GenerateKey(rand.Reader)
}

func checkPrivate(private ed25519.PrivateKey) error {
	// 秘密鍵の後半に格納されている公開鍵がシードと一致するか確認する。
	if len(private) != ed25519.PrivateKeySize || !private.Equal(ed25519.NewKeyFromSeed(private[:ed25519.SeedSize])) {
		return errors.New("Ed25519 秘密鍵が不正です")
	}
	return nil
}

func PublicKey(private ed25519.PrivateKey) (string, error) {
	if err := checkPrivate(private); err != nil {
		return "", err
	}
	return hex.EncodeToString(private.Public().(ed25519.PublicKey)), nil
}

func validHex(s string, size int) bool {
	if len(s) != size*2 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// ValidPublicKey は公開鍵の文字列表現を検証する。
func ValidPublicKey(s string) bool { return validHex(s, ed25519.PublicKeySize) }
func ValidHash(s string) bool      { return validHex(s, sha256.Size) }
func ValidChainID(s string) bool   { return chainID.MatchString(s) }
func ValidAddress(s string) bool {
	body, ok := strings.CutPrefix(s, prefix)
	return ok && ValidHash(body)
}

func Address(publicKey string) (string, error) {
	if !ValidPublicKey(publicKey) {
		return "", errors.New("公開鍵の形式が不正です")
	}
	key, _ := hex.DecodeString(publicKey)
	sum := sha256.Sum256(key)
	return prefix + hex.EncodeToString(sum[:]), nil
}

// Hash はドメインを含む各フィールドの前に8バイトのバイト長を付けて境界を固定する。
func Hash(domain string, fields ...string) string {
	h := sha256.New()
	write := func(s string) {
		var length [8]byte
		binary.BigEndian.PutUint64(length[:], uint64(len(s)))
		h.Write(length[:])
		h.Write([]byte(s))
	}
	write(domain)
	for _, field := range fields {
		write(field)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func Uint(n uint64) string { return strconv.FormatUint(n, 10) }

func Sign(private ed25519.PrivateKey, digest string) (string, error) {
	if !ValidHash(digest) {
		return "", errors.New("ハッシュの形式が不正です")
	}
	if err := checkPrivate(private); err != nil {
		return "", err
	}
	msg, _ := hex.DecodeString(digest)
	return hex.EncodeToString(ed25519.Sign(private, msg)), nil
}

func Verify(publicKey, digest, signature string) bool {
	if !ValidPublicKey(publicKey) || !ValidHash(digest) || !validHex(signature, ed25519.SignatureSize) {
		return false
	}
	key, _ := hex.DecodeString(publicKey)
	msg, _ := hex.DecodeString(digest)
	sig, _ := hex.DecodeString(signature)
	return ed25519.Verify(key, msg, sig)
}
