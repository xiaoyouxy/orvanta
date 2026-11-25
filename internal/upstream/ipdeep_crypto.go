package upstream

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
)

// ipdeepAESKeyAndIV 按 IPDeep 服务端 HashHelper.Sha256 + AesCbcUtilityHelper 规则派生密钥与 IV：
// 先对 apiKey+apiSecret 做 SHA256 并转 64 字符小写十六进制，取前 32 个 ASCII 字符字节作为 AES-256 密钥，
// 取密钥前 16 字节作为 CBC IV。
func ipdeepAESKeyAndIV(apiKey, apiSecret string) ([]byte, []byte) {
	sum := sha256.Sum256([]byte(apiKey + apiSecret))
	hexHash := hex.EncodeToString(sum[:])
	aesKey := []byte(hexHash[:32])
	iv := []byte(hexHash[:16])
	return aesKey, iv
}

func ipdeepPKCS7Pad(data []byte, blockSize int) []byte {
	padding := blockSize - len(data)%blockSize
	return append(append([]byte(nil), data...), bytes.Repeat([]byte{byte(padding)}, padding)...)
}

func ipdeepPKCS7Unpad(data []byte, blockSize int) ([]byte, error) {
	if len(data) == 0 || len(data)%blockSize != 0 {
		return nil, errors.New("ipdeep: invalid PKCS7 block length")
	}
	padding := int(data[len(data)-1])
	if padding < 1 || padding > blockSize || padding > len(data) {
		return nil, errors.New("ipdeep: invalid PKCS7 padding")
	}
	for _, b := range data[len(data)-padding:] {
		if int(b) != padding {
			return nil, errors.New("ipdeep: invalid PKCS7 padding bytes")
		}
	}
	return data[:len(data)-padding], nil
}

func ipdeepEncryptJSON(plainJSON, apiKey, apiSecret string) (string, error) {
	aesKey, iv := ipdeepAESKeyAndIV(apiKey, apiSecret)
	block, err := aes.NewCipher(aesKey)
	if err != nil {
		return "", fmt.Errorf("ipdeep create aes cipher: %w", err)
	}
	padded := ipdeepPKCS7Pad([]byte(plainJSON), block.BlockSize())
	cipherText := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(cipherText, padded)
	return base64.StdEncoding.EncodeToString(cipherText), nil
}

func ipdeepDecryptJSON(base64CipherText, apiKey, apiSecret string) (string, error) {
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(base64CipherText))
	if err != nil {
		return "", fmt.Errorf("ipdeep base64 decode: %w", err)
	}
	aesKey, iv := ipdeepAESKeyAndIV(apiKey, apiSecret)
	block, err := aes.NewCipher(aesKey)
	if err != nil {
		return "", fmt.Errorf("ipdeep create aes cipher: %w", err)
	}
	if len(decoded) == 0 || len(decoded)%block.BlockSize() != 0 {
		return "", errors.New("ipdeep: ciphertext length is not a multiple of AES block size")
	}
	plain := make([]byte, len(decoded))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(plain, decoded)
	unpadded, err := ipdeepPKCS7Unpad(plain, block.BlockSize())
	if err != nil {
		return "", err
	}
	return string(unpadded), nil
}

// ipdeepSign 按 IPDeep OpenApiSignHelper.GenerateSign 规则签名：
// 过滤空值后按参数名 ASCII 升序拼成 k=v&...（不做 URL 编码），使用 apiKey 做 HMAC-SHA256，返回小写 hex。
func ipdeepSign(parameters map[string]string, apiKey string) string {
	keys := make([]string, 0, len(parameters))
	for k, v := range parameters {
		if v != "" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+parameters[k])
	}
	canonical := strings.Join(parts, "&")
	mac := hmac.New(sha256.New, []byte(apiKey))
	_, _ = mac.Write([]byte(canonical))
	return hex.EncodeToString(mac.Sum(nil))
}

func ipdeepRandomNonce() (string, error) {
	b := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, b); err != nil {
		return "", fmt.Errorf("ipdeep generate nonce: %w", err)
	}
	return hex.EncodeToString(b), nil
}
