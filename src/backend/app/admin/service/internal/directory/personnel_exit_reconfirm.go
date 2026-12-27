// 更正后再次确认沿用已交接项目，并按已有的实际变更版本续记。
package directory

import (
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperchange"
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmperhandoff"
)

// reconfirm 原确认交接与本次同源，不能重复发出单发或补差。
func (x *exitConfirmation) reconfirm(log *changeBatch) error {
	items, err := x.Tx.HcmPerHandoff.Query().Where(h.TenantID(x.job.TenantID), h.BookID(x.row.BookID), h.EmploymentID(x.job.ID), h.RevisionID(x.body.ExitItemsFrom)).ForShare().All(x.ctx)
	if err != nil {
		return err
	}
	byKey := map[string]*ent.HcmPerHandoff{}
	for _, r := range items {
		byKey[r.InstructionKey] = r
	}
	// 交接状态可以推进，来源项目和期间不能变。
	for i, v := range x.body.Term.Items {
		if v.State == "NOT_APPLICABLE" || x.uses[i].covered() {
			continue
		}
		old := byKey[x.exitInstruction(int64(i+1))]
		if old == nil || old.Kind != v.Kind || old.SourceItem != v.Item || old.PeriodKey != v.Period {
			return ErrConflict
		}
	}
	return x.resumeVersions(log)
}

// resumeVersions 只有依据和待遇没有独立的实体版本，从同一对象的已落账版本接续。
func (x *exitConfirmation) resumeVersions(log *changeBatch) error {
	kinds := []string{"BASIS"}
	var ids []int64
	for _, r := range x.close.exit.Terms {
		kinds = append(kinds, r.Axis)
		ids = append(ids, r.ID)
	}
	for _, r := range x.work.Basis {
		ids = append(ids, r.ID)
	}
	// 批量读取后以对象种类和编号同时匹配，避免不同表的相同主键互相覆盖。
	rows, err := x.Tx.HcmPerChange.Query().Where(a.TenantID(x.job.TenantID), a.BookID(x.row.BookID), a.ObjectKindIn(kinds...), a.ObjectIDIn(ids...)).All(x.ctx)
	if err != nil {
		return err
	}
	continueChanges(log, rows)
	return x.Tx.HcmPerChange.CreateBulk(log.changes...).Exec(x.ctx)
}

// continueChanges 每个对象的旧版本只推进一次。
func continueChanges(log *changeBatch, rows []*ent.HcmPerChange) {
	type key struct {
		kind string
		id   int64
	}
	latest := map[key]int64{}
	for _, r := range rows {
		k := key{r.ObjectKind, r.ObjectID}
		latest[k] = max(latest[k], r.ObjectVersion)
	}
	// 有独立版本的实占、工号与工作沿用自身版本。
	for _, r := range log.changes {
		kind, _ := r.Mutation().ObjectKind()
		id, _ := r.Mutation().ObjectID()
		n := latest[key{kind, id}]
		if n > 1 {
			r.SetObjectVersion(n + 1).SetBeforeRef(fmt.Sprintf("%s:%d:%d", kind, id, n)).SetAfterRef(fmt.Sprintf("%s:%d:%d", kind, id, n+1))
		}
	}
}
