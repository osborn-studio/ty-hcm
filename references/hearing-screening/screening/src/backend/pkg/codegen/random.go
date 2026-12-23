// Package codegen 提供业务凭码的随机生成公共能力（DRY，回访核销码与券核销码共用）。
package codegen

import (
	"crypto/rand"
	"math/big"
)

// RandomDigits8 用 crypto/rand 生成 8 位 [0-9] 纯数字字符串（禁 math/rand，防伪随机可预测）。
// 8 位码空间 10^8，调用方负责唯一性校验与冲突重试（回访核销码 FOL-R07 / 券核销码 CV-R01）。
func RandomDigits8() (string, error) {
	const digits = "0123456789"
	// 每位独立从 [0,10) 取安全随机下标
	max := big.NewInt(int64(len(digits)))
	b := make([]byte, 8)
	for i := range b {
		idx, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		b[i] = digits[idx.Int64()]
	}
	return string(b), nil
}
