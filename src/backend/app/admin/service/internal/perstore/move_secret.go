// 只接已在服务端核准的本企业密封设施。
package perstore

import (
	"context"
	"go-wind-admin/app/admin/service/internal/per"
)

// MoveDigest 未装配时不受理，不把原始参数带入错误。
func MoveDigest(ctx context.Context, tenant int64, body []byte) (string, error) {
	v, _ := ctx.Value(personnelVaultKey{}).(*per.Envelope)
	if v == nil {
		return "", ErrVaultUnavailable
	}
	return v.MoveDigest(tenant, body)
}
