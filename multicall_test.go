package main

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func Test_FetchERC20Meta(t *testing.T)  {
	// USDC
	address := "0xA0b86991c6218b36c1d19D4a2e9Eb0cE3606eB48"

	// fetch
	metadata, err := FetchTokenInfo(os.Getenv("WEB3RPC_URL"), address)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println("get metadata:", metadata)
}

func Test_FetchERC721Meta(t *testing.T)  {
	// ERC721
	address := "0xf061ce71fb0371316e256b45c0b21b35d0e32f21"

	// fetch
	metadata, err := FetchTokenInfo(os.Getenv("WEB3RPC_URL"), address)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println("get metadata:", metadata)
}

func Test_FetchTokenInfoBatch(t *testing.T)  {
	tokens := []string {
		"0xf061ce71fb0371316e256b45c0b21b35d0e32f21", // NFT
		"0xA0b86991c6218b36c1d19D4a2e9Eb0cE3606eB48", // USDC
	}
	results, err := FetchTokenInfoBatch(os.Getenv("WEB3RPC_URL"), tokens)
	if err != nil {
		t.Fatal(err)
	}
	for i, v := range results {
		fmt.Println(i, ":", v)
	}
}

/// fallback

func Test_FetchERC20InfoFallback(t *testing.T)  {
	// USDC
	address := "0xA0b86991c6218b36c1d19D4a2e9Eb0cE3606eB48"

	// fetch
	metadata, err := FetchTokenInfoFallback(os.Getenv("WEB3RPC_URL"), address)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println("get metadata:", metadata)
}

func Test_FetchERC721Fallback(t *testing.T)  {
	// ERC721
	address := "0xf061ce71fb0371316e256b45c0b21b35d0e32f21"

	// fetch
	metadata, err := FetchTokenInfoFallback(os.Getenv("WEB3RPC_URL"), address)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println("get metadata:", metadata)
}

func Test_FetchTokenInfoBatchFallback(t *testing.T)  {
	tokens := []string {
		"0xf061ce71fb0371316e256b45c0b21b35d0e32f21", // NFT
		"0xA0b86991c6218b36c1d19D4a2e9Eb0cE3606eB48", // USDC
	}
	results, err := FetchTokenInfoBatchFallback(os.Getenv("WEB3RPC_URL"), tokens)
	if err != nil {
		t.Fatal(err)
	}
	for i, v := range results {
		fmt.Println(i, ":", v)
	}
}

func Test_FetchTokenBalanceBatch(t *testing.T) {
	tokens := []string {
		"0xA0b86991c6218b36c1d19D4a2e9Eb0cE3606eB48", // USDc
		"0xc02aaa39b223fe8d0a0e5c4f27ead9083c756cc2", // wETH
	}
	owner := "0xd8dA6BF26964aF9D7eEd9e03E53415D37aA96045"
	results, err := FetchTokenBalanceBatch(os.Getenv("WEB3RPC_URL"), owner, tokens)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println("get balances:", len(results))
	for i, v := range results {
		fmt.Println(i, ":", v)
	}
}

func init() {
	// Load .env from root if has one
	envs, err := getEnv(".env")
	if err != nil {
		return
	}
	for k, v := range envs {
		_ = os.Setenv(k, v)
	}
}

func getEnv(filename string) (map[string]string, error) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(string(data), "\n")
	envs := make(map[string]string)
	for _, v := range lines {
		if kv := strings.Split(v, "="); len(kv) == 2  {
			envs[kv[0]] = strings.Trim(kv[1], "\"")
		}
	}
	return envs, nil
}