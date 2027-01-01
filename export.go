package main

/*
#include <stdlib.h>
*/
import "C"
import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"unsafe"
)

type BridgeResponse struct {
	Result any      `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
}

func wrapResponse(res any, err error) *C.char {
	resp := BridgeResponse{Result: res}
	if err != nil {
		resp.Error = err.Error()
	}
	b, _ := json.Marshal(resp)
	return C.CString(string(b))
}

//// Export methods ////

//export FreeCString
func FreeCString(ptr *C.char) {
	C.free(unsafe.Pointer(ptr))
}

//export GetBlockByNumberCgo
func GetBlockByNumberCgo(rpcURL *C.char, block *C.char) *C.char {
	header, err := GetBlockByNumber(C.GoString(rpcURL), C.GoString(block))
	return wrapResponse(header, err)
}

//export GetBalanceCgo
func GetBalanceCgo(rpcURL *C.char, ownerAddress *C.char) *C.char {
	balance, err := GetBalance(C.GoString(rpcURL), C.GoString(ownerAddress))
	return wrapResponse(balance, err)
}

//export GetNonceCgo
func GetNonceCgo(rpcURL *C.char, address *C.char, tag *C.char) *C.char {
	nonce, err := GetNonce(C.GoString(rpcURL), C.GoString(address), C.GoString(tag))
	return wrapResponse(nonce, err)
}

type feeHistoryParams struct {
	BlockCount        uint64    `json:"blockCount"`
	NewestBlock       string    `json:"newestBlock"`
	RewardPercentiles []float64 `json:"rewardPercentiles"`
}

//export GetFeeHistoryCgo
func GetFeeHistoryCgo(rpcURL *C.char, paramsJSON *C.char) *C.char {
	var params feeHistoryParams
	if err := json.Unmarshal([]byte(C.GoString(paramsJSON)), &params); err != nil {
		return wrapResponse(nil, fmt.Errorf("getFeeHistory: invalid params: %w", err))
	}
	res, err := GetFeeHistory(C.GoString(rpcURL), params.BlockCount, params.NewestBlock, params.RewardPercentiles)
	return wrapResponse(res, err)
}

//export SignMessageCgo
func SignMessageCgo(key *C.char, message *C.char) *C.char {
	sig, err := SignMessage(C.GoString(key), C.GoString(message))
	return wrapResponse(sig, err)
}

//export SignTxCgo
func SignTxCgo(key *C.char, txJSON *C.char) *C.char {
	var tx Tx
	if err := json.Unmarshal([]byte(C.GoString(txJSON)), &tx); err != nil {
		return wrapResponse("", fmt.Errorf("signTx: invalid tx json: %w", err))
	}
	rawTxHex, err := SignTx(C.GoString(key), &tx)
	return wrapResponse(rawTxHex, err)
}

//export SignTypedV4Cgo
func SignTypedV4Cgo(keyHex *C.char, jsonStr *C.char) *C.char {
	sig, err := SignTypedV4(C.GoString(keyHex), C.GoString(jsonStr))
	return wrapResponse(sig, err)
}

//export SendRawTxCgo
func SendRawTxCgo(rpcURL *C.char, rawTxHex *C.char) *C.char {
	txHash, err := SendRawTx(C.GoString(rpcURL), C.GoString(rawTxHex))
	return wrapResponse(txHash, err)
}

/// Simulation & Estimate Gas

//export SimulateV1Cgo
func SimulateV1Cgo(rpcURL *C.char, reqJSON *C.char) *C.char {
	var req SimulateTxRequest
	if err := json.Unmarshal([]byte(C.GoString(reqJSON)), &req); err != nil {
		return wrapResponse(nil, fmt.Errorf("simulateV1: invalid request json: %w", err))
	}
	res, err := SimulateV1WithFallback(C.GoString(rpcURL), &req)
	return wrapResponse(res, err)
}

//export EstimateGasCgo
func EstimateGasCgo(rpcURL *C.char, reqJSON *C.char) *C.char {
	var req SimulateTxRequest
	if err := json.Unmarshal([]byte(C.GoString(reqJSON)), &req); err != nil {
		return wrapResponse(nil, fmt.Errorf("estimateGas: invalid request json: %w", err))
	}
	res, err := EstimateGas(C.GoString(rpcURL), &req)
	return wrapResponse(res, err)
}

/// Query & MultiCall

//export FetchTokenInfoCgo
func FetchTokenInfoCgo(rpcURL *C.char, tokenAddress *C.char) *C.char {
	info, err := FetchTokenInfo(C.GoString(rpcURL), C.GoString(tokenAddress))
	return wrapResponse(info, err)
}

//export FetchTokenInfoBatchCgo
func FetchTokenInfoBatchCgo(rpcURL *C.char, tokenAddressesJSON *C.char) *C.char {
	var addrs []string
	if err := json.Unmarshal([]byte(C.GoString(tokenAddressesJSON)), &addrs); err != nil {
		return wrapResponse(nil, fmt.Errorf("fetchTokenInfoBatch: invalid addresses json: %w", err))
	}
	infos, err := FetchTokenInfoBatch(C.GoString(rpcURL), addrs)
	return wrapResponse(infos, err)
}

//export FetchTokenBalanceBatchCgo
func FetchTokenBalanceBatchCgo(rpcURL *C.char, ownerAddress *C.char, tokenAddressesJSON *C.char) *C.char {
	var addrs []string
	if err := json.Unmarshal([]byte(C.GoString(tokenAddressesJSON)), &addrs); err != nil {
		return wrapResponse(nil, fmt.Errorf("fetchTokenBalanceBatch: invalid addresses json: %w", err))
	}
	balances, err := FetchTokenBalanceBatch(C.GoString(rpcURL), C.GoString(ownerAddress), addrs)
	return wrapResponse(balances, err)
}


//// Crypto

//export DeriveAddressCgo
func DeriveAddressCgo(privHex *C.char) *C.char {
	addr, err := DeriveAddress(C.GoString(privHex))
	return wrapResponse(addr, err)
}

type envelopePayload struct {
	MasterKeyHex string `json:"masterKeyHex"`
	KeystoreJSON string `json:"keystoreJSON"`
}

//export GenerateEnvelopeCgo
func GenerateEnvelopeCgo(password *C.char) *C.char {
	masterKey, keystoreJSON, err := GenerateEnvelope(C.GoString(password))
	if err != nil {
		return wrapResponse(nil, err)
	}
	res := &envelopePayload{
		MasterKeyHex: hex.EncodeToString(masterKey),
		KeystoreJSON: string(keystoreJSON),
	}
	return wrapResponse(res, nil)
}

//export UnlockEnvelopeCgo
func UnlockEnvelopeCgo(keystoreJSON *C.char, password *C.char) *C.char {
	masterKey, err := UnlockEnvelope([]byte(C.GoString(keystoreJSON)), C.GoString(password))
	if err != nil {
		return wrapResponse("", err)
	}
	return wrapResponse(hex.EncodeToString(masterKey), nil)
}

//export WrapEnvelopeCgo
func WrapEnvelopeCgo(masterKeyHex *C.char, newPassword *C.char) *C.char {
	cleanHex := strings.TrimPrefix(strings.TrimSpace(C.GoString(masterKeyHex)), "0x")
	masterKey, err := hex.DecodeString(cleanHex)
	if err != nil {
		return wrapResponse("", fmt.Errorf("wrapEnvelope: invalid master key hex: %w", err))
	}

	ksJSON, err := WrapEnvelope(masterKey, C.GoString(newPassword))
	if err != nil {
		return wrapResponse("", err)
	}
	return wrapResponse(string(ksJSON), nil)
}

//export EncryptDataCgo
func EncryptDataCgo(masterKeyHex *C.char, plaintext *C.char) *C.char {
	cleanKey := strings.TrimPrefix(strings.TrimSpace(C.GoString(masterKeyHex)), "0x")
	masterKey, err := hex.DecodeString(cleanKey)
	if err != nil {
		return wrapResponse("", fmt.Errorf("encryptData: invalid master key hex: %w", err))
	}

	cipherBytes, err := EncryptData(masterKey, []byte(C.GoString(plaintext)))
	if err != nil {
		return wrapResponse("", err)
	}
	return wrapResponse(base64.StdEncoding.EncodeToString(cipherBytes), nil)
}

//export DecryptDataCgo
func DecryptDataCgo(masterKeyHex *C.char, cipherBase64 *C.char) *C.char {
	cleanKey := strings.TrimPrefix(strings.TrimSpace(C.GoString(masterKeyHex)), "0x")
	masterKey, err := hex.DecodeString(cleanKey)
	if err != nil {
		return wrapResponse("", fmt.Errorf("decryptData: invalid master key hex: %w", err))
	}

	cipherBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(C.GoString(cipherBase64)))
	if err != nil {
		return wrapResponse("", fmt.Errorf("decryptData: invalid base64 ciphertext: %w", err))
	}

	plainBytes, err := DecryptData(masterKey, cipherBytes)
	if err != nil {
		return wrapResponse("", err)
	}
	return wrapResponse(string(plainBytes), nil)
}