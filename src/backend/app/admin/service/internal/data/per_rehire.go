// 复聘只在本人已核实且无在职工作时，创建新单独立计期的资料副本。
package data

import (
	"context"
	"encoding/json"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// RehireAccess 原工作范围由发单时的权限快照判断。
type RehireAccess func(context.Context, *ent.HcmPerEmployment, *ent.HcmPerSegment) (per.FieldMatrix, error)

// RehireCopy 只在发单命令事务使用，不交给页面或写入原单。
type RehireCopy struct {
	Store  SecretRepo   // 企业资料密封及清除判定
	Access RehireAccess // 原工作授权
}

// apply 当前仍有其他工作沿用共用资料。新人或无旧档不读取任何历史值。
func (v *RehireCopy) apply(ctx context.Context, tx *ent.Tx, issue EntryIssue) error {
	a := issue.Registration
	if v == nil || v.Access == nil || issue.Mode != "SELF" || a.Owner == nil {
		return nil
	}
	doc, err := tx.HcmPerDocket.Query().Where(d.TenantID(int64(a.Tenant)), d.BookID(a.Book), d.CaseID(a.Case), d.RevisionID(issue.Revision)).Only(ctx)
	if err != nil || doc.PersonID == nil {
		return err
	}
	now := ProfileWorkQuery{Tenant: doc.TenantID, Person: *doc.PersonID, At: a.At}
	jobs, err := LockProfileWorks(ctx, tx, now)
	if err != nil || len(jobs) != 0 {
		return err
	}
	// 复用重开已有的分用途批量锁定逻辑，只选择本次授权的历史工作。
	m := &ReissueMaterials{Store: v.Store, Doc: doc, At: a.At, Command: a.Command}
	if err = v.history(ctx, tx, m); err != nil || len(m.works) == 0 {
		return err
	}
	return m.copyCurrent(ctx, tx, now)
}

// copyCurrent 只在原职授权通过后载入当前资料。
func (m *ReissueMaterials) copyCurrent(ctx context.Context, tx *ent.Tx, now ProfileWorkQuery) error {
	rows, err := now.currentProfiles(ctx, tx)
	if err != nil {
		return err
	}
	return m.copyRehire(ctx, tx, rows)
}

// history 仅核离职已落实的最后一份工作及其末段，不从客户输入选取原单。
func (v *RehireCopy) history(ctx context.Context, tx *ent.Tx, m *ReissueMaterials) error {
	row := m.Doc
	job, err := tx.HcmPerEmployment.Query().Where(j.TenantID(row.TenantID), j.PersonID(*row.PersonID), j.ExitRefNotNil(), j.ValidUntilNotNil()).
		Order(ent.Desc(j.FieldValidUntil, j.FieldID)).First(ctx)
	if ent.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return v.lastPrimary(ctx, tx, m, job)
}

// lastPrimary 按原雇佣截止日核对最后主岗，缺少原岗时不复制。
func (v *RehireCopy) lastPrimary(ctx context.Context, tx *ent.Tx, m *ReissueMaterials, job *ent.HcmPerEmployment) error {
	seg, err := tx.HcmPerSegment.Query().Where(s.TenantID(m.Doc.TenantID), s.EmploymentID(job.ID), s.Kind("PRIMARY"), s.ReplacedByIsNil(), s.ValidUntil(*job.ValidUntil)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	// 旧工作与新单分别核权。
	m.Matrix, err = v.Access(ctx, job, seg)
	if err == nil && m.Matrix != nil {
		m.works = map[int64]bool{job.ID: true}
	}
	return err
}

// copyRehire 仅取仍有效的本人现版资料，清空或过期的项留给本人重新填写。
func (m *ReissueMaterials) copyRehire(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerProfile) error {
	form, err := decodeForm(m.Doc)
	if err != nil {
		return err
	}
	ids := m.rehireFields(form, rows)
	if len(ids) == 0 {
		return nil
	}
	if err = m.lockSecrets(ctx, tx, ids); err != nil {
		return err
	}
	// 整证、整卡按组校验，原照片和核验意见不参与复制。
	values, err := m.rehireValues(ctx, tx, rows)
	if err != nil || len(values) == 0 {
		return err
	}
	return m.saveRehire(ctx, tx, &materialForm{EntryForm: form, row: m.Doc}, values)
}

// rehireFields 每一组都要求源端有权、目标端允许本人修改。
func (m *ReissueMaterials) rehireFields(form EntryForm, rows []*ent.HcmPerProfile) []int64 {
	m.profiles = map[int64]int64{}
	var ids []int64
	for _, p := range rows {
		keys := sharedKeys(p.FieldCode)
		if p.SecretID == nil || len(keys) == 0 {
			continue
		}
		// 同组字段共用一个原件，缺一项权限就跳过整组。
		allowed := true
		for _, key := range keys {
			allowed = allowed && form.CanEdit(key) && m.Matrix.Allows("handle", key, false)
		}
		if allowed {
			ids = append(ids, *p.SecretID)
			m.profiles[*p.SecretID] = p.ID
		}
	}
	return ids
}

// rehireValues 读取已经通过用途判定的版本，证件种类仅取正式标记绑定。
func (m *ReissueMaterials) rehireValues(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerProfile) (map[string]string, error) {
	r := selfSharedRead{entry: SelfEntry{Row: m.Doc}, store: m.Store, ctx: ctx, tx: tx}
	all, err := m.rehireSecrets(tx, rows)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for key, secret := range all {
		if key == "identity.kind" {
			continue
		}
		if out[key], err = r.value(key, secret); err != nil {
			return nil, err
		}
	}
	// 证件类型只查一次，不在逐项解密时访问数据库。
	if secret := all["identity.kind"]; secret != nil {
		out["identity.kind"], err = r.kind(secret)
	}
	return out, err
}

// rehireSecrets 只收集本账套获准且未失效的原件，逐组核对用途与资料种类。
func (m *ReissueMaterials) rehireSecrets(tx *ent.Tx, rows []*ent.HcmPerProfile) (map[string]*ent.HcmPerSecret, error) {
	out := map[string]*ent.HcmPerSecret{}
	for _, p := range rows {
		if p.SecretID == nil || m.profiles[*p.SecretID] != p.ID || m.uses[*p.SecretID] == nil {
			continue
		}
		u := m.uses[*p.SecretID]
		if u.BookID != m.Doc.BookID || !usable(u) {
			continue
		}
		// 用途核准后仍须核对原件类别，防止跨项取值。
		secret := m.secrets[*p.SecretID]
		if secret.Item != p.FieldCode {
			return nil, roles.ErrConflict
		}
		targetGuard(tx, u)
		for _, key := range sharedKeys(p.FieldCode) {
			out[key] = secret
		}
	}
	return out, nil
}

// saveRehire 以新单重新密封并生成本版核验依据，不继承任何照片、声明或核验结论。
func (m *ReissueMaterials) saveRehire(ctx context.Context, tx *ent.Tx, f *materialForm, values map[string]string) error {
	writer := EntryMaterials{Store: m.Store, Command: m.Command, Write: SelfWrite{Values: map[string]int64{}}}
	if err := writer.sealValues(ctx, tx, f, values); err != nil {
		return err
	}
	f.Content.Revision = m.Doc.RevisionID
	for key, ref := range writer.Write.Values {
		f.Content.Fields[key] = FormValue{Ref: ref, Edition: 1, Source: "COPY"}
	}
	body, err := json.Marshal(f.Content)
	if err != nil {
		return err
	}
	return tx.HcmPerDocket.UpdateOne(m.Doc).Where(d.Version(m.Doc.Version), d.Stage("FILL")).SetForm(body).Exec(ctx)
}
