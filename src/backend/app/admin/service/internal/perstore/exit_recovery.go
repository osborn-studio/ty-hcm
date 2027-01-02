// 恢复核查仅取现行版本引用，绝不打开历史资料或复制授权。
package perstore

import (
	"context"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	k "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
)

// ExitRecovery 从原单归根，按实际日批量查他司工作、重入及现卡。
type ExitRecovery struct {
	BlockingRevision int64                   `json:"-"` // 只用于锁内重验原单可见性，不进入恢复摘要。
	Entries          []int64                 // 尚未送审、恢复生效时需重新核对的他司入职修订。
	HistoryOnly      bool                    // 仅补过去期间，不变动其他公司现卡或在职入口。
	Day              time.Time               // 属地业务日。
	At               time.Time               // 本次实际办理时刻。
	From             time.Time               // 原首个失效日。
	Jobs             []*ent.HcmPerEmployment // 涉及的工作。
	Segments         []*ent.HcmPerSegment    // 需核范围。
	Profiles         []*ent.HcmPerProfile    // 现行资料版，不读明文。
	Card             int64                   // 已核准沿用的现卡版。
}

// Load 提交和办理均从同一把人员锁下重新核查。
func (r *ExitRecovery) Load(ctx context.Context, tx *ent.Tx, o *ent.HcmPerDocket) error {
	r.BlockingRevision = 0
	x := matterScope{owner: o, next: per.Matter{Tenant: o.TenantID, Subject: o.SubjectKey}}
	if err := x.subjects(ctx, tx); err != nil {
		return err
	}
	if len(x.people) == 0 || o.EmploymentID == nil {
		return flow.ErrConflict
	}
	return r.loadScope(ctx, tx, x)
}

// loadScope 只有会改变现行资料范围时，才让他司入职优先。
func (r *ExitRecovery) loadScope(ctx context.Context, tx *ent.Tx, x matterScope) error {
	if err := r.checkMatters(ctx, tx, x); err != nil {
		return err
	}
	if err := r.jobs(ctx, tx, x); err != nil || r.HistoryOnly {
		return err
	}
	return r.current(ctx, tx, x)
}

// jobs 同公司已重入禁止恢复，其他公司当前的范围也要分别核验。
func (r *ExitRecovery) jobs(ctx context.Context, tx *ent.Tx, x matterScope) error {
	o := x.owner
	jobs, err := tx.HcmPerEmployment.Query().Where(j.TenantID(o.TenantID), j.PersonIDIn(x.people...),
		j.Or(j.ID(*o.EmploymentID), j.ValidUntilIsNil(), j.ValidUntilGT(r.From))).Order(ent.Asc(j.FieldID)).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	ids, err := r.takeJobs(o, jobs)
	if err != nil {
		return err
	}
	// 包含原工作截止时的主岗以及现有在职段。
	r.Segments, err = tx.HcmPerSegment.Query().Where(s.TenantID(o.TenantID), s.EmploymentIDIn(ids...), s.ReplacedByIsNil(),
		s.Or(s.ValidUntilIsNil(), s.ValidUntilGTE(r.From))).Order(ent.Asc(s.FieldID)).ForUpdate().All(ctx)
	return err
}

// takeJobs 从已按编号排好的工作中挑出本次要核的，同公司已重入时不能恢复。
func (r *ExitRecovery) takeJobs(o *ent.HcmPerDocket, jobs []*ent.HcmPerEmployment) ([]int64, error) {
	var ids []int64
	for _, row := range jobs {
		if row.ID != *o.EmploymentID && row.EmployerKey == o.CompanyKey {
			return nil, flow.ErrConflict
		}
		// 历史更正不引入他司在职段的授权范围。
		if !r.HistoryOnly || row.ID == *o.EmploymentID {
			ids = append(ids, row.ID)
			r.Jobs = append(r.Jobs, row)
		}
	}
	return ids, nil
}

// current 同字段只沿用唯一有效版，已封存或已清除的旧值不可恢复。
func (r *ExitRecovery) current(ctx context.Context, tx *ent.Tx, x matterScope) error {
	rows, err := tx.HcmPerProfile.Query().Where(p.TenantID(x.next.Tenant), p.PersonIDIn(x.people...), p.ActiveFromLTE(r.At),
		p.Or(p.ActiveUntilIsNil(), p.ActiveUntilGT(r.At))).Order(ent.Asc(p.FieldID)).ForShare().All(ctx)
	if err != nil {
		return err
	}
	r.Profiles = rows
	return r.checkVersions(ctx, tx, x.next.Tenant)
}

// secretIDs 同一资料只能有一个现行版，返回需要核对清除状态的密文。
func (r *ExitRecovery) secretIDs() ([]int64, error) {
	seen, ids := map[string]bool{}, []int64{}
	for _, row := range r.Profiles {
		if seen[row.FieldCode] {
			return nil, flow.ErrConflict
		}
		seen[row.FieldCode] = true
		if row.SecretID != nil {
			ids = append(ids, *row.SecretID)
		}
	}
	return ids, nil
}

// checkVersions 现行版和它引用的密文都须齐全。
func (r *ExitRecovery) checkVersions(ctx context.Context, tx *ent.Tx, tenant int64) error {
	ids, err := r.secretIDs()
	if err != nil {
		return err
	}
	// 只读取状态，不把已清除的证卡当成恢复前置条件。
	rows, err := tx.HcmPerSecret.Query().Where(k.TenantID(tenant), k.IDIn(ids...)).Select(k.FieldID, k.FieldEraseState, k.FieldPurgedAt).All(ctx)
	if err != nil {
		return err
	}
	if len(rows) != len(ids) {
		return flow.ErrConflict
	}
	return r.filterProfiles(recoveryStates(rows))
}

// recoveryStates 按密文主键索引锁内查得的清除状态。
func recoveryStates(rows []*ent.HcmPerSecret) map[int64]*ent.HcmPerSecret {
	states := make(map[int64]*ent.HcmPerSecret, len(rows))
	for _, row := range rows {
		states[row.ID] = row
	}
	return states
}

// filterProfiles 只有确已清除的证件和卡可进入补交路径。
func (r *ExitRecovery) filterProfiles(states map[int64]*ent.HcmPerSecret) error {
	active := r.Profiles[:0]
	for _, row := range r.Profiles {
		card := row.FieldCode == "CARD" || row.FieldCode == "BANK_CARD"
		if row.SecretID != nil {
			state := states[*row.SecretID]
			if (card || row.FieldCode == "ID") && state.EraseState == "PURGED" && state.PurgedAt != nil {
				continue
			}
			if state.EraseState != "OPEN" || state.PurgedAt != nil {
				return flow.ErrConflict
			}
		}
		// 现卡引用只指向仍可用的版本。
		if card {
			r.Card = row.ID
		}
		active = append(active, row)
	}
	r.Profiles = active
	return nil
}

// CardRef 确无现卡时不制造引用，现卡只有当前版本标识。
func (r *ExitRecovery) CardRef() string {
	if r.Card == 0 {
		return ""
	}
	return fmt.Sprint(r.Card)
}
