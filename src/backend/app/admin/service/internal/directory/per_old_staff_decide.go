// 工作台原号核准、双人证据和号主认领必须同成同败。
package directory

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	o "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffowner"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// DecideOldStaff 四项核实和本次查阅凭据缺一不可，不能核准时只退补。
func (a OldStaffAccess) DecideOldStaff(ctx context.Context, q *api.OldStaffDecision) (*api.OldStaffReply, error) {
	confirm := q.Decision == "CONFIRM" && q.ReadKey != "" && q.Person && q.Company && q.History && q.Number
	back := q.Decision == "RETURN" && q.ReadKey == "" && !q.Person && !q.Company && !q.History && !q.Number
	if !validKey(q.RequestId) || !confirm && !back {
		return nil, roles.ErrInvalid
	}
	// 退回也要回避本人及原经办人。
	return oldStaffWork(ctx, a, func(s *oldStaffSession) (*api.OldStaffReply, error) {
		x, err := s.current(q.RevisionId, q.ExpectedVersion, false)
		if err != nil {
			return nil, err
		}
		if x.doc.Stage != "PENDING" {
			return nil, ErrOldStaffChanged
		}
		return x.decide(q)
	})
}

// decide 只认本次修订上真实的经办签字及证明。
func (x *oldStaffCase) decide(q *api.OldStaffDecision) (*api.OldStaffReply, error) {
	doc := x.doc
	row, err := x.pendingReview()
	if err != nil {
		return nil, ErrOldStaffChanged
	}
	// 只有认领成功才结束核对案，退回时不建立任何号主。
	stage := "RETURNED"
	if q.Decision == "CONFIRM" {
		stage = "COMPLETED"
		if err = x.confirm(row, q); err != nil {
			return nil, err
		}
	} else if err = x.sign(row, q, "RETURNED", doc.BasisDigest); err != nil {
		return nil, err
	}
	return x.finishReview(stage)
}

// pendingReview 经办人、原册和核实说明须与提交时的签字一致。
func (x *oldStaffCase) pendingReview() (*ent.HcmPerReview, error) {
	doc := x.doc
	return x.tx.HcmPerReview.Query().Where(r.TenantID(doc.TenantID), r.BookID(doc.BookID), r.RevisionID(doc.RevisionID), r.Kind("OLD_STAFF"),
		r.State("PENDING"), r.BasisDigest(doc.BasisDigest), r.ObjectKey(doc.BasisDigest), r.SourceKey(doc.CompanyKey), r.ReasonRef(x.form.Note),
		r.ActorKey(x.form.Maker), r.CommandID(x.form.Command), r.MemberID(doc.OwnerMember), r.BindingID(doc.OwnerBindingID)).ForUpdate().Only(x.ctx)
}

// finishReview 仅核准后的核对案可以返回认领凭据。
func (x *oldStaffCase) finishReview(stage string) (*api.OldStaffReply, error) {
	doc := x.doc
	var err error
	x.doc, err = x.tx.HcmPerDocket.UpdateOne(doc).Where(d.Version(doc.Version), d.Stage("PENDING")).SetStage(stage).AddVersion(1).Save(x.ctx)
	if err != nil {
		return nil, err
	}
	out := x.reply()
	if stage == "COMPLETED" {
		out.Proof = doc.BasisDigest
	}
	return out, nil
}

// sign 两份独立命令按原核对对象留痕。
func (x *oldStaffCase) sign(row *ent.HcmPerReview, q *api.OldStaffDecision, state, digest string) error {
	cmd, err := x.command("PER_STAFF_CHECK", q.RequestId, orgDigest(row.ObjectKey, q.Decision, q.ReadKey, digest))
	if err != nil {
		return err
	}
	verdict := "RETURNED"
	if state == "PASS" {
		verdict = "CONFIRMED"
	}
	return x.tx.HcmPerReview.UpdateOne(row).Where(r.State("PENDING"), r.Version(row.Version)).SetCheckActorKey(x.me.Person).
		SetCheckMemberID(int64(x.me.MembershipID)).SetCheckBindingID(x.me.BindingID).SetCheckCommandID(cmd).SetDecidedAt(x.now).
		SetState(state).SetVerdict(verdict).SetBasisDigest(digest).AddVersion(1).Exec(x.ctx)
}

// confirm 同一人员锁内核验三段查阅记录、原册及本人，然后移交既有认领逻辑。
func (x *oldStaffCase) confirm(row *ent.HcmPerReview, q *api.OldStaffDecision) error {
	v := x.view()
	if _, err := v.Repo.Proof(x.ctx, x.tx, v.Request, q.ReadKey); err != nil {
		return ErrOldStaffRead
	}
	if err := x.noFile(); err != nil {
		return err
	}
	if err := x.sameRegistration(); err != nil {
		return err
	}
	if err := x.crossCheck(); err != nil {
		return err
	}
	return x.claim(row, q)
}

// claim 核对人签署认领内容的摘要，原号被占用时整个事务回滚。
func (x *oldStaffCase) claim(row *ent.HcmPerReview, q *api.OldStaffDecision) error {
	f := x.form
	claim := data.RosterClaim{TenantID: x.doc.TenantID, Company: f.Company, Subject: f.Subject, Number: f.Number, Proof: row.ObjectKey,
		RevisionID: x.doc.RevisionID, Period: f.period(), PreparedBy: f.Maker, CheckedBy: x.me.Person, Verified: true}
	raw, err := json.Marshal(claim)
	if err != nil {
		return err
	}
	if err = x.sign(row, q, "PASS", fmt.Sprintf("%x", sha256.Sum256(raw))); err != nil {
		return err
	}
	// 归属和认领都经由同一事务中的正式认领入口写入。
	_, err = data.ClaimRosterOwner(x.ctx, x.tx, claim)
	if errors.Is(err, orgfacts.ErrConflict) || ent.IsConstraintError(err) {
		return ErrOldStaffTaken
	}
	return err
}

// crossCheck 仅核对已有来源，不能用来源代替本人及经历双签。
func (x *oldStaffCase) crossCheck() error {
	day, err := time.Parse(time.DateOnly, x.day)
	if err != nil {
		return err
	}
	k := perstore.Lookup{Tenant: x.doc.TenantID, Book: x.doc.BookID, Day: day, Store: x.form.Store}
	old := perstore.OldStaffRecord{Company: x.form.Company, Number: x.form.Number, Name: x.form.FormerName, Period: x.form.period()}
	if err = k.CheckOldStaff(x.ctx, x.tx, old); err != nil {
		return ErrOldStaffTaken
	}
	return nil
}

// checkOldStaff 首次发单与重放都须核准登记内容，不靠客户端声明是否返聘。
func (q EntryRegistrationCommand) checkOldStaff(x *workSession, g data.EntryRegistration) error {
	root, err := x.Tx.HcmCase.Query().Where(c.TenantID(int64(g.Tenant)), c.BusinessCode("PER"), c.ObjectKey(oldStaffKey(g.Key))).Only(x.ctx)
	if ent.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	doc, err := x.Tx.HcmPerDocket.Query().Where(d.TenantID(int64(g.Tenant)), d.BookID(g.Book), d.CaseID(root.ID), d.Kind("OLD_STAFF")).Only(x.ctx)
	if err != nil || doc.Stage != "COMPLETED" {
		return ErrOldStaffPending
	}
	// 核准后仍须检查当前发单人的原店可见范围。
	a := OldStaffAccess{SelfAccess: SelfAccess{User: x.subject}}
	s, err := a.session(x.ctx, x.Tx)
	if err != nil {
		return err
	}
	return s.issueOldStaff(doc, g, q.intent)
}

// issueOldStaff 按本次发单实际经办人重核原门店，不借用原申请人的查看资格。
func (s *oldStaffSession) issueOldStaff(doc *ent.HcmPerDocket, g data.EntryRegistration, intent string) error {
	if err := s.loadFields([]string{doc.CompanyKey}); err != nil {
		return err
	}
	old, err := s.decodeOldStaff(doc)
	if err != nil || old.form.Intent != intent || old.form.Subject != g.Subject || old.form.Company != g.Company || old.frozen() != nil {
		return ErrOldStaffChanged
	}
	if !old.history(s.me) || fieldPerson(s.me.Person, s.aliases) == fieldPerson(g.Subject, s.aliases) {
		return ErrOldStaffDenied
	}
	// 已成功发单的同键重放应使用已有原单，首次发单才核未被占用的登记。
	if g.Case == 0 {
		if err = old.sameRegistration(); err != nil {
			return err
		}
	}
	return old.owner()
}

// owner 原号和认领必须能反查原双签，缺失不能退化为新人。
func (x *oldStaffCase) owner() error {
	doc := x.doc
	row, err := x.tx.HcmPerStaffOwner.Query().Where(o.TenantID(doc.TenantID), o.CompanyKey(doc.CompanyKey), o.StaffNo(x.form.Number),
		o.SubjectKey(doc.SubjectKey), o.ProofKey(doc.BasisDigest), o.RevisionID(doc.RevisionID)).Only(x.ctx)
	if err != nil {
		return ErrOldStaffTaken
	}
	if _, err = data.RosterHistory(x.ctx, x.tx, map[int64]*ent.HcmPerStaffOwner{row.ID: row}, doc.SubjectKey); err != nil {
		return ErrOldStaffChanged
	}
	return nil
}
