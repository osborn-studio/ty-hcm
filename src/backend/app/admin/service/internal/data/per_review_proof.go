// 核查引用除账套外，还须与本次修订、实际核查身份和代理一致。
package data

import (
	"context"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	evidence "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/roles"
)

// reviewProofScope 来自同一命令已复核的核查人和修订，不接受客户端自报身份。
type reviewProofScope struct {
	tenant    int64  // 所属企业
	book      int64  // 办理账套
	revision  int64  // 当前修订
	member    int64  // 实际核查成员
	binding   int64  // 当前绑定
	actor     string // 实际自然人
	principal string // 被代理人
}

// verify 按主键一次锁定相关凭据，逐件用途、当前权限及展示事实由原件服务另验。
func (k reviewProofScope) verify(ctx context.Context, tx *ent.Tx, ids ...int64) error {
	principal := evidence.PrincipalKeyIsNil()
	if k.principal != "" {
		principal = evidence.PrincipalKey(k.principal)
	}
	// 同一份证据可覆盖多个项目，比较去重后的完整集合。
	keys := slices.Clone(ids)
	slices.Sort(keys)
	keys = slices.Compact(keys)
	rows, err := tx.HcmPerEvidence.Query().Where(evidence.TenantID(k.tenant), evidence.BookID(k.book), evidence.RevisionID(k.revision),
		evidence.MemberID(k.member), evidence.BindingID(k.binding), evidence.ActorKey(k.actor), principal, evidence.IDIn(keys...)).
		Order(ent.Asc(evidence.FieldID)).ForShare().IDs(ctx)
	if err == nil && (len(keys) == 0 || !slices.Equal(keys, rows)) {
		return roles.ErrConflict
	}
	return err
}
