package main

import "C"
import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"strings"

	"github.com/ntop001/mee"
)

const (
	nativeETHVirtualAddr = "0xeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
	transferTopic0       = "0xddf252ad1be2c89b69c2b068fc378daa952ba7f163c4a11628f55a4df523b3ef"
)

// SimulateTxRequest 接收来自 Swift 的待签名交易参数
type SimulateTxRequest struct {
	RPCURL   string `json:"rpcUrl"`
	From     string `json:"from"`
	To       string `json:"to"`
	ValueHex string `json:"valueHex"`
	DataHex  string `json:"dataHex"`
	GasHex   string `json:"gasHex,omitempty"`
}

// AssetChangeItem 单项资产净变动结果
type AssetChangeItem struct {
	AssetType       string `json:"assetType"`         // "ETH" | "ERC20" | "ERC721"
	ContractAddress string `json:"contractAddress"`   // "ETH" 或 0x 合约地址
	TokenID         string `json:"tokenId,omitempty"` // 仅 ERC721 时有值（十进制编号）
	RawDelta        string `json:"rawDelta"`          // 带符号十进制最小单位差值（ERC721 为 "1" 或 "-1"）
	IsPositive      bool   `json:"isPositive"`
}

// SimulateTxResult 返回给 Swift 渲染的最终结果
type SimulateTxResult struct {
	Status       string            `json:"status"` // "success" | "reverted" | "failure" | estimated
	RevertReason string            `json:"revertReason,omitempty"`
	GasUsed      uint64            `json:"gasUsed"`
	Changes      []AssetChangeItem `json:"changes"`
}

type simCallResult struct {
	ReturnData string   `json:"returnData"`
	Logs       []simLog `json:"logs"`
	GasUsed    string   `json:"gasUsed"`
	Status     string   `json:"status"`
	Error      struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    string `json:"data"`
	} `json:"error"`
}

func SimulateTransaction(req *SimulateTxRequest, block ...string) (*SimulateTxResult, error) {
	req.From = strings.ToLower(strings.TrimSpace(req.From))
	req.To = strings.ToLower(strings.TrimSpace(req.To))
	if req.ValueHex == "" {
		req.ValueHex = "0x0"
	}
	if req.DataHex == "" {
		req.DataHex = "0x"
	}
	txCall := map[string]any{
		"from":  req.From,
		"value": req.ValueHex,
		"data":  req.DataHex,
	}
	if req.To != "" {
		txCall["to"] = req.To
	}
	if req.GasHex != "" {
		txCall["gas"] = req.GasHex
	}

	// set block
	blockTag := "latest"
	if len(block) > 0 {
		blockTag = block[0]
	}

	// run simulate
	params := []any{
		map[string]any{
			"blockStateCalls": []any{ map[string]any{"calls": []any{txCall}} },
			"traceTransfers": true,
			"validation":     false,
		},
		blockTag,
	}
	rawResult, err := callRPC(req.RPCURL, "eth_simulateV1", params)
	if err != nil {
		// unsupported
		if isMethodUnsupported(err) {
			return &SimulateTxResult{ Status: "unsupported" }, err
		}
		// evm
		if strings.HasPrefix(err.Error(), "evm:") {
			return &SimulateTxResult{
				Status:       "reverted",
				RevertReason: strings.TrimPrefix(err.Error(), "evm:"),
				GasUsed:      0,
			}, nil
		}
		return &SimulateTxResult{ Status: "failure" }, err
	}

	// parse result
	var blocks []struct {
		Calls []simCallResult `json:"calls"`
	}
	if err := json.Unmarshal(rawResult, &blocks); err != nil {
		return nil, err
	}
	if len(blocks) == 0 || len(blocks[0].Calls) == 0 {
		return nil, fmt.Errorf("empty simulation result")
	}

	callRes := blocks[0].Calls[0]
	gasUsed := parseHexUint64(callRes.GasUsed)

	// fail
	if callRes.Status == "0x0" {
		return &SimulateTxResult{
			Status:       "reverted",
			RevertReason: decodeRevertReason(callRes),
			GasUsed:      gasUsed,
		}, nil
	}

	// success
	return &SimulateTxResult{
		Status:  "success",
		GasUsed: gasUsed,
		Changes: aggregateAssetChanges(callRes.Logs, req.From),
	}, nil
}

type simLog struct {
	Address string   `json:"address"`
	Topics  []string `json:"topics"`
	Data    string   `json:"data"`
}

type aggregatedEntry struct {
	assetType       string
	contractAddress string
	tokenID         string
	delta           *big.Int
}

// aggregateAssetChanges 统一识别 ETH、ERC20 (len(topics)==3) 与 ERC721 (len(topics)==4) 并计算净变动
func aggregateAssetChanges(logs []simLog, userAddr string) []AssetChangeItem {
	userPadded := padAddress32(userAddr)
	entries := make(map[string]*aggregatedEntry)
	var orderedKeys []string

	for _, lg := range logs {
		if len(lg.Topics) < 3 || !strings.EqualFold(lg.Topics[0], transferTopic0) {
			continue
		}

		fromTopic := strings.ToLower(lg.Topics[1])
		toTopic := strings.ToLower(lg.Topics[2])
		if fromTopic != userPadded && toTopic != userPadded {
			continue
		}

		rawAddr := strings.ToLower(lg.Address)
		var (
			aggKey   string
			aType    string
			dispAddr string
			tokenID  string
			amount   *big.Int
		)

		if len(lg.Topics) == 4 {
			// ERC-721: Transfer(address indexed from, address indexed to, uint256 indexed tokenId)
			aType = "ERC721"
			dispAddr = rawAddr
			tokenID = parseHexBigInt(lg.Topics[3]).String()
			aggKey = rawAddr + ":" + tokenID
			amount = big.NewInt(1)
		} else {
			// ETH 或 ERC-20: Transfer(address indexed from, address indexed to, uint256 value)
			amount = parseHexBigInt(lg.Data)
			if amount.Sign() == 0 {
				continue
			}
			if rawAddr == nativeETHVirtualAddr {
				aType = "ETH"
				dispAddr = "ETH"
			} else {
				aType = "ERC20"
				dispAddr = rawAddr
			}
			aggKey = dispAddr
		}

		entry, exists := entries[aggKey]
		if !exists {
			entry = &aggregatedEntry{
				assetType:       aType,
				contractAddress: dispAddr,
				tokenID:         tokenID,
				delta:           big.NewInt(0),
			}
			entries[aggKey] = entry
			orderedKeys = append(orderedKeys, aggKey)
		}

		if toTopic == userPadded {
			entry.delta.Add(entry.delta, amount)
		}
		if fromTopic == userPadded {
			entry.delta.Sub(entry.delta, amount)
		}
	}

	var items []AssetChangeItem
	for _, key := range orderedKeys {
		entry := entries[key]
		if entry.delta.Sign() == 0 {
			continue
		}
		items = append(items, AssetChangeItem{
			AssetType:       entry.assetType,
			ContractAddress: entry.contractAddress,
			TokenID:         entry.tokenID,
			RawDelta:        entry.delta.String(),
			IsPositive:      entry.delta.Sign() > 0,
		})
	}
	return items
}

// isMethodUnsupported 判断 RPC 错误是否表示节点不支持该方法
func isMethodUnsupported(err error) bool {
	re, ok := err.(*RpcError)
	if !ok {
		return false
	}
	if re.Code == -32601 {
		return true
	}
	msg := strings.ToLower(re.Message)
	return strings.Contains(msg, "method not found") ||
		strings.Contains(msg, "does not exist") ||
		strings.Contains(msg, "is not available") ||
		strings.Contains(msg, "not supported") ||
		strings.Contains(msg, "unsupported method")
}

func decodeRevertReason(call simCallResult) string {
	// 1. extract message
	msg := strings.TrimSpace(call.Error.Message)
	cleanMsg := strings.TrimSpace(strings.TrimPrefix(msg, "execution reverted:"))
	if cleanMsg != "" && !strings.EqualFold(cleanMsg, "execution reverted") {
		return cleanMsg
	}
	// 2. extract Data
	if decoded := decodeRevertData(call.Error.Data); decoded != "" {
		return decoded
	}
	// 3. decode return data
	if decoded := decodeRevertData(call.ReturnData); decoded != "" {
		return decoded
	}
	return "Execution Reverted"
}

func decodeRevertData(returnHex string) string {
	b, err := hex.DecodeString(strings.TrimPrefix(returnHex, "0x"))
	if err != nil || len(b) < 4 {
		return ""
	}
	// Error(string) selector: 0x08c379a0
	if hex.EncodeToString(b[:4]) == "08c379a0" && len(b) >= 68 {
		strLen := int(new(big.Int).SetBytes(b[36:68]).Int64())
		if strLen > 0 && 68+strLen <= len(b) {
			return string(b[68 : 68+strLen])
		}
	}
	return ""
}

func padAddress32(addr string) string {
	clean := strings.ToLower(strings.TrimPrefix(addr, "0x"))
	if len(clean) > 40 {
		clean = clean[len(clean)-40:]
	}
	return "0x" + strings.Repeat("0", 64-len(clean)) + clean
}

/// Fallback if eth_simulateV1 is unavailable

// SimulateTransactionFallback 当节点不支持 eth_simulateV1 时，降级使用全网通用的 eth_estimateGas 检测交易是否会 Revert
func SimulateTransactionFallback(req *SimulateTxRequest, block ...string) (*SimulateTxResult, error) {
	req.From = strings.ToLower(strings.TrimSpace(req.From))
	req.To = strings.ToLower(strings.TrimSpace(req.To))
	if req.RPCURL == "" || !strings.HasPrefix(req.From, "0x") || len(req.From) != 42 {
		return nil, fmt.Errorf("invalid simulation request parameters")
	}
	if req.ValueHex == "" {
		req.ValueHex = "0x0"
	}
	if req.DataHex == "" {
		req.DataHex = "0x"
	}

	txObj := map[string]any{
		"from":  req.From,
		"value": req.ValueHex,
		"data":  req.DataHex,
	}
	if req.To != "" {
		txObj["to"] = req.To
	}

	// set block
	blockTag := "latest"
	if len(block) > 0 {
		blockTag = block[0]
	}

	// 调用全网 100% 支持的 eth_estimateGas
	rawGasHex, err := callRPC(req.RPCURL, "eth_estimateGas", []any{txObj, blockTag})
	if err != nil {
		// 1. 若属于合约执行回滚（execution reverted），明确拦截并返回 reverted 状态与原因
		if isExecutionRevertError(err) {
			return &SimulateTxResult{
				Status:       "reverted",
				RevertReason: extractEstimateRevertMessage(err),
				GasUsed:      0,
			}, nil
		}
		// 2. 其它非网络错误, 也以 reverted 返回
		if strings.HasPrefix(err.Error(), "evm:") {
			return &SimulateTxResult{
				Status:       "reverted",
				RevertReason: strings.TrimPrefix(err.Error(), "evm:"),
				GasUsed:      0,
			}, nil
		}
		// 2. 若为网络超时或节点异常，向上返回 error
		return nil, err
	}

	//cleanGasHex := strings.Trim(strings.TrimSpace(unmarshalString(rawGasHex)), "\"")
	gasUsed := mee.HexToInt64(unmarshalString(rawGasHex))

	// 估算成功，返回明确状态 "estimated"（告知调用端未做资产变化仿真）
	return &SimulateTxResult{
		Status:  "estimated",
		GasUsed: uint64(gasUsed),
		Changes: nil,
	}, nil
}

// extractEstimateRevertMessage 从 eth_estimateGas 返回的 RPC 错误信息中提取可读的 Revert 原因
func extractEstimateRevertMessage(err error) string {
	if err == nil {
		return "合约执行回滚 (Execution Reverted)"
	}
	msg := err.Error()
	lower := strings.ToLower(msg)
	if idx := strings.Index(lower, "execution reverted:"); idx != -1 {
		reason := strings.TrimSpace(msg[idx+len("execution reverted:"):])
		if reason != "" {
			return reason
		}
	}
	return "合约执行回滚 (Execution Reverted)"
}


//export SimulateV1
func SimulateV1(reqJSON *C.char) *C.char {
	var req SimulateTxRequest
	if err := json.Unmarshal([]byte(C.GoString(reqJSON)), &req); err != nil {
		out, _ := json.Marshal(SimulateTxResult{Status: "failure"})
		return C.CString(string(out))
	}

	res, err := SimulateTransaction(&req)
	if err != nil {
		fmt.Println("simulate result:", err)

		// 2. 若节点不支持 eth_simulateV1 自动降级为 eth_estimateGas
		if res != nil && res.Status == "unsupported" {
			res, err = SimulateTransactionFallback(&req)
		}
		if err != nil {
			out, _ := json.Marshal(SimulateTxResult{Status: "failure", RevertReason: err.Error()})
			return C.CString(string(out))
		}
	}

	out, _ := json.Marshal(res)
	return C.CString(string(out))
}

//export EstimateGas
func EstimateGas(reqJSON *C.char) *C.char  {
	var req SimulateTxRequest
	if err := json.Unmarshal([]byte(C.GoString(reqJSON)), &req); err != nil {
		out, _ := json.Marshal(SimulateTxResult{Status: "failure"})
		return C.CString(string(out))
	}

	// 2. 若节点不支持 eth_simulateV1 或调用失败，自动降级为 eth_estimateGas
	res, err := SimulateTransactionFallback(&req)
	if err != nil {
		out, _ := json.Marshal(SimulateTxResult{Status: "failure"})
		return C.CString(string(out))
	}

	out, _ := json.Marshal(res)
	return C.CString(string(out))
}