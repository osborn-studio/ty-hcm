// 在统一 Viewer 接口上绑定服务端已核实的企业身份。
package viewer

import (
	"context"
	"github.com/tx7do/go-crud/viewer"
)

// member 只提供身份，业务权限由独立的五维策略校验。
type member struct {
	viewer.Context
	uid    uint32 // 平台账号
	tenant uint32 // 企业
}

// WithMember 无有效成员时显式清除继承的视图。
func WithMember(ctx context.Context, userID, tenantID uint32) context.Context {
	base := viewer.NewNoopContext()
	if userID == 0 || tenantID == 0 {
		return viewer.WithContext(ctx, base)
	}
	return viewer.WithContext(ctx, member{base, userID, tenantID})
}

// UserID 返回核实后的账号。
func (m member) UserID() uint64 { return uint64(m.uid) }

// TenantID 返回当前企业。
func (m member) TenantID() uint64 { return uint64(m.tenant) }

// IsTenantContext 只用于当前企业。
func (m member) IsTenantContext() bool { return true }

// ShouldAudit 成员操作应审计。
func (m member) ShouldAudit() bool { return true }
