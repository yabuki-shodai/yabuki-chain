// Package wallet は CLI で秘密鍵を管理し、送金をローカルで署名する。
package wallet

import (
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/yabuki-shodai/yabuki-chain/internal/crypto"
)

// Generate は既存ファイルを上書きせず、localnet と同じ生の秘密鍵を作成する。
func Generate(path string) (string, error) {
	pub, key, err := crypto.GenerateKey()
	if err != nil {
		return "", err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", err
	}
	_, err = f.Write(key)
	if err := errors.Join(err, f.Close()); err != nil {
		return "", err
	}
	return crypto.Address(hex.EncodeToString(pub))
}

func load(path string) (ed25519.PrivateKey, string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, "", err
	}
	if !info.Mode().IsRegular() {
		return nil, "", errors.New("秘密鍵には通常ファイルを指定してください")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	current, err := f.Stat()
	if err != nil {
		return nil, "", err
	}
	if !os.SameFile(info, current) || current.Mode().Perm() != 0600 || current.Size() != ed25519.PrivateKeySize {
		return nil, "", errors.New("秘密鍵ファイルまたはアクセス権が不正です")
	}
	key := make(ed25519.PrivateKey, ed25519.PrivateKeySize)
	if _, err := io.ReadFull(f, key); err != nil {
		return nil, "", err
	}
	pub, err := crypto.PublicKey(key)
	if err != nil {
		return nil, "", err
	}
	addr, err := crypto.Address(pub)
	return key, addr, err
}

func Address(path string) (string, error) {
	_, addr, err := load(path)
	return addr, err
}

var amountPattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,11})(\.[0-9]{1,8})?$`)

// ParseAmount は整数部と小数部を連結し、浮動小数点による丸めを避ける。
func ParseAmount(s string) (uint64, error) {
	if !amountPattern.MatchString(s) {
		return 0, errors.New("YBK は小数点以下8桁以内の符号なし10進数で指定してください")
	}
	whole, fraction, _ := strings.Cut(s, ".")
	return strconv.ParseUint(whole+fraction+strings.Repeat("0", 8-len(fraction)), 10, 64)
}
