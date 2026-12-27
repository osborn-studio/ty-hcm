// 人事资料、负责人说明和处置说明共用同一受控装配，客户端不能选择密钥簿。
package perstore

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
)

// EnterpriseVault 读旧版按实际资料定位，新写在业务事务中核查用途最新版本。
type EnterpriseVault interface {
	Reader(int64, string, int32) *per.Envelope                             // 只读已登记的企业和用途。
	Writer(context.Context, *ent.Tx, int64, string) (*per.Envelope, error) // 核对更高版和退役互斥。
}

// vaultContextKey 仅供运行时受控注入。
type vaultContextKey struct{}

// WithEnterpriseVault 正式装配只注入一次，不从请求头、载荷或测试入口选择用途。
func WithEnterpriseVault(ctx context.Context, v EnterpriseVault) context.Context {
	return context.WithValue(ctx, vaultContextKey{}, v)
}

// Vault 在事务或会话内按服务器核准的企业与用途取用。
func Vault(ctx context.Context) EnterpriseVault {
	v, _ := ctx.Value(vaultContextKey{}).(EnterpriseVault)
	return v
}
