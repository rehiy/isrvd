package webssh

import (
	"crypto/cipher"
	"errors"
	"strings"

	"isrvd/pkgs/helper"
)

// SSH 密码/私钥轻量落盘加密：密钥由 dataSecret 派生，仅防止文件被直接查看时泄露明文。
// 无前缀的值视为历史明文，下次保存时自动加密。

// sealSecret 加密敏感字段，空值不处理。
func sealSecret(aead cipher.AEAD, plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	return helper.SealSecret(aead, plain)
}

// openSecret 解密敏感字段，无加密前缀的历史明文原样返回。
func openSecret(aead cipher.AEAD, value string) (string, error) {
	if !strings.HasPrefix(value, helper.SecretPrefix) {
		return value, nil
	}
	plain, err := helper.OpenSecret(aead, value)
	if err != nil {
		return "", errors.New("SSH 认证信息解密失败，数据加密密钥可能已变更")
	}
	return plain, nil
}
