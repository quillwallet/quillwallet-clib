package main

import (
	"encoding/hex"
	"fmt"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ntop001/mee"
	"os"
	"testing"
)

func Test_GetBlockByNumber(t *testing.T) {
	header, err := GetBlockByNumber(os.Getenv("WEB3RPC_URL"), "latest")
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println("number:", mee.HexToInt64(header.Number))
	fmt.Println("timestamp:", mee.HexToInt64(header.Timestamp))
	fmt.Println("hash:", header.Hash)
	fmt.Println("base fee:", mee.HexToInt64(header.BaseFeePerGas))
}

func Test_GetFeeHistory(t *testing.T) {
	history, err := GetFeeHistory(os.Getenv("WEB3RPC_URL"), 1, "", []float64{ 50, 90})
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println("get base fee:", mee.HexToInt64(history.BaseFeePerGas[0]))
	fmt.Println("get block ratio:", history.GasUsedRatio[0])
	fmt.Println("get rewards 50:", mee.HexToInt64(history.Reward[0][0]))
	fmt.Println("get rewards 90:", mee.HexToInt64(history.Reward[0][1]))
}

func Test_GetBalance(t *testing.T) {
	balance, err := GetBalance(os.Getenv("WEB3RPC_URL"), "0xd8dA6BF26964aF9D7eEd9e03E53415D37aA96045")
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println("get balance:", balance)
}

func Test_GetNonce(t *testing.T) {
	nonce, err := GetNonce(os.Getenv("WEB3RPC_URL"), "0xd8dA6BF26964aF9D7eEd9e03E53415D37aA96045", "")
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println("get nonce:", nonce)
}

func Test_SignMessage(t *testing.T) {
	key, _ := getRandomKey()
	fmt.Println("get key:", key)

	// sign
	result, err := SignMessage(key, "hello")
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println("sign result:", result)
}

func getRandomKey() (string, error) {
	key, err := crypto.GenerateKey()
	if err != nil {
		return "", err
	}
	data := crypto.FromECDSA(key)
	return hex.EncodeToString(data), nil
}