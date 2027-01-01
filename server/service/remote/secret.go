package remote

import (
	"crypto/cipher"
	"errors"

	"isrvd/pkgs/helper"
)

// SSH 密码/私钥轻量落盘加密：密钥由 dataSecret 派生，仅防止文件被直接查看时泄露明文。

// sealSecret 加密敏感字段，空值不处理。
func sealSecret(aead cipher.AEAD, plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	return helper.SealSecret(aead, plain)
}

// openSecret 解密敏感字段，空值无需解密。
func openSecret(aead cipher.AEAD, value string) (string, error) {
	if value == "" {
		return value, nil
	}
	plain, err := helper.OpenSecret(aead, value)
	if err != nil {
		return "", errors.New("远程认证信息解密失败，数据加密密钥可能已变更")
	}
	return plain, nil
}
