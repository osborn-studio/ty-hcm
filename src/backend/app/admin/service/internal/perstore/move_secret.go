// 只接已在服务端核准的本企业密封设施。
package perstore

import (
	"context"
)

// MoveDigest 未装配时不受理，不把原始参数带入错误。
func MoveDigest(ctx context.Context, tenant int64, body []byte) (string, error) {
	facility := Vault(ctx)
	if facility == nil {
		return "", ErrVaultUnavailable
	}
	// 只用已登记的同企业说明用途计算受理摘要，不借用工资读权。
	v := facility.Reader(tenant, decisionReason, 0)
	if v == nil {
		return "", ErrVaultUnavailable
	}
	return v.MoveDigest(tenant, body)
}
