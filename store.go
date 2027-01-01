package main

import "C"
import (
	"github.com/ethereum/go-ethereum/accounts/keystore"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/google/uuid"

	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"fmt"
	"io"
	"strings"
)


// DeriveAddress derive public address from private key
func DeriveAddress(hex string) (string, error) {
	privKey, err := crypto.HexToECDSA(strings.TrimPrefix(hex, "0x"))
	if err != nil {
		return "", fmt.Errorf("%v", err)
	}
	return crypto.PubkeyToAddress(privKey.PublicKey).Hex(), nil
}

// GenerateEnvelope 生成主密钥（32字节私钥）及其对应的加密 Keystore JSON
func GenerateEnvelope(password string) ([]byte, []byte, error) {
	// 1. 调用密码学安全随机源生成 secp256k1 私钥
	privateKey, err := crypto.GenerateKey()
	if err != nil {
		return nil, nil, fmt.Errorf("generate: %w", err)
	}

	// 2. 组装标准 keystore.Key 结构
	id, err := uuid.NewRandom()
	if err != nil {
		return nil, nil, fmt.Errorf("generate: %w", err)
	}
	key := &keystore.Key{
		Id:         id,
		Address:    crypto.PubkeyToAddress(privateKey.PublicKey),
		PrivateKey: privateKey,
	}

	// 3. 使用标准高强度 scrypt 参数加密生成 Keystore JSON
	// StandardScryptN = 262144 (2^18), StandardScryptP = 1
	keystoreJSON, err := keystore.EncryptKey(key, password, keystore.StandardScryptN, keystore.StandardScryptP)
	if err != nil {
		return nil, nil, fmt.Errorf("generate: %w", err)
	}

	// 4. 严格导出 32 字节私钥切片（自动处理前导零填充）
	privKeyBytes := crypto.FromECDSA(privateKey)

	// 5. 擦除内存中的 big.Int 私钥对象（安全习惯）
	privateKey.D.SetInt64(0)

	return privKeyBytes, keystoreJSON, nil
}

// UnlockEnvelope 配套的解封函数：传入 Keystore JSON 和组合密码，还原出 32 字节主密钥
func UnlockEnvelope(keystoreJSON []byte, password string) ([]byte, error) {
	key, err := keystore.DecryptKey(keystoreJSON, password)
	if err != nil {
		return nil, fmt.Errorf("unlock: %w", err)
	}

	privKeyBytes := crypto.FromECDSA(key.PrivateKey)
	key.PrivateKey.D.SetInt64(0) // 用完清理结构体中的私钥

	return privKeyBytes, nil
}

// WrapEnvelope wrap key in envelope
func WrapEnvelope(masterKey []byte, newPassword string) ([]byte, error) {
	if len(masterKey) != 32 {
		return nil, fmt.Errorf("wrapEnvelope: invalid master key length %d, expected 32", len(masterKey))
	}

	privateKey, err := crypto.ToECDSA(masterKey)
	if err != nil {
		return nil, fmt.Errorf("wrapEnvelope: to ecdsa: %w", err)
	}
	defer privateKey.D.SetInt64(0)

	id, err := uuid.NewRandom()
	if err != nil {
		return nil, fmt.Errorf("wrapEnvelope: generate uuid: %w", err)
	}

	key := &keystore.Key{
		Id:         id,
		Address:    crypto.PubkeyToAddress(privateKey.PublicKey),
		PrivateKey: privateKey,
	}

	ksJSON, err := keystore.EncryptKey(key, newPassword, keystore.StandardScryptN, keystore.StandardScryptP)
	if err != nil {
		return nil, fmt.Errorf("wrapEnvelope: encrypt key: %w", err)
	}

	return ksJSON, nil
}

// EncryptData 使用 32 字节主密钥进行 AES-256-GCM 加密
// 输出格式: [12字节随机Nonce] + [N字节密文] + [16字节GCM防篡改Tag]
func EncryptData(masterKey []byte, plaintext []byte) ([]byte, error) {
	if len(masterKey) != 32 {
		return nil, fmt.Errorf("encrypt: %s","key.length != 32 ")
	}

	block, err := aes.NewCipher(masterKey)
	if err != nil {
		return nil, fmt.Errorf("encrypt: %w", err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("encrypt: %w", err)
	}

	// 每次加密必须生成全新的 12 字节随机 Nonce (IV)
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("encrypt: %w", err)
	}

	// Seal 的第一个参数传入 nonce，会自动将 nonce 作为前缀拼接到密文最前面
	ciphertext := gcm.Seal(nonce, nonce, plaintext, nil)
	return ciphertext, nil
}

// DecryptData 使用 32 字节主密钥解密 AES-256-GCM 数据并校验防篡改标签
func DecryptData(masterKey []byte, ciphertext []byte) ([]byte, error) {
	if len(masterKey) != 32 {
		return nil, fmt.Errorf("decrypt: %s", "key.length != 32")
	}

	block, err := aes.NewCipher(masterKey)
	if err != nil {
		return nil, fmt.Errorf("decrypt: %w", err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("decrypt: %w", err)
	}

	nonceSize := gcm.NonceSize()
	// 密文长度至少要大于 Nonce(12字节) + Tag(16字节)
	if len(ciphertext) < nonceSize+gcm.Overhead() {
		return nil, fmt.Errorf("decrypt: %s", "broken message")
	}

	// 拆分出头部的 12 字节 Nonce 和后面的真实密文+Tag
	nonce, actualCiphertext := ciphertext[:nonceSize], ciphertext[nonceSize:]

	// Open 会自动校验末尾 16 字节 Tag，若密钥错误或数据被篡改直接返回 error
	plaintext, err := gcm.Open(nil, nonce, actualCiphertext, nil)
	if err != nil {
		return nil, fmt.Errorf("decrypt: %w", err)
	}

	return plaintext, nil
}