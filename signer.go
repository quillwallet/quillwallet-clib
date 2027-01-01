package main

/*
#include <stdlib.h>
*/
import "C"
import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/ethereum/go-ethereum/accounts"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/signer/core/apitypes"
	"io"
	"math/big"
	"net/http"
	"strings"
)


// BlockHeader 精简区块信息（仅保留高频核心字段）
type BlockHeader struct {
	Number        string `json:"number"`        // 区块高度（十六进制，如 "0x1312d00"）
	BaseFeePerGas string `json:"baseFeePerGas"` // EIP-1559 基础费（十六进制 Wei，非 EIP-1559 链可能为空）
	Timestamp     string `json:"timestamp"`     // 区块时间戳（十六进制，常用于计算交易截止时间 deadline）
	Hash          string `json:"hash"`          // 区块哈希
}

// GetBlockByNumber 查询指定区块头信息（block 可传 "latest"、"pending" 或十六进制块号如 "0x10"）
func GetBlockByNumber(rpcURL string, block string) (*BlockHeader, error) {
	if strings.TrimSpace(block) == "" {
		block = "latest"
	}

	// 第二个参数固定传 false，仅拉取区块头和交易哈希，不拉取完整交易体，响应速度最快
	rawResult, err := callRPC(rpcURL, "eth_getBlockByNumber", []any{block, false})
	if err != nil {
		return nil, err
	}
	var header BlockHeader
	if err := json.Unmarshal(rawResult, &header); err != nil {
		return nil, fmt.Errorf("decode block header failed: %w", err)
	}
	return &header, nil
}

// FeeHistoryResult 对应标准 eth_feeHistory 的响应结构
type FeeHistoryResult struct {
	OldestBlock   string     `json:"oldestBlock"`
	BaseFeePerGas []string   `json:"baseFeePerGas"`
	GasUsedRatio  []float64  `json:"gasUsedRatio"`
	Reward        [][]string `json:"reward"`
}

// GetFeeHistory 底层封装标准 eth_feeHistory JSON-RPC 调用
func GetFeeHistory(rpcURL string, blockCount uint64, newestBlock string, rewardPercentiles []float64) (*FeeHistoryResult, error) {
	if blockCount == 0 {
		blockCount = 5
	}
	if strings.TrimSpace(newestBlock) == "" {
		newestBlock = "latest"
	}

	blockCountHex := fmt.Sprintf("0x%x", blockCount)
	rawResult, err := callRPC(rpcURL, "eth_feeHistory", []any{blockCountHex, newestBlock, rewardPercentiles})
	if err != nil {
		return nil, err
	}

	var history FeeHistoryResult
	if err := json.Unmarshal([]byte(rawResult), &history); err != nil {
		return nil, fmt.Errorf("decode eth_feeHistory failed: %w", err)
	}
	return &history, nil
}

// GetBalance 通过原生 JSON-RPC eth_getBalance 查询指定地址的原生主币余额（返回十进制 Wei 字符串）
func GetBalance(rpcURL string, ownerAddress string) (string, error) {
	rawResult, err := callRPC(rpcURL, "eth_getBalance", []any{
		strings.TrimSpace(ownerAddress),
		"latest",
	})
	if err != nil {
		return "", err
	}

	var hexBalance string
	if err := json.Unmarshal(rawResult, &hexBalance); err != nil {
		return "", fmt.Errorf("unmarshal balance failed: %w", err)
	}

	return parseHexUint256String(hexBalance), nil
}

func GetNonce(rpcUrl string, address string, tag string) (uint64, error) {
	if tag == "" {
		tag = "pending"
	}
	result, err := callRPC(rpcUrl, "eth_getTransactionCount", []any{address, tag })
	if err != nil {
		return 0, fmt.Errorf("rpc get nonce: %v", err.Error())
	}
	nonceHex := unmarshalString(result)
	return parseHexUint64(nonceHex), nil
}

func SignMessage(key string, message string) (string, error) {
	privKey, err := crypto.HexToECDSA(strings.TrimPrefix(key, "0x"))
	if err != nil {
		return "", fmt.Errorf("sign: %v", err)
	}

	rawMsgStr := strings.TrimSpace(message)
	var msgBytes []byte
	// 浏览器通常传 0x 开头的十六进制编码字符串，但也兼容直接传明文字符串
	if strings.HasPrefix(rawMsgStr, "0x") {
		msgBytes, err = hex.DecodeString(strings.TrimPrefix(rawMsgStr, "0x"))
		if err != nil {
			return "", fmt.Errorf("sign: %v", err)
		}
	} else {
		msgBytes = []byte(rawMsgStr)
	}

	// 1. 使用官方 accounts.TextHash 自动添加 "\x19Ethereum Signed Message:\n<len>" 前缀并计算 Keccak256
	hash := accounts.TextHash(msgBytes)

	// 2. 进行签名
	sig, err := crypto.Sign(hash, privKey)
	if err != nil {
		return "", fmt.Errorf("sign: %v" , err)
	}

	// 3. 以太坊传统签名规范要求最后一个字节 v 为 27 或 28（crypto.Sign 返回的是 0 或 1）
	if sig[64] < 27 {
		sig[64] += 27
	}
	return  "0x" + hex.EncodeToString(sig), nil
}

type Tx struct {
	// omit from field
	To string `json:"to"` // hex string
	Value string `json:"value"` // hex string
	Data string `json:"data"` // hex string

	MaxFeePerGas string `json:"maxFeePerGas"` // hex string
	MaxPriorityFeePerGas string `json:"maxPriorityFeePerGas"` // hex string

	ChainId int64 `json:"chainId"`
	Nonce uint64 `json:"nonce"`
	GasLimit uint64 `json:"gasLimit"`
}

func SignTx(key string, tx *Tx) (string, error) {
	privKey, err := crypto.HexToECDSA(strings.TrimPrefix(key, "0x"))
	if err != nil {
		return "", fmt.Errorf("signTx: %v", err)
	}

	// convert hex to big int
	value, _  := new(big.Int).SetString(strings.TrimPrefix(tx.Value, "0x"), 16)
	if value == nil {
		value = big.NewInt(0)
	}
	maxFee, _ := new(big.Int).SetString(strings.TrimPrefix(tx.MaxFeePerGas, "0x"), 16)
	if maxFee == nil {
		return "", fmt.Errorf("signTx: invalid max fee %q", tx.MaxFeePerGas)
	}
	tipFee, _ := new(big.Int).SetString(strings.TrimPrefix(tx.MaxPriorityFeePerGas, "0x"), 16)
	if tipFee == nil {
		return "", fmt.Errorf("signTx: invalid tip %q", tx.MaxPriorityFeePerGas)
	}
	// convert to address, []byte
	var toAddr *common.Address
	if trimmed := strings.TrimPrefix(tx.To, "0x"); len(trimmed) != 0 {
		if !common.IsHexAddress(trimmed) {
			return "", fmt.Errorf("signTx: invalid to address %q", tx.To)
		}
		address := common.HexToAddress(trimmed)
		toAddr = &address
	}
	dataBytes, err := hex.DecodeString(strings.TrimPrefix(tx.Data, "0x"))
	if err != nil {
		return "", fmt.Errorf("signTx: invalid data: %v", err)
	}

	typedTx := types.NewTx(&types.DynamicFeeTx{
		To:        toAddr,
		Value:     value,
		Data:      dataBytes,

		GasTipCap: tipFee,
		GasFeeCap: maxFee,

		ChainID:   big.NewInt(tx.ChainId),
		Nonce:     tx.Nonce,
		Gas:       tx.GasLimit,
	})

	signer := types.NewLondonSigner(big.NewInt(tx.ChainId))
	signedTx, err := types.SignTx(typedTx, signer, privKey)
	if err != nil {
		return "", fmt.Errorf("signTx: %v", err)
	}
	rawBytes, err := signedTx.MarshalBinary()
	if err != nil {
		return "", fmt.Errorf("signTx: %v", err)
	}
	return "0x" + hex.EncodeToString(rawBytes), nil
}

func SignTypedV4(keyHex string, jsonStr string) (string, error) {
	privKey, err := crypto.HexToECDSA(strings.TrimPrefix(keyHex, "0x"))
	if err != nil {
		return "", fmt.Errorf("signType4: %v", err)
	}

	// 1. 使用 UseNumber() 解析原始 JSON，完整保留所有大整数（uint256）的精确字面量
	decoder := json.NewDecoder(strings.NewReader(jsonStr))
	decoder.UseNumber()

	var rawTree any
	if err := decoder.Decode(&rawTree); err != nil {
		return "", fmt.Errorf("signType4: %v", err)
	}

	// 2. 递归将整个 JSON 树中的所有数字（json.Number）安全转为精确字符串
	normalizedTree := normalizeJSONNumbers(rawTree)
	normalizedBytes, err := json.Marshal(normalizedTree)
	if err != nil {
		return "", fmt.Errorf("signType4: %v", err)
	}

	// 3. 反序列化到官方 TypedData（此时所有数字均已安全变为精确字符串，绝不报错或丢精度）
	var typedData apitypes.TypedData
	if err := json.Unmarshal(normalizedBytes, &typedData); err != nil {
		return "", fmt.Errorf("signType4: %v", err)
	}

	// 4. 计算 Domain 与 Message 哈希
	domainSeparator, err := typedData.HashStruct("EIP712Domain", typedData.Domain.Map())
	if err != nil {
		return "", fmt.Errorf("signType4: %v", err)
	}

	typedDataHash, err := typedData.HashStruct(typedData.PrimaryType, typedData.Message)
	if err != nil {
		return "", fmt.Errorf("signType4: %v", err)
	}

	// 5. 计算 EIP-712 最终摘要并签名
	rawData := []byte(fmt.Sprintf("\x19\x01%s%s", string(domainSeparator), string(typedDataHash)))
	digest := crypto.Keccak256(rawData)

	sig, err := crypto.Sign(digest, privKey)
	if err != nil {
		return "", fmt.Errorf("signType4: %v", err)
	}

	if sig[64] < 27 {
		sig[64] += 27
	}
	return "0x" + hex.EncodeToString(sig), nil
}

func SendRawTx(rpcUrl string, rawTxHex string) (string, error) {
	txHash, err := callRPC(rpcUrl, "eth_sendRawTransaction", []any{rawTxHex})
	if err != nil {
		return "", fmt.Errorf("send: %v", err)
	}
	return unmarshalString(txHash), nil
}

// Go: EVM规范只认字符串大数
// 递归辅助函数：将任意嵌套层级的 json.Number 转换为精确字符串，避免 uint256 转 float64 丢精度
func normalizeJSONNumbers(v any) any {
	switch val := v.(type) {
	case json.Number:
		return val.String()
	case map[string]any:
		res := make(map[string]any, len(val))
		for k, item := range val {
			res[k] = normalizeJSONNumbers(item)
		}
		return res
	case []any:
		res := make([]any, len(val))
		for i, item := range val {
			res[i] = normalizeJSONNumbers(item)
		}
		return res
	default:
		return v
	}
}

// --- 内部辅助函数 ---

type RpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *RpcError) Error() string {
	return fmt.Sprintf("evm:%s", e.Message)
}

func callRPC(url string, method string, params []any) ([]byte, error) {
	reqBody, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  method,
		"params":  params,
	})
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(reqBody))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	bodyBytes, _ := io.ReadAll(resp.Body)

	var rpcResp struct {
		Result json.RawMessage `json:"result"`
		Error  *RpcError `json:"error"`
	}
	if err := json.Unmarshal(bodyBytes, &rpcResp); err != nil {
		return nil, err
	}
	if rpcResp.Error != nil {
		return nil, rpcResp.Error
	}
	return rpcResp.Result, nil
}

func getFloat(m map[string]any, key string) float64 {
	if v, ok := m[key].(float64); ok {
		return v
	}
	return 0
}

func parseHexBigInt(hexStr string) *big.Int {
	clean := strings.TrimPrefix(hexStr, "0x")
	if clean == "" {
		return big.NewInt(0)
	}
	if val, ok := new(big.Int).SetString(clean, 16); ok {
		return val
	}
	return big.NewInt(0)
}

func parseHexUint64(hexStr string) uint64 {
	return parseHexBigInt(hexStr).Uint64()
}

func unmarshalString(data []byte) string {
	var resultStr string
	if err := json.Unmarshal(data, &resultStr); err != nil {
		return ""
	}
	return resultStr
}

func main() {}

