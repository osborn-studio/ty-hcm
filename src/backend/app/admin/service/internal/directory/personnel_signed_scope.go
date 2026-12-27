// 已被签发片引用的期间不原地缩短，保留原行与原期间并另立当前版本。
package directory

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperslice"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersliceproof"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
)

// signedScope 复用同一签发证据回查，调薪和离职按相同语义判断能否原地缩短。
type signedScope struct {
	Tx     *ent.Tx         // 当前办理事务
	Ctx    context.Context // 当前事务上下文
	Tenant int64           // 企业
}

// frozen 指定对象在新上界之后是否仍被签发片覆盖。按使用主号传入 UseID，
// 按待遇行传入 PayID，两处共用同一判定，不放宽签发时的覆盖校验。
func (s signedScope) frozen(id int64, bound time.Time, by func(int64) predicate.HcmPerSliceProof) (bool, error) {
	rows, err := s.Tx.HcmPerSliceProof.Query().Where(hcmpersliceproof.TenantID(s.Tenant), by(id)).All(s.Ctx)
	if err != nil || len(rows) == 0 {
		return false, err
	}
	// 越界与否只看原片实际覆盖到的交集上界。
	ids := make([]int64, 0, len(rows))
	for _, v := range rows {
		ids = append(ids, v.SliceID)
	}
	return s.Tx.HcmPerSlice.Query().Where(hcmperslice.TenantID(s.Tenant), hcmperslice.IDIn(ids...),
		hcmperslice.UntilDayGT(bound)).Exist(s.Ctx)
}
