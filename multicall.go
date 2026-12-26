package main

import "C"
import (
	"encoding/json"
	"fmt"
	"github.com/ntop001/mee"
	"github.com/ntop001/mee/gears"
	"math/big"
	"strings"
)

type TokenInfo struct {
	Symbol   string `json:"symbol"`
	Name     string `json:"name"`
	Decimals int64  `json:"decimals"`
}

// FetchTokenInfo 使用 mee/gears 单次 Multicall 查询代币 symbol、name 和 decimals
func FetchTokenInfo(rpcURL string, tokenAddress string) (*TokenInfo, error) {
	w3 := gears.NewMultiCallUrl("0xcA11bde05977b3631167028862bE2a173976CA11", rpcURL)

	calls := []gears.Call{
		{Target: tokenAddress, Data: "0x95d89b41"}, // symbol()
		{Target: tokenAddress, Data: "0x06fdde03"}, // name()
		{Target: tokenAddress, Data: "0x313ce567"}, // decimals()
	}

	results, err := w3.TryAggregate(false, calls)
	if err != nil {
		return nil, err
	}
	if len(results) < 3 {
		return nil, fmt.Errorf("unexpected multicall results count: %d", len(results))
	}
	return &TokenInfo{
		Symbol:   decodeStringWithMee(results[0]),
		Name:     decodeStringWithMee(results[1]),
		Decimals: mee.HexToInt64(results[2]),
	}, nil
}

// FetchTokenInfoBatch 单次 Multicall 批量查询多个代币/NFT 信息，返回 map[小写合约地址]TokenInfo
func FetchTokenInfoBatch(rpcURL string, tokenAddresses []string) ([]TokenInfo, error) {
	calls := make([]gears.Call, 0, len(tokenAddresses)*3)
	for _, addr := range tokenAddresses {
		calls = append(calls,
			gears.Call{Target: addr, Data: "0x95d89b41"}, // +0: symbol()
			gears.Call{Target: addr, Data: "0x06fdde03"}, // +1: name()
			gears.Call{Target: addr, Data: "0x313ce567"}, // +2: decimals()
		)
	}

	w3 := gears.NewMultiCallUrl("0xcA11bde05977b3631167028862bE2a173976CA11", rpcURL)
	results, err := w3.TryAggregate(false, calls)
	if err != nil {
		return nil, err
	}
	if len(results) < len(calls) {
		return nil, fmt.Errorf("unexpected TryAggregate results count: got %d, want %d", len(results), len(calls))
	}
	infos := make([]TokenInfo, len(tokenAddresses))
	for i := range tokenAddresses {
		offset := i * 3
		infos[i] = TokenInfo{
			Symbol:   decodeStringWithMee(results[offset+0]),
			Name:     decodeStringWithMee(results[offset+1]),
			Decimals: mee.HexToInt64(results[offset+2]),
		}
	}
	return infos, nil
}

func FetchTokenBalanceBatch(rpcURL string, ownerAddress string, tokenAddresses []string) ([]string, error) {
	if len(tokenAddresses) == 0 {
		return []string{}, nil
	}

	// 编码钱包地址参数 (32 字节左补零，去掉 0x 前缀)
	encodedOwner := mee.TmplEncode([]interface{}{ownerAddress}, "(address)")
	erc20Call := fmt.Sprintf("0x70a08231%s", encodedOwner)

	// 构建 multicall
	calls := make([]gears.Call, len(tokenAddresses))
	for i, token := range tokenAddresses {
		calls[i] = gears.Call{
			Target: token,
			Data:   erc20Call,
		}
	}
	// multi-call
	mc := gears.NewMultiCallUrl("0xcA11bde05977b3631167028862bE2a173976CA11", rpcURL)
	results, err := mc.TryAggregate(false, calls)
	if err != nil {
		return nil, fmt.Errorf("multicall aggregate failed: %w", err)
	}

	balances := make([]string, len(tokenAddresses))
	for i, hexRes := range results {
		balances[i] = parseHexUint256String(hexRes)
	}
	return balances, nil
}

// parseHexUint256String 将返回的 32 字节十六进制余额安全解析为十进制字符串（空或异常返回 "0"）
func parseHexUint256String(hexStr string) string {
	if strings.HasPrefix(hexStr, "0x") {
		hexStr = hexStr[2:]
	}
	if hexStr == "" {
		return "0"
	}
	val, ok := new(big.Int).SetString(hexStr, 16)
	if !ok {
		return "0"
	}
	return val.String()
}

func decodeStringWithMee(hexData string) string {
	if strings.HasPrefix(hexData, "0x") {
		hexData = hexData[2:]
	}
	if len(hexData) < 64 {
		return ""
	}
	if len(hexData) == 64 {
		decoded := string(mee.HexToBytes(hexData))
		return strings.TrimRight(decoded, "\x00")
	}
	decoded := mee.TmplDecode(hexData, "(string)")
	if len(decoded) > 0 {
		if str, ok := decoded[0].(string); ok {
			return strings.TrimSpace(str)
		}
	}
	return ""
}

/// Fallback if no MultiCall not exits ///

// FetchTokenInfoFallback 不依赖 Multicall3，直接使用原生 eth_call 并发查询代币信息
func FetchTokenInfoFallback(rpcURL string, tokenAddress string) (*TokenInfo, error) {
	addr := strings.ToLower(strings.TrimSpace(tokenAddress))
	if !strings.HasPrefix(addr, "0x") || len(addr) != 42 {
		return nil, fmt.Errorf("invalid token address: %s", tokenAddress)
	}
	// call name,symbol,decimal
	hexSymbol, err := callMethod(rpcURL, tokenAddress, "0x95d89b41")
	if err != nil {
		return nil, fmt.Errorf("symb: %v", err)
	}
	hexName, err := callMethod(rpcURL, tokenAddress, "0x06fdde03")
	if err != nil {
		return nil, fmt.Errorf("name: %v", err)
	}
	hexDecimal, err := callMethod(rpcURL, tokenAddress, "0x313ce567")
	if err != nil && !isExecutionRevertError(err) {
		return nil, fmt.Errorf("decm: %v", err)
	}
	var (
		symbol  = decodeStringWithMee(hexName)
		name    = decodeStringWithMee(hexSymbol)
		decimal = mee.HexToInt64(hexDecimal)
	)
	return &TokenInfo{
		Symbol:   symbol,
		Name:     name,
		Decimals: decimal,
	}, nil
}

func FetchTokenInfoBatchFallback(rpcURL string, tokenAddresses []string) ([]TokenInfo, error) {
	infos := make([]TokenInfo, len(tokenAddresses))
	for i, v := range tokenAddresses {
		info, err := FetchTokenInfoFallback(rpcURL, v)
		if err != nil {
			return nil, err
		}
		infos[i] = *info
	}
	return infos, nil
}

func callMethod(rpcURL string, tokenAddress string, method string) (string, error) {
	jsonStr, err := callRPC(rpcURL, "eth_call", []any{map[string]any{"to": tokenAddress, "data": method}, "latest"})
	if err != nil {
		return "", nil
	}
	result := unmarshalString(jsonStr)
	return result, nil
}

// isExecutionRevertError 判断错误是否属于 EVM 合约执行回滚（即方法不存在或合约主动 revert）
func isExecutionRevertError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "revert") ||
		strings.Contains(msg, "invalid opcode") ||
		strings.Contains(msg, "out of gas") ||
		strings.Contains(msg, "bad jump")
}

/// Export to C ///
// 统一跨语言返回信封结构
type cgoBridgeResponse struct {
	Data  any    `json:"data,omitempty"`
	Error string `json:"error,omitempty"`
}

func marshalBridgeResp(data any, err error) *C.char {
	var resp cgoBridgeResponse
	if err != nil {
		resp.Error = err.Error()
	} else {
		resp.Data = data
	}
	b, _ := json.Marshal(resp)
	return C.CString(string(b))
}

//export FetchTokenInfoCGO
func FetchTokenInfoCGO(rpcURL *C.char, tokenAddress *C.char) *C.char {
	info, err := FetchTokenInfo(C.GoString(rpcURL), C.GoString(tokenAddress))
	if err != nil {
		info, err = FetchTokenInfoFallback(C.GoString(rpcURL), C.GoString(tokenAddress))
	}
	return marshalBridgeResp(info, err)
}

//export FetchTokenInfoBatchCGO
func FetchTokenInfoBatchCGO(rpcURL *C.char, tokenAddressesJSON *C.char) *C.char {
	var addrs []string
	if err := json.Unmarshal([]byte(C.GoString(tokenAddressesJSON)), &addrs); err != nil {
		return marshalBridgeResp(nil, fmt.Errorf("invalid addresses JSON: %w", err))
	}
	list, err := FetchTokenInfoBatch(C.GoString(rpcURL), addrs)
	if err != nil {
		list, err = FetchTokenInfoBatchFallback(C.GoString(rpcURL), addrs)
	}
	return marshalBridgeResp(list, err)
}

type batchBalancesPayload struct {
	Owner  string   `json:"owner"`
	Tokens []string `json:"tokens"`
}

type batchBalancesResponse struct {
	Balances []string `json:"balances,omitempty"`
	Error    string   `json:"error,omitempty"`
}

//export FetchBalancesBatchCGO
func FetchBalancesBatchCGO(rpcURL *C.char, payloadJSON *C.char) *C.char {
	var payload batchBalancesPayload
	if err := json.Unmarshal([]byte(C.GoString(payloadJSON)), &payload); err != nil {
		return marshalBalancesResp(batchBalancesResponse{Error: "invalid payload json: " + err.Error()})
	}

	balances, err := FetchTokenBalanceBatch(C.GoString(rpcURL), payload.Owner, payload.Tokens)
	if err != nil {
		return marshalBalancesResp(batchBalancesResponse{Error: err.Error()})
	}

	return marshalBalancesResp(batchBalancesResponse{Balances: balances})
}

func marshalBalancesResp(resp batchBalancesResponse) *C.char {
	b, _ := json.Marshal(resp)
	return C.CString(string(b))
}