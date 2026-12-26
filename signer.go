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
	"strconv"
	"strings"
	"unsafe"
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

//export GetNonce
func GetNonce(reqJSON *C.char) *C.char {
	var req map[string]any
	if err := json.Unmarshal([]byte(C.GoString(reqJSON)), &req); err != nil {
		return C.CString("ERROR: 无效的请求参数")
	}
	rpcURL, _ := req["rpcUrl"].(string)
	address, _ := req["address"].(string)

	result, err := callRPC(rpcURL, "eth_getTransactionCount", []any{address, "pending"})
	if err != nil {
		return C.CString("ERROR: 获取 Nonce 失败 - " + err.Error())
	}
	nonceHex := unmarshalString(result)
	return C.CString(strconv.FormatUint(parseHexUint64(nonceHex), 10))
}

//export EstimateGasAndFee
func EstimateGasAndFee(reqJSON *C.char) *C.char {
	var req map[string]any
	if err := json.Unmarshal([]byte(C.GoString(reqJSON)), &req); err != nil {
		return C.CString("ERROR: 无效的请求参数")
	}

	rpcURL, _ := req["rpcUrl"].(string)
	from, _ := req["from"].(string)
	to, _ := req["to"].(string)
	valueHex, _ := req["valueHex"].(string)
	dataHex, _ := req["dataHex"].(string)

	if valueHex == "" {
		valueHex = "0x0"
	}
	if dataHex == "" {
		dataHex = "0x"
	}

	// A. 查询当前基础 GasPrice
	result, err := callRPC(rpcURL, "eth_gasPrice", []any{})
	if err != nil {
		return C.CString("ERROR: 获取 GasPrice 失败 - " + err.Error())
	}
	gasPriceHex := unmarshalString(result)
	baseGasPrice := parseHexBigInt(gasPriceHex)
	// 上浮 20% 防止波动卡单
	maxFee := new(big.Int).Div(new(big.Int).Mul(baseGasPrice, big.NewInt(12)), big.NewInt(10))
	tipFee := big.NewInt(1500000000) // 默认 1.5 Gwei 优先费
	if maxFee.Cmp(tipFee) < 0 {
		maxFee = new(big.Int).Add(baseGasPrice, tipFee)
	}

	// B. 估算 GasLimit
	estObj := map[string]string{
		"from":  from,
		"to":    to,
		"value": valueHex,
		"data":  dataHex,
	}
	var gasLimit uint64 = 150000 // 默认兜底值
	if result, err := callRPC(rpcURL, "eth_estimateGas", []any{estObj}); err == nil {
		estHex := unmarshalString(result)
		gasLimit = parseHexUint64(estHex) * 12 / 10
	}

	resBytes, _ := json.Marshal(map[string]any{
		"gasLimit":          gasLimit,
		"maxFeePerGasWei":   maxFee.String(),
		"maxPriorityFeeWei": tipFee.String(),
	})
	return C.CString(string(resBytes))
}

//export PersonalSign
func PersonalSign(privHex *C.char, messageHex *C.char) *C.char {
	cleanPriv := strings.TrimPrefix(strings.TrimSpace(C.GoString(privHex)), "0x")
	privKey, err := crypto.HexToECDSA(cleanPriv)
	if err != nil {
		return C.CString("ERROR: 无效的私钥格式")
	}

	rawMsgStr := strings.TrimSpace(C.GoString(messageHex))
	var msgBytes []byte
	// 浏览器通常传 0x 开头的十六进制编码字符串，但也兼容直接传明文字符串
	if strings.HasPrefix(rawMsgStr, "0x") {
		msgBytes, err = hex.DecodeString(strings.TrimPrefix(rawMsgStr, "0x"))
		if err != nil {
			return C.CString("ERROR: 消息十六进制解码失败")
		}
	} else {
		msgBytes = []byte(rawMsgStr)
	}

	// 1. 使用官方 accounts.TextHash 自动添加 "\x19Ethereum Signed Message:\n<len>" 前缀并计算 Keccak256
	hash := accounts.TextHash(msgBytes)

	// 2. 使用与 SignTxOffline 相同的底层 secp256k1 曲线进行签名
	sig, err := crypto.Sign(hash, privKey)
	if err != nil {
		return C.CString("ERROR: 签名失败 - " + err.Error())
	}

	// 3. 以太坊传统签名规范要求最后一个字节 v 为 27 或 28（crypto.Sign 返回的是 0 或 1）
	if sig[64] < 27 {
		sig[64] += 27
	}

	return C.CString("0x" + hex.EncodeToString(sig))
}

//export SignTxOffline
func SignTxOffline(privHex *C.char, txJSON *C.char) *C.char {
	clean := strings.TrimPrefix(strings.TrimSpace(C.GoString(privHex)), "0x")
	privKey, err := crypto.HexToECDSA(clean)
	if err != nil {
		return C.CString("ERROR: 无效的私钥格式")
	}

	var req map[string]any
	if err := json.Unmarshal([]byte(C.GoString(txJSON)), &req); err != nil {
		return C.CString("ERROR: 交易 JSON 解析失败")
	}

	chainID := int64(getFloat(req, "chainId"))
	nonce := uint64(getFloat(req, "nonce"))
	gasLimit := uint64(getFloat(req, "gasLimit"))
	toStr, _ := req["to"].(string)
	valueWeiStr, _ := req["valueWei"].(string)
	maxFeeStr, _ := req["maxFeePerGasWei"].(string)
	tipFeeStr, _ := req["maxPriorityFeeWei"].(string)
	dataHex, _ := req["dataHex"].(string)

	toAddr := common.HexToAddress(toStr)
	value, _ := new(big.Int).SetString(valueWeiStr, 10)
	if value == nil {
		value = big.NewInt(0)
	}
	maxFee, _ := new(big.Int).SetString(maxFeeStr, 10)
	tipFee, _ := new(big.Int).SetString(tipFeeStr, 10)
	dataBytes, _ := hex.DecodeString(strings.TrimPrefix(dataHex, "0x"))

	tx := types.NewTx(&types.DynamicFeeTx{
		ChainID:   big.NewInt(chainID),
		Nonce:     nonce,
		GasTipCap: tipFee,
		GasFeeCap: maxFee,
		Gas:       gasLimit,
		To:        &toAddr,
		Value:     value,
		Data:      dataBytes,
	})

	signer := types.NewLondonSigner(big.NewInt(chainID))
	signedTx, err := types.SignTx(tx, signer, privKey)
	if err != nil {
		return C.CString("ERROR: 签名失败 - " + err.Error())
	}

	rawBytes, err := signedTx.MarshalBinary()
	if err != nil {
		return C.CString("ERROR: 序列化失败")
	}
	return C.CString("0x" + hex.EncodeToString(rawBytes))
}

//export BroadcastRawTx
func BroadcastRawTx(reqJSON *C.char) *C.char {
	var req map[string]any
	if err := json.Unmarshal([]byte(C.GoString(reqJSON)), &req); err != nil {
		return C.CString("ERROR: 无效的请求参数")
	}
	rpcURL, _ := req["rpcUrl"].(string)
	rawTxHex, _ := req["rawTxHex"].(string)

	txHash, err := callRPC(rpcURL, "eth_sendRawTransaction", []any{rawTxHex})
	if err != nil {
		return C.CString("ERROR: 广播上链失败 - " + err.Error())
	}
	return C.CString(unmarshalString(txHash))
}

//export FreeCString
func FreeCString(ptr *C.char) {
	C.free(unsafe.Pointer(ptr))
}

//export SignTypedDataV4
func SignTypedDataV4(privHex *C.char, typedDataJSON *C.char) *C.char {
	cleanPriv := strings.TrimPrefix(strings.TrimSpace(C.GoString(privHex)), "0x")
	privKey, err := crypto.HexToECDSA(cleanPriv)
	if err != nil {
		return C.CString("ERROR: 无效的私钥格式")
	}

	// 1. 使用 UseNumber() 解析原始 JSON，完整保留所有大整数（uint256）的精确字面量
	decoder := json.NewDecoder(strings.NewReader(C.GoString(typedDataJSON)))
	decoder.UseNumber()

	var rawTree any
	if err := decoder.Decode(&rawTree); err != nil {
		return C.CString("ERROR: EIP-712 JSON 语法解析失败 - " + err.Error())
	}

	// 2. 递归将整个 JSON 树中的所有数字（json.Number）安全转为精确字符串
	normalizedTree := normalizeJSONNumbers(rawTree)
	normalizedBytes, err := json.Marshal(normalizedTree)
	if err != nil {
		return C.CString("ERROR: EIP-712 数据规范化失败")
	}

	// 3. 反序列化到官方 TypedData（此时所有数字均已安全变为精确字符串，绝不报错或丢精度）
	var typedData apitypes.TypedData
	if err := json.Unmarshal(normalizedBytes, &typedData); err != nil {
		return C.CString("ERROR: EIP-712 结构映射失败 - " + err.Error())
	}

	// 4. 计算 Domain 与 Message 哈希
	domainSeparator, err := typedData.HashStruct("EIP712Domain", typedData.Domain.Map())
	if err != nil {
		return C.CString("ERROR: Domain 哈希计算失败 - " + err.Error())
	}

	typedDataHash, err := typedData.HashStruct(typedData.PrimaryType, typedData.Message)
	if err != nil {
		return C.CString("ERROR: Message 哈希计算失败 - " + err.Error())
	}

	// 5. 计算 EIP-712 最终摘要并签名
	rawData := []byte(fmt.Sprintf("\x19\x01%s%s", string(domainSeparator), string(typedDataHash)))
	digest := crypto.Keccak256(rawData)

	sig, err := crypto.Sign(digest, privKey)
	if err != nil {
		return C.CString("ERROR: 签名失败 - " + err.Error())
	}

	if sig[64] < 27 {
		sig[64] += 27
	}
	return C.CString("0x" + hex.EncodeToString(sig))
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


/// Export to C

//export WalletGetBlockByNumber
func WalletGetBlockByNumber(rpcURL *C.char, block *C.char) *C.char {
	goRPC := C.GoString(rpcURL)
	goBlock := C.GoString(block)

	header, err := GetBlockByNumber(goRPC, goBlock)
	if err != nil {
		return C.CString(marshalErrorJSON(err))
	}

	data, err := json.Marshal(header)
	if err != nil {
		return C.CString(marshalErrorJSON(err))
	}
	return C.CString(string(data))
}

type feeHistoryRequest struct {
	BlockCount        uint64    `json:"blockCount"`
	NewestBlock       string    `json:"newestBlock"`
	RewardPercentiles []float64 `json:"rewardPercentiles"`
}

//export WalletGetFeeHistory
func WalletGetFeeHistory(rpcURL *C.char, paramsJSON *C.char) *C.char {
	goRPC := C.GoString(rpcURL)
	goParamsStr := strings.TrimSpace(C.GoString(paramsJSON))

	var req feeHistoryRequest
	if goParamsStr != "" {
		if err := json.Unmarshal([]byte(goParamsStr), &req); err != nil {
			return C.CString(marshalErrorJSON(fmt.Errorf("invalid feeHistory params JSON: %w", err)))
		}
	}

	history, err := GetFeeHistory(goRPC, req.BlockCount, req.NewestBlock, req.RewardPercentiles)
	if err != nil {
		return C.CString(marshalErrorJSON(err))
	}

	data, err := json.Marshal(history)
	if err != nil {
		return C.CString(marshalErrorJSON(err))
	}
	return C.CString(string(data))
}

type ethBalanceResponse struct {
	Balance string `json:"balance,omitempty"`
	Error   string `json:"error,omitempty"`
}

//export GetETHBalance
func GetETHBalance(rpcURL *C.char, ownerAddress *C.char) *C.char {
	bal, err := GetBalance(C.GoString(rpcURL), C.GoString(ownerAddress))
	if err != nil {
		b, _ := json.Marshal(ethBalanceResponse{Error: err.Error()})
		return C.CString(string(b))
	}
	b, _ := json.Marshal(ethBalanceResponse{Balance: bal})
	return C.CString(string(b))
}

func marshalErrorJSON(err error) string {
	b, _ := json.Marshal(map[string]string{"error": err.Error()})
	return string(b)
}