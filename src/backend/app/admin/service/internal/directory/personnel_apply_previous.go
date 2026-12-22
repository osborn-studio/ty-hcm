// 跨批次来源检查不使用文件名、行次序或物理批次号防重。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpergroup"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperitem"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perselect"
	"go-wind-admin/app/admin/service/internal/roles"
)

// applicationRef 只指向既有业务原单。
type applicationRef struct {
	record, revision int64
	state            string
}

// previous 按稳定来源域一次检索本组全部相关旧组。
func (a *applyRun) previous(x *importSession, g *ent.HcmPerGroup, data perfile.Group) (applicationRef, error) {
	keys := make([]string, len(data.Rows))
	for i, r := range data.Rows {
		keys[i] = sourceRef(r)
	}
	var ids []int64
	err := x.Tx.HcmPerItem.Query().Where(hcmperitem.TenantID(g.TenantID), hcmperitem.SourceSystem(a.cfg.Source),
		hcmperitem.SourceKeyIn(keys...), hcmperitem.GroupIDNEQ(g.ID)).Select(hcmperitem.FieldGroupID).Scan(x.ctx, &ids)
	if err != nil || len(ids) == 0 {
		return applicationRef{}, err
	}
	// 原来源在其他账套或部分行重合时一律冲突。
	old, err := x.Tx.HcmPerGroup.Query().Where(hcmpergroup.TenantID(g.TenantID), hcmpergroup.IDIn(ids...),
		hcmpergroup.StateIn("ACCEPTED", "APPLIED")).All(x.ctx)
	if err != nil || len(old) == 0 {
		return applicationRef{}, err
	}
	return x.original(g, old)
}

// original 只允许同内容、同版本、同一原经办人及绑定的原单。
func (x *importSession) original(g *ent.HcmPerGroup, old groupList) (applicationRef, error) {
	ref := applicationRef{*old[0].CaseID, *old[0].RevisionID, old[0].State}
	for _, r := range old {
		_, err := perselect.Replay(r.Digest, g.Digest, r.State)
		if err != nil || r.BookID != g.BookID || r.GroupKey != g.GroupKey || *r.RevisionID != ref.revision || *r.CaseID != ref.record {
			return applicationRef{}, roles.ErrConflict
		}
	}
	// 返回原单之前核对当前绑定及办理门店。
	ok, err := x.Tx.HcmRevision.Query().Where(hcmrevision.ID(ref.revision), hcmrevision.CaseID(ref.record),
		hcmrevision.BookID(g.BookID), hcmrevision.TenantID(g.TenantID), hcmrevision.SubjectKey(x.store),
		hcmrevision.OwnerMemberID(x.access.q.Member), hcmrevision.OwnerBindingID(x.binding)).Exist(x.ctx)
	if err != nil {
		return applicationRef{}, err
	}
	if !ok {
		return applicationRef{}, roles.ErrConflict
	}
	return ref, nil
}
