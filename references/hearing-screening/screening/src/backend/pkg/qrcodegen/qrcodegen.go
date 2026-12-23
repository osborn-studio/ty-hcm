// Package qrcodegen 门店/活动通用的二维码与验证码生成工具（总 PRD 决议 D-05）。
package qrcodegen

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"math/big"
)

// verifyCodeCharset 验证码字符集：数字 + 小写字母（STO-R07）
const verifyCodeCharset = "0123456789abcdefghijklmnopqrstuvwxyz"

// VerifyCodeLength 验证码长度
const VerifyCodeLength = 8

// storeQrType 门店码 JSON 标识符（小程序 parseScanResult 按此字段区分门店码）
const storeQrType = "S"

// GenerateVerifyCode 使用加密安全随机源生成 8 位验证码（STO-R07）
func GenerateVerifyCode() (string, error) {
	buf := make([]byte, VerifyCodeLength)
	// 逐位从字符集中加密安全地取随机字符
	for i := range buf {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(verifyCodeCharset))))
		if err != nil {
			return "", fmt.Errorf("生成验证码随机数失败: %w", err)
		}
		buf[i] = verifyCodeCharset[n.Int64()]
	}
	return string(buf), nil
}

// storeQrPayload 门店二维码 JSON 载荷（t=type, s=storeId, v=verifyCode）。
// JSON 格式避免 uni.scanCode 将 pages/ 路径误判为小程序页面跳转。
type storeQrPayload struct {
	Type string `json:"t"`
	SID  uint32 `json:"s"`
	Code string `json:"v,omitempty"`
}

// BuildStoreQrContent 组装门店二维码内容：JSON 格式 {"t":"S","s":storeId,"v":"verifyCode"}（STO-R08）。
// JSON 格式经 uni.scanCode 返回原始字符串，小程序 parseScanResult 按 t=S 识别为门店码。
func BuildStoreQrContent(storeId uint32, verifyCode string) string {
	p := storeQrPayload{Type: storeQrType, SID: storeId, Code: verifyCode}
	b, _ := json.Marshal(p)
	return string(b)
}
