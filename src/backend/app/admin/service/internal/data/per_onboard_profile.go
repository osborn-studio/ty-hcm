// 在本单的到岗事务内取核准资料。只给建档命令返回姓名、类目和查重标识。
package data

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// IssuedProfile 仅在原企业、原单、实际入职命令的锁内使用。
type IssuedProfile struct {
	reader   pairReader     // 已核对原单的密封资料读取器
	Identity CandidateQuery `json:"-"` // 企业内查重依据
}

// Applicant 姓名和证件使用同一份核验稿，不能以外部名单或照片识别值建档。
func (q EntryCapacity) Applicant(ctx context.Context, tx *ent.Tx, repo SecretRepo) (*IssuedProfile, error) {
	d := q.Doc
	if tx == nil || d == nil || d.Kind != "ENTRY" || !ArrivalWindow(d.Stage, "INSPECT") || d.SubjectKey == "" {
		return nil, roles.ErrConflict
	}
	if err := repo.EntryMaterials(d.TenantID, "NAME", "PROFILE", "ID", "PHONE", "CARD", "SALARY"); err != nil {
		return nil, err
	}
	f, err := decodeForm(d)
	if err != nil {
		return nil, err
	}
	// 卡号与银行名是同一密封版本，禁止分开采用。
	fields := f.Content.Fields
	if f.Content.Offer != q.Offer || fields["bank.name"].Ref <= 0 || fields["bank.name"].Ref != fields["bank.number"].Ref {
		return nil, roles.ErrConflict
	}
	a := &IssuedProfile{reader: pairReader{store: repo, form: &materialForm{EntryForm: f, row: d}}}
	a.Identity, err = repo.EntryCandidate(ctx, tx, d)
	return a, err
}

// FirstWork 指向同事务新立的工作与实际执行事件。
type FirstWork struct {
	Person     int64     // 确认的人员根
	Employment int64     // 本次新工作
	Command    int64     // 入职执行命令
	At         time.Time // 办理时刻
}

// Install 新工作建成后重核在职范围，仅独立采集的资料可安装新版本。
func (a *IssuedProfile) Install(ctx context.Context, tx *ent.Tx, w FirstWork) ([]*ent.HcmPerProfile, error) {
	d := a.reader.form.row
	q := ProfileWorkQuery{Tenant: d.TenantID, Person: w.Person, At: w.At}
	uses, err := LockProfileWorks(ctx, tx, q)
	if err != nil {
		return nil, err
	}
	plan := ProfileAdoption{Keys: a.reader.store.Keys, Tenant: d.TenantID, Person: w.Person, Revision: &d.RevisionID, Command: w.Command, At: w.At, Uses: uses}
	// 原人加工作必须核实本人及本单核准的新工作。
	if d.PersonID != nil {
		return a.existingWork(ctx, tx, plan, w.Employment)
	}
	if len(uses) != 1 || uses[0].Work != w.Employment || uses[0].Company != d.CompanyKey || uses[0].Book != d.BookID {
		return nil, roles.ErrConflict
	}
	return a.installFields(ctx, tx, plan, nil)
}

// installFields 首次建档安装首版，复聘按锁内旧版换版，仅新工作采用本次核准值。
func (a *IssuedProfile) installFields(ctx context.Context, tx *ent.Tx, plan ProfileAdoption, prior map[string]*ent.HcmPerProfile) ([]*ent.HcmPerProfile, error) {
	var out []*ent.HcmPerProfile
	// 个人现值与入职单用途分开留存，原单清除不提前收回工作用途。
	for _, key := range []string{"name", "phone", "identity.number", "bank.name"} {
		field := plan
		_, field.Field = entrySecretScope(key)
		if old := prior[field.Field]; old != nil {
			field.Previous, field.Expected = old.ID, old.Version
		}
		row, err := a.installField(ctx, tx, field, key)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, nil
}

// installField 对照本次已核内容重新密封到本人，证件另查其他已采用的归属。
func (a *IssuedProfile) installField(ctx context.Context, tx *ent.Tx, p ProfileAdoption, key string) (*ent.HcmPerProfile, error) {
	raw, err := a.reader.openField(ctx, tx, key)
	defer clear(raw)
	if err != nil {
		return nil, err
	}
	ref, err := a.personalCopy(ctx, tx, p, raw)
	if err != nil {
		return nil, err
	}
	// 同一人多份工作不得凭本次入职改动另一人的证件归属。
	p.Secret = ref.ID
	if p.Field == "ID" {
		if err = p.RequireDocumentOwner(ctx, tx); err != nil {
			return nil, err
		}
	}
	return AdoptProfile(ctx, tx, p)
}

// personalCopy 本单保留用途仍指向原稿，新密文只取核定的本人和本次命令。
func (a *IssuedProfile) personalCopy(ctx context.Context, tx *ent.Tx, p ProfileAdoption, raw []byte) (SecretRef, error) {
	use := issuedUse(a.reader.form.row, p.Command, p.Field)
	use.Person = p.Person
	write := SecretWrite{Item: p.Field, Use: use, Plain: raw}
	if p.Field == "ID" {
		write.Kind = a.Identity.Document
	}
	return a.reader.store.Write(ctx, tx, write)
}
