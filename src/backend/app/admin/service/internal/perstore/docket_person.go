// 登记的人员引用只能从企业内已核准的本人归属取得，不能用账号、姓名或预约号代替。
package perstore

import (
	"context"
	"encoding/json"
	"strings"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperexclusion"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmperregistration"
	m "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/flow"
)

// entrySubject 临时登记仅有登记键，已核档案保留当前根及可回查的原人。
type entrySubject struct {
	tenant int64  // 企业
	key    string // 稳定主体
	id     *int64 // 核实后关联的正式档案
}

// verifiedSubject 仅有开户或同名不代表已核准。没有正式档案的登记不创建人员。
func verifiedSubject(ctx context.Context, tx *ent.Tx, reg *ent.HcmPerRegistration) (entrySubject, error) {
	s := entrySubject{tenant: reg.TenantID, key: reg.SubjectKey}
	if reg.VerifiedRef == nil || strings.TrimSpace(*reg.VerifiedRef) == "" || reg.SubjectKey == reg.RegKey {
		return s, nil
	}
	person, err := tx.HcmPerPerson.Query().Where(p.TenantID(s.tenant), p.PersonKey(s.key)).ForShare().Only(ctx)
	if ent.IsNotFound(err) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	return s.personRoot(ctx, tx, person)
}

// personRoot 合并后的在办以最新归属判重，不就地重写历史人员。
func (s entrySubject) personRoot(ctx context.Context, tx *ent.Tx, person *ent.HcmPerPerson) (entrySubject, error) {
	var err error
	if person.State == "MERGED" && person.CanonicalID != nil {
		person, err = tx.HcmPerPerson.Query().Where(p.TenantID(s.tenant), p.ID(*person.CanonicalID), p.OriginBookID(person.OriginBookID)).ForShare().Only(ctx)
		if err != nil {
			return s, docketError(err)
		}
	}
	if person.State != "ACTIVE" || person.CanonicalID != nil {
		return s, flow.ErrConflict
	}
	s.id, s.key = &person.ID, person.PersonKey
	return s, nil
}

// checkEntry 合并前的主体与不同公司另发的在办也必须识别。不能仅靠本公司唯一索引。
func (s entrySubject) checkEntry(ctx context.Context, tx *ent.Tx, except int64) error {
	query := tx.HcmPerDocket.Query().Where(d.TenantID(s.tenant), d.Kind("ENTRY"), d.CaseIDNEQ(except), d.StageNotIn("APPLIED", "COMPLETED", "TERMINATED", "CANCELLED"))
	keys := []string{s.key}
	var ids []int64
	if s.id != nil {
		people, err := tx.HcmPerPerson.Query().Where(p.TenantID(s.tenant), p.Or(p.ID(*s.id), p.CanonicalID(*s.id))).Select(p.FieldPersonKey).All(ctx)
		if err != nil {
			return err
		}
		for _, r := range people {
			keys = append(keys, r.PersonKey)
			ids = append(ids, r.ID)
		}
	}
	// 只检测是否冲突，不向调用者传任何他单资料。
	busy, err := query.Where(d.Or(d.SubjectKeyIn(keys...), d.PersonIDIn(ids...))).Exist(ctx)
	if err == nil && busy {
		return flow.ErrConflict
	}
	return err
}

// DocketLink 仅供开户或归属核实事务在取得人员锁后，按本次登记的实际版本调用。
type DocketLink struct {
	Tenant       int64 // 当前企业
	Registration int64 // 原登记
	Version      int64 // 本次核实后的版本
	Revision     int64 // 经办时的原单修订
}

// Associate 未确认本人不绑定，不允许利用另一登记将原单转给他人。
func (q DocketLink) Associate(ctx context.Context, tx *ent.Tx) error {
	if tx == nil || q.Tenant <= 0 || q.Registration <= 0 || q.Version <= 0 || q.Revision <= 0 {
		return flow.ErrInvalid
	}
	reg, err := tx.HcmPerRegistration.Query().Where(g.TenantID(q.Tenant), g.ID(q.Registration), g.Version(q.Version), g.AliasIDIsNil(), g.CaseIDNotNil(),
		g.CompanyKeyNotNil(), g.State("VERIFIED")).ForUpdate().Only(ctx)
	if err != nil {
		return docketError(err)
	}
	subject, err := verifiedSubject(ctx, tx, reg)
	if err != nil || subject.id == nil {
		return err
	}
	return q.linkVerified(ctx, tx, reg, subject)
}

// linkVerified 原单与登记必须互相引用，不能因为账号相同而转挂。
func (q DocketLink) linkVerified(ctx context.Context, tx *ent.Tx, reg *ent.HcmPerRegistration, subject entrySubject) error {
	row, err := tx.HcmPerDocket.Query().Where(d.TenantID(q.Tenant), d.BookID(reg.IssueBookID), d.CaseID(*reg.CaseID),
		d.RevisionID(q.Revision), d.Kind("ENTRY"), d.CompanyKey(*reg.CompanyKey), d.StageNotIn("COMPLETED", "APPLIED", "TERMINATED", "CANCELLED")).ForUpdate().Only(ctx)
	if err != nil {
		return docketError(err)
	}
	if err := subject.validLink(ctx, tx, reg, row); err != nil {
		return err
	}
	return subject.bind(ctx, tx, row)
}

// validLink 旧办理稿保留原登记版本。正式稿以登记、本人入口及同单密封安排共同核实。
func (s entrySubject) validLink(ctx context.Context, tx *ent.Tx, reg *ent.HcmPerRegistration, row *ent.HcmPerDocket) error {
	var ref struct {
		Registration *int64 // 旧稿所属登记
		Version      *int64 // 旧稿发单时所据版本
		Offer        int64  `json:"offer,string"` // 正式稿的密封安排
	}
	linked := row.PersonID != nil && *row.PersonID == *s.id
	if !linked && row.SubjectKey != reg.RegKey && row.SubjectKey != reg.SubjectKey && row.SubjectKey != s.key {
		return flow.ErrConflict
	}
	if json.Unmarshal(row.Form, &ref) != nil {
		return flow.ErrConflict
	}
	// 两种稿件不能混用，失效的旧登记也不能凭安排引用绕过查验。
	if ref.Registration != nil || ref.Version != nil {
		if ref.Registration == nil || ref.Version == nil || *ref.Registration != reg.ID || *ref.Version <= 0 || *ref.Version > reg.Version || ref.Offer != 0 {
			return flow.ErrConflict
		}
		return nil
	}
	return issuedLink(ctx, tx, reg, ref.Offer)
}

// issuedLink 同一登记和同一原单只认尚未交回的本人入口，密封引用不能串单。
func issuedLink(ctx context.Context, tx *ent.Tx, reg *ent.HcmPerRegistration, offer int64) error {
	if offer <= 0 {
		return flow.ErrConflict
	}
	_, err := tx.HcmPerEntryAccess.Query().Where(a.TenantID(reg.TenantID), a.BookID(reg.IssueBookID), a.CaseID(*reg.CaseID),
		a.RegistrationID(reg.ID), a.StateIn("PENDING", "WRITABLE")).ForShare().OnlyID(ctx)
	if err != nil {
		return docketError(err)
	}
	_, err = tx.HcmPerSecret.Query().Where(m.ID(offer), m.TenantID(reg.TenantID), m.CaseID(*reg.CaseID), m.Item("OFFER"), m.PurgedAtIsNil()).ForShare().OnlyID(ctx)
	return docketError(err)
}

// bind 在原单受理和在办占位中同时归根，任何条件失败由外层整体回滚。
func (s entrySubject) bind(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDocket) error {
	if row.PersonID != nil && *row.PersonID == *s.id {
		return nil
	}
	match := d.PersonIDIsNil()
	if row.PersonID != nil {
		// 发单后才合并时只认原档案直接指向当前根的事实。
		_, err := tx.HcmPerPerson.Query().Where(p.TenantID(s.tenant), p.ID(*row.PersonID), p.State("MERGED"), p.CanonicalID(*s.id)).ForShare().OnlyID(ctx)
		if err != nil {
			return docketError(err)
		}
		match = d.PersonID(*row.PersonID)
	}
	if err := s.recheckLink(ctx, tx, row); err != nil {
		return err
	}
	// 尚未完成的核对仍须逐项办理，不能靠提升代次移除候选。
	err := tx.HcmPerDocket.UpdateOne(row).Where(d.Version(row.Version), d.RevisionID(row.RevisionID), match).
		SetSubjectKey(s.key).SetPersonID(*s.id).AddVersion(1).Exec(ctx)
	return docketError(err)
}

// recheckLink 仅在新根没有互斥单据时切换占用，原单仍由同一事务条件更新。
func (s entrySubject) recheckLink(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDocket) error {
	if err := s.checkEntry(ctx, tx, row.CaseID); err != nil {
		return err
	}
	next := *row
	next.PersonID, next.SubjectKey = s.id, s.key
	if err := CheckDocket(ctx, tx, &next, "LINK"); err != nil {
		return err
	}
	return s.rekey(ctx, tx, row)
}

// rekey 只转换本原单持续保有的一条在办，不解除其他单的排他。
func (s entrySubject) rekey(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDocket) error {
	key, err := exclusionKey("ENTRY", s.key, row.CompanyKey)
	if err != nil {
		return err
	}
	n, err := tx.HcmPerExclusion.Update().Where(e.TenantID(s.tenant), e.CaseID(row.CaseID), e.RevisionID(row.RevisionID),
		e.Kind("ENTRY"), e.SubjectKey(row.SubjectKey), e.CompanyKey(row.CompanyKey), e.ClosedAtIsNil()).SetSubjectKey(s.key).SetSlotKey(key).AddVersion(1).Save(ctx)
	if err == nil && n != 1 {
		return flow.ErrConflict
	}
	return docketError(err)
}
