// 入职单按本次工作复核共用版本；既有员工的第二家公司不产生新的资料版本。
package data

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	"go-wind-admin/app/admin/service/internal/roles"
)

// currentProfiles 在同一核准时点读全本人在用的资料，不把历史原文带入本次办理。
func (q ProfileWorkQuery) currentProfiles(ctx context.Context, tx *ent.Tx) ([]*ent.HcmPerProfile, error) {
	return tx.HcmPerProfile.Query().Where(p.TenantID(q.Tenant), p.PersonID(q.Person), p.ActiveFromLTE(q.At),
		p.Or(p.ActiveUntilIsNil(), p.ActiveUntilGT(q.At))).Order(p.ByID()).ForUpdate().All(ctx)
}

// CheckShared 入职送审、批准前重核在职状态与四项确认版，变动须回到本人补交。
func (q EntryCapacity) CheckShared(ctx context.Context, tx *ent.Tx, at time.Time) error {
	d := q.Doc
	if d == nil || tx == nil || at.IsZero() {
		return roles.ErrInvalid
	}
	if d.PersonID == nil {
		return nil
	}
	f, err := decodeForm(d)
	if err != nil {
		return err
	}
	// 本人未解决的异议与在职范围均须在同一事务核清。
	now := ProfileWorkQuery{Tenant: d.TenantID, Person: *d.PersonID, At: at}
	// 确认现值前须排除本人未决异议。
	if err = checkObjection(ctx, tx, d); err != nil {
		return err
	}
	return now.reviewShared(ctx, tx, f.Content)
}

// reviewShared 在职范围决定本单应重认共用值还是重新采集。
func (now ProfileWorkQuery) reviewShared(ctx context.Context, tx *ent.Tx, f FormContent) error {
	jobs, err := LockProfileWorks(ctx, tx, now)
	if err != nil {
		return err
	}
	// 没有在职工作时须重新采集，不能继续沿用其他公司已结束的用途。
	if len(jobs) == 0 {
		return f.independentValues()
	}
	_, err = now.sharedVersions(ctx, tx, f)
	return err
}

// independentValues 同一员工最后一份工作结束后旧单必须重新确认。
func (f FormContent) independentValues() error {
	for _, v := range f.Fields {
		if v.Source == "SHARED" {
			return roles.ErrConflict
		}
	}
	return nil
}

// sharedVersions 资料引用及版本均须一致，卡号与开户行、证件和种类按整项核实。
func (q ProfileWorkQuery) sharedVersions(ctx context.Context, tx *ent.Tx, f FormContent) ([]*ent.HcmPerProfile, error) {
	rows, err := q.currentProfiles(ctx, tx)
	if err != nil {
		return nil, err
	}
	return f.selectedProfiles(rows)
}

// selectedProfiles 一项只能取一个现值，整卡和整份证件均不得拆版。
func (f FormContent) selectedProfiles(rows []*ent.HcmPerProfile) ([]*ent.HcmPerProfile, error) {
	seen := map[string]bool{}
	var current []*ent.HcmPerProfile
	for _, r := range rows {
		keys := sharedKeys(r.FieldCode)
		if len(keys) == 0 {
			continue
		}
		if seen[r.FieldCode] || !f.confirmedKeys(r, keys) {
			return nil, roles.ErrConflict
		}
		seen[r.FieldCode] = true
		current = append(current, r)
	}
	// 任一项缺失必须先到员工详情补齐。
	if len(current) != 4 {
		return nil, roles.ErrConflict
	}
	return current, nil
}

// confirmedKeys 已批稿不得替换为后来新确认的同人现值。
func (f FormContent) confirmedKeys(r *ent.HcmPerProfile, keys []string) bool {
	if r.SecretID == nil || *r.SecretID <= 0 || r.Edition <= 0 {
		return false
	}
	for _, key := range keys {
		v := f.Fields[key]
		if v.Source != "SHARED" || v.Ref != *r.SecretID || v.Edition != r.Edition {
			return false
		}
	}
	return true
}

// existingWork 仍有其他工作时只增加共用用途，否则采用独立核准的复聘资料。
func (a *IssuedProfile) existingWork(ctx context.Context, tx *ent.Tx, plan ProfileAdoption, employment int64) ([]*ent.HcmPerProfile, error) {
	d := a.reader.form.row
	if !viewID(d.PersonID, plan.Person) || employment <= 0 || plan.Command <= 0 || plan.At.IsZero() {
		return nil, roles.ErrConflict
	}
	q := ProfileWorkQuery{Tenant: plan.Tenant, Person: plan.Person, At: plan.At}
	// 仅本次核定的雇主及账套可以采用资料。
	for _, j := range plan.Uses {
		if j.Work != employment || j.Company != d.CompanyKey || j.Book != d.BookID {
			continue
		}
		if len(plan.Uses) == 1 {
			return a.rehireFields(ctx, tx, plan, q)
		}
		return nil, q.authorizeWork(ctx, tx, j, a.reader.form.Content)
	}
	return nil, roles.ErrConflict
}

// rehireFields 旧档只用于核对前一版，不能沿用离职前的原文和授权。
func (a *IssuedProfile) rehireFields(ctx context.Context, tx *ent.Tx, plan ProfileAdoption, q ProfileWorkQuery) ([]*ent.HcmPerProfile, error) {
	if err := a.reader.form.Content.independentValues(); err != nil {
		return nil, err
	}
	rows, err := q.currentProfiles(ctx, tx)
	if err != nil {
		return nil, err
	}
	// 仅传递锁内查得的现行版，缺项按首次采用处理。
	prior := make(map[string]*ent.HcmPerProfile, len(rows))
	for _, r := range rows {
		prior[r.FieldCode] = r
	}
	return a.installFields(ctx, tx, plan, prior)
}

// authorizeWork 各公司合法期间分开保留，所有字段在同一次生效里批量建立各自用途。
func (q ProfileWorkQuery) authorizeWork(ctx context.Context, tx *ent.Tx, job ProfileUse, f FormContent) error {
	rows, err := q.sharedVersions(ctx, tx, f)
	if err != nil {
		return err
	}
	subject, err := profileSubject(ctx, tx, q.Tenant, q.Person)
	if err != nil {
		return err
	}
	bulk := make([]*ent.HcmPerRetentionCreate, 0, len(rows))
	for _, r := range rows {
		plan := ProfileAdoption{Tenant: q.Tenant, Person: q.Person, Secret: *r.SecretID, Field: r.FieldCode, At: q.At}
		bulk = append(bulk, plan.profileUse(tx, r.ID, job).SetSubjectKey(subject))
	}
	return tx.HcmPerRetention.CreateBulk(bulk...).Exec(ctx)
}
