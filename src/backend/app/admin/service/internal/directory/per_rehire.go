// 复聘复制同时受原任职门店、原工作账套和新发单矩阵限制。
package directory

import (
	"context"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// rehireAccess 本次经办必须可办原店并获准查原工作，原文仅密封给本人。
func (r personnelRead) rehireAccess(ctx context.Context, job *ent.HcmPerEmployment, seg *ent.HcmPerSegment) (per.FieldMatrix, error) {
	key := fmt.Sprint(seg.OrgID)
	if job.OriginBookID != r.q.Book || seg.OriginBookID != r.q.Book || !r.matchStoreKey(key, "entry") {
		return nil, nil
	}
	fields, err := perstore.LoadFieldVersions(ctx, r.db, job.TenantID, []string{job.EmployerKey})
	if err != nil {
		return nil, err
	}
	v, ok := fields.Resolve(job.EmployerKey, seg.OrgID)
	if !ok {
		return nil, nil
	}
	return r.rehireMatrix(job, seg, v)
}

// rehireMatrix 原店当日必须有完整名册权限，显式收回优先。
func (r personnelRead) rehireMatrix(job *ent.HcmPerEmployment, seg *ent.HcmPerSegment, v perstore.FieldVersion) (per.FieldMatrix, error) {
	key := fmt.Sprint(seg.OrgID)
	items := personnelItems(r.cat)
	q := r.q
	q.Date = seg.ValidFrom.Format(time.DateOnly)
	for _, row := range r.proof.Rows {
		it := items[row.ItemID]
		if row.Kind != "STORE" || row.Key != key || row.Group != "" && row.Group != seg.PayGroup || r.proof.Denied(r.cat, it.ID, row.ObjectID) {
			continue
		}
		// 必须由同一条离职名册授权覆盖原工作与字段范围。
		grant, ok := r.rosterPermit(row, it, "EXITED")
		if ok && grant.Action == "roster" && grant.limitFields(job.EmployerKey, v).allowed(q) {
			return v.Matrix, nil
		}
	}
	return nil, nil
}
