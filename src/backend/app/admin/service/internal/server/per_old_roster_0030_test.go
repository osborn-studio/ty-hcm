// 无档返聘只凭独立核准的原册证据沿用旧号，不能把本次入职当作旧任职。
package server_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmflowrule"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffowner"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
	m "go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/roles"
)

// rosterCommand0030 经办和核准各有一次独立的真实账号操作。
func rosterCommand0030(ctx context.Context, tx *ent.Tx, q data.RosterClaim, binding *ent.HcmPersonBinding) (int64, int64, int64) {
	actor := binding.PersonKey
	member := tx.Membership.Query().Where(m.UserID(uint32(binding.UserID))).OnlyIDX(ctx)
	raw, err := json.Marshal(q)
	if err != nil {
		panic(err)
	}
	key := rand.Text()
	doc := tx.HcmRevision.GetX(ctx, q.RevisionID)
	cmd := tx.HcmCommand.Create().SetTenantID(q.TenantID).SetBookID(doc.BookID).SetActorKey(actor).SetActionCode("PER_STAFF_CHECK").
		SetObjectKey(q.Proof).SetRequestKey(key).SetRequestDigest(fmt.Sprintf("%x", sha256.Sum256(raw))).
		SetTraceID(key).SetOutcome("COMPLETED").SetResultRef(fmt.Sprint(q.RevisionID)).SaveX(ctx)
	return int64(member), binding.ID, cmd.ID
}

// reviewedOwner0030 只准备确认前已核对的双人结论，不预写依据或号主。
func reviewedOwner0030(ctx context.Context, tx *ent.Tx, q data.RosterClaim) error {
	binding := tx.HcmPersonBinding.Query().Where(b.PersonKey(q.PreparedBy), b.EndedAtIsNil()).OnlyX(ctx)
	return signedRoster0030(ctx, tx, q, binding)
}

// signedRoster0030 多账号经办人使用本次原始绑定，避免同一自然人的其他账号代签。
func signedRoster0030(ctx context.Context, tx *ent.Tx, q data.RosterClaim, binding *ent.HcmPersonBinding) error {
	reviewer := tx.HcmPersonBinding.Query().Where(b.PersonKey(q.CheckedBy), b.EndedAtIsNil()).OnlyX(ctx)
	// 双人结论各自保留真实命令、绑定和人员，再写核对行。
	maker, mb, mc := rosterCommand0030(ctx, tx, q, binding)
	checker, cb, cc := rosterCommand0030(ctx, tx, q, reviewer)
	doc := tx.HcmRevision.GetX(ctx, q.RevisionID)
	cmd := tx.HcmCommand.GetX(ctx, cc)
	row, err := tx.HcmPerReview.Create().SetTenantID(q.TenantID).SetBookID(doc.BookID).SetRevisionID(q.RevisionID).
		SetKind("OLD_STAFF").SetObjectKey(q.Proof).SetSourceKey(q.Company).SetGeneration(1).SetState("PASS").SetVerdict("CONFIRMED").
		SetMemberID(maker).SetBindingID(mb).SetActorKey(q.PreparedBy).SetCommandID(mc).SetBasisDigest(cmd.RequestDigest).
		SetCheckMemberID(checker).SetCheckBindingID(cb).SetCheckActorKey(q.CheckedBy).SetCheckCommandID(cc).SetDecidedAt(time.Now()).Save(ctx)
	if err != nil {
		return err
	}
	// 认领必须取原核对修订，不能按本次申请人的输入直接发新号。
	if row.ProofID != nil {
		return orgfacts.ErrConflict
	}
	_, err = data.ClaimRosterOwner(ctx, tx, q)
	return err
}

// registerOld0030 写入另一份冻结修订对应的核对，不为此人造旧档案和旧工作。
func (v *intake0035) registerOld0030(t *testing.T, end string) data.RosterClaim {
	t.Helper()
	db, ctx := v.db.Client, v.ctx
	draft := db.HcmRevision.GetX(ctx, v.d.RevisionID)
	who := issueInput(t, v.approvalEnv, draft).actor
	q := data.RosterClaim{TenantID: 1, Company: "co1", Subject: v.d.SubjectKey, Number: "0009", Proof: "original-list",
		Period: orgfacts.Period{From: "2021-01-01", Until: end}, PreparedBy: "m1", CheckedBy: "m2", Verified: true}
	ensure(t, roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
		if _, err := roles.LockPersonnel(ctx, tx, who, roles.AccountOperation{}); err != nil {
			return err
		}
		row := tx.HcmCase.Create().SetTenantID(1).SetBookID(v.book.ID).SetBusinessCode("PER").SetObjectKey("staff-review").SetCompanyKey(q.Company).SaveX(ctx)
		// 正式企业同时发布多种审批规则，只取本公司入职规则。
		rule := tx.HcmFlowRule.Query().Where(hcmflowrule.CompanyKey(q.Company), hcmflowrule.FormKey("entry")).OnlyX(ctx)
		q.RevisionID = approvedRow(t, tx, row, rule).ID
		binding := tx.HcmPersonBinding.Query().Where(b.ID(draft.OwnerBindingID), b.PersonKey(q.PreparedBy), b.EndedAtIsNil()).OnlyX(ctx)
		return signedRoster0030(ctx, tx, q, binding)
	}).Err)
	return q
}

// entryRoster0030 使用可核验和到岗的目录，录入人没有预设工资或任职资料。
func entryRoster0030(t *testing.T) (*intake0035, object) {
	t.Helper()
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	a := approvalChecker(t, entryAt(t, personnelFixture(t, laborCatalog0037), "4001", "upload", "withdraw", "verify"))
	installSeat0032(t, a.fixture)
	spec := onboardFixture(t, a)
	draft := a.completeEntry(t, true)
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	a.prepare0037(t)
	v := a.openIntake0035(t, draft)
	v.fillReviewed0037(t, false)
	return v, spec
}

// TestPER0030NoFileRehire 首份本系统工作不能覆盖原公司核准的首位号主。
func TestPER0030NoFileRehire(t *testing.T) {
	x := startFormal0037(t)
	v := x.fillFormal0037(t, formalApplicant0037{})
	q := v.registerOld0030(t, "2022-01-01")
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	db, ctx := v.db.Client, v.ctx
	proof := db.HcmPerEvidence.Query().Where(e.RevisionID(q.RevisionID), e.EventKey("STAFF_CLAIM")).OnlyX(ctx)
	if proof.ActorKey != q.CheckedBy || db.HcmPerNumberHold.Query().ExistX(ctx) || db.HcmPerEmployment.Query().Where(hcmperemployment.RevisionID(v.d.RevisionID)).ExistX(ctx) {
		t.Fatal("缺原册核对依据或多留新号")
	}
	// 审批和到岗各自回查原号主，正式工作才产生独立用途。
	v.view(t, v.checker, sent)
	ap := approvalConfirm(t, v.checker, approvalAction(sent, "APPROVE"))
	v.realArrival0030(t, float64(x.maker.User.UserID), ap)
	// 启用上级已有独立档案，返聘只应为本次申请创建一份工作。
	owner := db.HcmPerStaffOwner.Query().Where(hcmperstaffowner.SubjectKey(q.Subject)).OnlyX(ctx)
	job := db.HcmPerEmployment.Query().Where(hcmperemployment.RevisionID(v.d.RevisionID)).OnlyX(ctx)
	if owner.StaffNo != q.Number || owner.ProofKey != q.Proof || owner.RevisionID != q.RevisionID || db.HcmPerNumberHold.Query().ExistX(ctx) {
		t.Fatal("无档返聘错发新号或替换凭据")
	}
	if !db.HcmPerStaffUse.Query().Where(u.OwnerID(owner.ID), u.PersonID(job.PersonID), u.Role("WORK"), u.EmploymentID(job.ID)).ExistX(ctx) {
		t.Fatal("沿用原号未落工作用途")
	}
}

// realArrival0030 亲验不能代替报到，实际派单和重放只生成一份工作和一次确认。
func (v *intake0035) realArrival0030(t *testing.T, user float64, ap object) {
	t.Helper()
	db, ctx := v.db.Client, v.ctx
	if db.HcmPerPerson.Query().Where(hcmperperson.PersonKey(v.d.SubjectKey)).ExistX(ctx) {
		t.Fatal("无档返聘尚未到岗就已建档")
	}
	perDirect(t, v.fixture, user, "execute")
	r := db.HcmRevision.GetX(ctx, v.d.RevisionID)
	sample := &takeoverSample{approvalEnv: v.approvalEnv, officer: v.reader, docket: v.d, before: r}
	a := &registeredExecution{takeoverSample: sample, ready: ap}
	// 已有旧号主，报到后仍须等本次查验完成才能生效。
	w := a.arrivalWrite42(t)
	report := a.append42(t, w)
	v.reader.call(t, approvalPath+"preview", entryAction(ap, "DISPATCH"), 409)
	w.Expected++
	w.Source++
	w.Inspection = &data.ArrivalVisit{ID: report.ID, Episode: report.EpisodeKey, Edition: report.FactNo, At: w.At}
	check := a.append42(t, w)
	a.applyOnce16(t)
	a.checkConfirmation42(t, report, check)
}

// TestPER0030NoFileConflict 未核期间的存量号和仍与本次工作重叠的原册都不得沿用。
func TestPER0030NoFileConflict(t *testing.T) {
	for _, kind := range []string{"unproven", "overlap"} {
		t.Run(kind, func(t *testing.T) {
			v, _ := entryRoster0030(t)
			db, ctx := v.db.Client, v.ctx
			if kind == "unproven" {
				db.HcmPerStaffOwner.Create().SetTenantID(1).SetCompanyKey("co1").SetStaffNo("0009").SetSubjectKey(v.d.SubjectKey).SetProofKey("old").SetRevisionID(v.d.RevisionID).ExecX(ctx)
			} else {
				v.registerOld0030(t, time.Now().UTC().AddDate(0, 0, 1).Format(time.DateOnly))
			}
			// 失败后原单和预留都必须保持送审前状态。
			v.rejectVacancy0037(t)
			if db.HcmPerNumberHold.Query().ExistX(ctx) || db.HcmPerSeat.Query().ExistX(ctx) {
				t.Fatal("错误认领占用新号或席位")
			}
		})
	}
}
