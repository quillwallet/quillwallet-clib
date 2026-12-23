package main

import (
	"fmt"
	"testing"
)

func Test_Envelope(t *testing.T) {
	// 模拟: 用户输入密码
	password := "MyStrongPass123!_x7K#9mP2$vL8@qR4"

	// 生成信封
	masterKey, ksJSON, err := GenerateEnvelope(password)
	if err != nil {
		t.Fatal(err)
	}

	// 拆开信封
	data, err := UnlockEnvelope(ksJSON, password)
	if err != nil {
		t.Fatal(err)
	}

	if len(masterKey) != len(data) {
		t.Fatal()
	}

	fmt.Printf("主密钥长度: %d 字节\n", len(masterKey))
	fmt.Printf("Keystore:\n%s\n", string(ksJSON))
}

func Test_Decrypt(t *testing.T) {
	// 模拟: 用户输入密码
	password := "MyStrongPass123!MyStrongPass123!"
	cypherText := "here is plain text"

	// 加密
	data, err := EncryptData([]byte(password), []byte(cypherText))
	if err != nil {
		t.Fatal(err)
	}
	txt, err := DecryptData([]byte(password), data)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println("get text:", string(txt))
}