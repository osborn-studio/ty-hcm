// 恢复核查仅取现行版本引用，绝不打开历史资料或复制授权。
package perstore

import (
	"context"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	k "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
)

// ExitRecovery 从原单归根，按实际日批量查他司工作、重入及现卡。
type ExitRecovery struct {
	HistoryOnly bool                    // 仅补过去期间，不变动其他公司现卡或在职入口。
	Day         time.Time               // 属地业务日。
	At          time.Time               // 本次实际办理时刻。
	From        time.Time               // 原首个失效日。
	Jobs        []*ent.HcmPerEmployment // 涉及的工作。
	Segments    []*ent.HcmPerSegment    // 需核范围。
	Profiles    []*ent.HcmPerProfile    // 现行资料版，不读明文。
	Card        int64                   // 已核准沿用的现卡版。
}

// Load 提交和办理均从同一把人员锁下重新核查。
func (r *ExitRecovery) Load(ctx context.Context, tx *ent.Tx, o *ent.HcmPerDocket) error {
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
	o := x.owner
	q := tx.HcmPerDocket.Query().Where(d.TenantID(o.TenantID), d.Or(d.PersonIDIn(x.people...), d.SubjectKeyIn(x.keys...)),
		d.KindIn("ENTRY", "REHIRE", "MERGE", "SPLIT", "TRANSFER"), d.StageNotIn("APPLIED", "COMPLETED", "VOID", "TERMINATED", "WITHDRAWN", "RETURNED", "CANCELLED", "DRAFT", "SUBMIT"))
	if r.HistoryOnly {
		q.Where(d.Or(d.KindNotIn("ENTRY", "REHIRE"), d.CompanyKey(o.CompanyKey)))
	}
	busy, err := q.Exist(ctx)
	if err != nil {
		return err
	}
	// 会改写同一归属或现卡的在途入职先办理。
	if busy {
		return flow.ErrConflict
	}
	if err = r.jobs(ctx, tx, x); err != nil || r.HistoryOnly {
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
	var ids []int64
	for _, row := range jobs {
		if row.ID != *o.EmploymentID && row.EmployerKey == o.CompanyKey {
			return flow.ErrConflict
		}
		// 历史更正不引入他司在职段的授权范围。
		if !r.HistoryOnly || row.ID == *o.EmploymentID {
			ids = append(ids, row.ID)
			r.Jobs = append(r.Jobs, row)
		}
	}
	// 包含原工作截止时的主岗以及现有在职段。
	r.Segments, err = tx.HcmPerSegment.Query().Where(s.TenantID(o.TenantID), s.EmploymentIDIn(ids...), s.ReplacedByIsNil(),
		s.Or(s.ValidUntilIsNil(), s.ValidUntilGTE(r.From))).Order(ent.Asc(s.FieldID)).ForUpdate().All(ctx)
	return err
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

// checkVersions 同一资料只能有一个现行版。
func (r *ExitRecovery) checkVersions(ctx context.Context, tx *ent.Tx, tenant int64) error {
	seen, ids := map[string]bool{}, []int64{}
	for _, row := range r.Profiles {
		if seen[row.FieldCode] {
			return flow.ErrConflict
		}
		seen[row.FieldCode] = true
		if row.SecretID != nil {
			ids = append(ids, *row.SecretID)
		}
		if row.FieldCode == "CARD" || row.FieldCode == "BANK_CARD" {
			r.Card = row.ID
		}
	}
	// 不读密文，仅验证每份资料仍可沿用。
	n, err := tx.HcmPerSecret.Query().Where(k.TenantID(tenant), k.IDIn(ids...), k.EraseState("OPEN"), k.PurgedAtIsNil()).Count(ctx)
	if err == nil && n != len(ids) {
		return flow.ErrConflict
	}
	return err
}

// CardRef 确无现卡时不制造引用，现卡只有当前版本标识。
func (r *ExitRecovery) CardRef() string {
	if r.Card == 0 {
		return ""
	}
	return fmt.Sprint(r.Card)
}
