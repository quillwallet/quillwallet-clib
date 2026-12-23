package main

import "C"
import (
	"encoding/base64"
	"encoding/json"
	"github.com/ethereum/go-ethereum/accounts/keystore"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/google/uuid"

	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"strings"
)

// GenerateEnvelope 生成主密钥（32字节私钥）及其对应的加密 Keystore JSON
// 返回值: 32字节原始私钥(用于后续 AES-256 加密文件)、Keystore JSON 字节流、错误信息
func GenerateEnvelope(password string) ([]byte, []byte, error) {
	// 1. 调用密码学安全随机源生成 secp256k1 私钥
	privateKey, err := crypto.GenerateKey()
	if err != nil {
		return nil, nil, fmt.Errorf("生成私钥失败: %w", err)
	}

	// 2. 组装标准 keystore.Key 结构
	id, err := uuid.NewRandom()
	if err != nil {
		return nil, nil, fmt.Errorf("生成 UUID 失败: %w", err)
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
		return nil, nil, fmt.Errorf("加密生成 Keystore 失败: %w", err)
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
		return nil, fmt.Errorf("解密 Keystore 失败(密码错误或文件损坏): %w", err)
	}

	privKeyBytes := crypto.FromECDSA(key.PrivateKey)
	key.PrivateKey.D.SetInt64(0) // 用完清理结构体中的私钥

	return privKeyBytes, nil
}

// EncryptData 使用 32 字节主密钥进行 AES-256-GCM 加密
// 输出格式: [12字节随机Nonce] + [N字节密文] + [16字节GCM防篡改Tag]
func EncryptData(masterKey []byte, plaintext []byte) ([]byte, error) {
	if len(masterKey) != 32 {
		return nil, fmt.Errorf("AES-256 需要严格 32 字节的密钥")
	}

	block, err := aes.NewCipher(masterKey)
	if err != nil {
		return nil, fmt.Errorf("创建 AES 密码块失败: %w", err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("初始化 GCM 模式失败: %w", err)
	}

	// 每次加密必须生成全新的 12 字节随机 Nonce (IV)
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("生成随机 Nonce 失败: %w", err)
	}

	// Seal 的第一个参数传入 nonce，会自动将 nonce 作为前缀拼接到密文最前面
	ciphertext := gcm.Seal(nonce, nonce, plaintext, nil)
	return ciphertext, nil
}

// DecryptData 使用 32 字节主密钥解密 AES-256-GCM 数据并校验防篡改标签
func DecryptData(masterKey []byte, ciphertext []byte) ([]byte, error) {
	if len(masterKey) != 32 {
		return nil, fmt.Errorf("AES-256 需要严格 32 字节的密钥")
	}

	block, err := aes.NewCipher(masterKey)
	if err != nil {
		return nil, fmt.Errorf("创建 AES 密码块失败: %w", err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("初始化 GCM 模式失败: %w", err)
	}

	nonceSize := gcm.NonceSize()
	// 密文长度至少要大于 Nonce(12字节) + Tag(16字节)
	if len(ciphertext) < nonceSize+gcm.Overhead() {
		return nil, fmt.Errorf("密文数据长度异常或已损坏")
	}

	// 拆分出头部的 12 字节 Nonce 和后面的真实密文+Tag
	nonce, actualCiphertext := ciphertext[:nonceSize], ciphertext[nonceSize:]

	// Open 会自动校验末尾 16 字节 Tag，若密钥错误或数据被篡改直接返回 error
	plaintext, err := gcm.Open(nil, nonce, actualCiphertext, nil)
	if err != nil {
		return nil, fmt.Errorf("解密或防篡改校验失败: %w", err)
	}

	return plaintext, nil
}

/// Export to C ///

//export DeriveAddress
func DeriveAddress(privHex *C.char) *C.char {
	clean := strings.TrimPrefix(strings.TrimSpace(C.GoString(privHex)), "0x")
	privKey, err := crypto.HexToECDSA(clean)
	if err != nil {
		return C.CString("")
	}
	return C.CString(crypto.PubkeyToAddress(privKey.PublicKey).Hex())
}

//export CreateEnvelopeFFI
func CreateEnvelopeFFI(password *C.char) *C.char {
	passStr := C.GoString(password)
	privBytes, ksJSON, err := GenerateEnvelope(passStr)
	if err != nil {
		return C.CString("ERROR: " + err.Error())
	}

	res := map[string]string{
		"masterKeyHex": hex.EncodeToString(privBytes),
		"keystoreJSON": string(ksJSON),
	}
	out, _ := json.Marshal(res)
	return C.CString(string(out))
}

//export UnlockEnvelopeFFI
func UnlockEnvelopeFFI(keystoreJSON *C.char, password *C.char) *C.char {
	ksBytes := []byte(C.GoString(keystoreJSON))
	passStr := C.GoString(password)

	privBytes, err := UnlockEnvelope(ksBytes, passStr)
	if err != nil {
		return C.CString("ERROR: " + err.Error())
	}

	return C.CString(hex.EncodeToString(privBytes))
}

//export WrapEnvelopeFFI
func WrapEnvelopeFFI(masterKeyHex *C.char, newPassword *C.char) *C.char {
	cleanHex := strings.TrimPrefix(strings.TrimSpace(C.GoString(masterKeyHex)), "0x")
	privBytes, err := hex.DecodeString(cleanHex)
	if err != nil || len(privBytes) != 32 {
		return C.CString("ERROR: 无效的 32 字节主密钥")
	}

	privateKey, err := crypto.ToECDSA(privBytes)
	if err != nil {
		return C.CString("ERROR: 主密钥转换失败")
	}
	defer privateKey.D.SetInt64(0)

	id, err := uuid.NewRandom()
	if err != nil {
		return C.CString("ERROR: 生成 UUID 失败")
	}

	key := &keystore.Key{
		Id:         id,
		Address:    crypto.PubkeyToAddress(privateKey.PublicKey),
		PrivateKey: privateKey,
	}

	newPassStr := C.GoString(newPassword)
	ksJSON, err := keystore.EncryptKey(key, newPassStr, keystore.StandardScryptN, keystore.StandardScryptP)
	if err != nil {
		return C.CString("ERROR: 重新加密 Keystore 失败 - " + err.Error())
	}

	return C.CString(string(ksJSON))
}

//export EncryptDataFFI
func EncryptDataFFI(masterKeyHex *C.char, plaintext *C.char) *C.char {
	cleanKey := strings.TrimPrefix(strings.TrimSpace(C.GoString(masterKeyHex)), "0x")
	keyBytes, err := hex.DecodeString(cleanKey)
	if err != nil {
		return C.CString("ERROR: 主密钥十六进制解码失败")
	}

	plainBytes := []byte(C.GoString(plaintext))
	cipherBytes, err := EncryptData(keyBytes, plainBytes)
	if err != nil {
		return C.CString("ERROR: " + err.Error())
	}

	return C.CString(base64.StdEncoding.EncodeToString(cipherBytes))
}

//export DecryptDataFFI
func DecryptDataFFI(masterKeyHex *C.char, cipherBase64 *C.char) *C.char {
	cleanKey := strings.TrimPrefix(strings.TrimSpace(C.GoString(masterKeyHex)), "0x")
	keyBytes, err := hex.DecodeString(cleanKey)
	if err != nil {
		return C.CString("ERROR: 主密钥十六进制解码失败")
	}

	cipherBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(C.GoString(cipherBase64)))
	if err != nil {
		return C.CString("ERROR: 密文 Base64 解码失败")
	}

	plainBytes, err := DecryptData(keyBytes, cipherBytes)
	if err != nil {
		return C.CString("ERROR: " + err.Error())
	}

	return C.CString(string(plainBytes))
}