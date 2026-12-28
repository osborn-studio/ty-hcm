// 双方现状按已锁的实际工作、主号和共用资料逐项比对。
package directory

import (
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// reconcileFacts 不按当前所选账套删减其他企业内工作。
func (k *ResolutionReview) reconcileFacts(t *approvalTicket, f *data.ResolutionFacts) error {
	if f.From.PersonKey != k.From.Key || f.To.PersonKey != k.To.Key {
		return roles.ErrConflict
	}
	uses, err := f.ActiveWorks(t.ctx, t.Tx, k.At)
	if err != nil {
		return err
	}
	if err = k.matchJobs(f, uses); err != nil {
		return err
	}
	k.detectConflict(t.record.ID, f)
	// 在用整卡仍以锁内引用为准，缺历史不能当作两卡一致。
	if !k.From.matchesCard(f.Profiles) || !k.To.matchesCard(f.Profiles) {
		return roles.ErrConflict
	}
	return nil
}

// detectConflict 记录当次在办冲突的原修订，和已生效的历史变更分别核实。
func (k *ResolutionReview) detectConflict(caseID int64, f *data.ResolutionFacts) {
	// 排除本次申请本身，其他未结束的原单均须保留冲突。
	for _, row := range f.Dockets {
		// 换卡登记阶段不表示仍在办理，按本代核对状态判断是否阻断。
		if row.Kind == "CARD" && !f.PendingReviews[row.RevisionID] {
			continue
		}
		if row.CaseID != caseID && row.Stage != "APPLIED" && row.Stage != "COMPLETED" && row.Stage != "CANCELLED" && row.Stage != "TERMINATED" {
			k.clearance = conflictingPair
			f.BlockingRevision = row.RevisionID
			return
		}
	}
}

// matchesCard 只比较当前引用，不解封资料或重建已清用途。
func (f ResolutionFile) matchesCard(rows []*ent.HcmPerProfile) bool {
	var current int64
	for _, row := range rows {
		if row.PersonID != f.ID || row.FieldCode != "CARD" || row.ActiveUntil != nil {
			continue
		}
		if current != 0 || row.SecretID == nil {
			return false
		}
		current = row.ID
	}
	return current == f.Card
}

// matchJobs 校验双方所有历史及在职工作各一次，并核对号主与公司。
func (k ResolutionReview) matchJobs(f *data.ResolutionFacts, active []data.ProfileUse) error {
	if len(k.From.Jobs)+len(k.To.Jobs) != len(f.Jobs) {
		return roles.ErrConflict
	}
	live := activeJobs(active)
	jobs := map[int64]*ent.HcmPerEmployment{}
	for _, j := range f.Jobs {
		jobs[j.ID] = j
	}
	owners := workOwners(f)
	// 每项只消费一次，重复声明不能抵消缺少的工作。
	for _, person := range []ResolutionFile{k.From, k.To} {
		for _, want := range person.Jobs {
			row := jobs[want.ID]
			if !matchesJob(row, want, person.ID) || live[want.ID] != want.Active || owners[want.ID] == 0 || owners[want.ID] != want.Owner {
				return roles.ErrConflict
			}
			delete(jobs, want.ID)
		}
	}
	return nil
}

// activeJobs 以工作主键识别跨账套的在职用途。
func activeJobs(active []data.ProfileUse) map[int64]bool {
	live := map[int64]bool{}
	for _, u := range active {
		live[u.Work] = true
	}
	return live
}

// matchesJob 日期保留原账业务日，旧归属不能借用另一工作的同公司号。
func matchesJob(row *ent.HcmPerEmployment, want ResolutionJob, person int64) bool {
	if row == nil || row.PersonID != person || row.EmployerKey != want.Company || row.ValidFrom.Format(time.DateOnly) != want.From {
		return false
	}
	if row.ValidUntil == nil {
		return want.Until == ""
	}
	return row.ValidUntil.Format(time.DateOnly) == want.Until
}

// workOwners 未替代的原工作号主必须唯一，不能用公司现主号冒充历史号主。
func workOwners(f *data.ResolutionFacts) map[int64]int64 {
	companies := map[int64]string{}
	for _, r := range f.Owners {
		companies[r.ID] = r.CompanyKey
	}
	// 历次工作各有原始号主，不能拿公司主号替代已换号的历史。
	owners := map[int64]int64{}
	for _, u := range f.Uses {
		if u.EmploymentID == nil || u.Role != "WORK" || u.ReplacedBy != nil {
			continue
		}
		id := *u.EmploymentID
		if companies[u.OwnerID] != u.CompanyKey || owners[id] != 0 && owners[id] != u.OwnerID {
			owners[id] = -1
			continue
		}
		owners[id] = u.OwnerID
	}
	return owners
}
