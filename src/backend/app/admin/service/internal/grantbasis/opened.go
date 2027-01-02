// 正式库总是先装结构，后开通企业。安装时还没有企业可清点，所以全新的企业在开通时验收。
package grantbasis

import (
	"context"
	"crypto/rand"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/tenant"
)

// VerifyOpened 只供开通程序在同一事务里为刚建立的企业调用。它没有任何旧授权，正式目录下直接验收。
// 兼容结构不写，仍由正式安装时清点。
func VerifyOpened(ctx context.Context, tx *ent.Tx, id int64) error {
	formal, err := tx.Tenant.Query().Where(tenant.ID(uint32(id)), func(s *sql.Selector) { s.Where(sql.ExprP(installed)) }).Exist(ctx)
	if err != nil || !formal {
		return err
	}
	// 事件的写法与受控安装完全一致，核权只认这一种记录。
	return tx.HcmEvent.Create().SetTenantID(id).SetTraceID(rand.Text()).SetActorKey("PER_INSTALL").SetObjectKey("0011").
		SetEventCode("PER_GRANTS_VERIFIED").SetOutcome("COMPLETED").SetDetails([]byte("{}")).Exec(ctx)
}
