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
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
	m "go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// rosterCommand0030 经办和核准各有一次独立的真实账号操作。
func rosterCommand0030(ctx context.Context, tx *ent.Tx, q data.RosterClaim, actor string) (int64, int64, int64) {
	binding := tx.HcmPersonBinding.Query().Where(b.PersonKey(actor), b.EndedAtIsNil()).OnlyX(ctx)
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

// fallbackActor0030 保留调用方给出的账号，缺省使用原双人名册账号。
func fallbackActor0030(actor, fallback string) string {
	if actor == "" {
		return fallback
	}
	return actor
}

// reviewedOwner0030 只准备确认前已核对的双人结论，不预写依据或号主。
func reviewedOwner0030(ctx context.Context, tx *ent.Tx, q data.RosterClaim) error {
	q.PreparedBy = fallbackActor0030(q.PreparedBy, "m1")
	q.CheckedBy = fallbackActor0030(q.CheckedBy, "m2")
	// 双人结论各自保留真实命令、绑定和人员，再写核对行。
	maker, mb, mc := rosterCommand0030(ctx, tx, q, q.PreparedBy)
	checker, cb, cc := rosterCommand0030(ctx, tx, q, q.CheckedBy)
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
	who := issueInput(t, v.approvalEnv, db.HcmRevision.GetX(ctx, v.d.RevisionID)).actor
	q := data.RosterClaim{TenantID: 1, Company: "co1", Subject: v.d.SubjectKey, Number: "0009", Proof: "original-list",
		Period: orgfacts.Period{From: "2021-01-01", Until: end}, PreparedBy: "m1", CheckedBy: "m2", Verified: true}
	ensure(t, roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
		if _, err := roles.LockPersonnel(ctx, tx, who, roles.AccountOperation{}); err != nil {
			return err
		}
		row := tx.HcmCase.Create().SetTenantID(1).SetBookID(v.book.ID).SetBusinessCode("PER").SetObjectKey("staff-review").SetCompanyKey(q.Company).SaveX(ctx)
		q.RevisionID = approvedRow(t, tx, row, tx.HcmFlowRule.Query().OnlyX(ctx)).ID
		return reviewedOwner0030(ctx, tx, q)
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
	v, spec := entryRoster0030(t)
	q := v.registerOld0030(t, "2022-01-01")
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	db, ctx := v.db.Client, v.ctx
	proof := db.HcmPerEvidence.Query().Where(e.RevisionID(q.RevisionID), e.EventKey("STAFF_CLAIM")).OnlyX(ctx)
	if proof.ActorKey != q.CheckedBy || db.HcmPerNumberHold.Query().ExistX(ctx) || db.HcmPerEmployment.Query().ExistX(ctx) {
		t.Fatal("缺原册核对依据或多留新号")
	}
	// 审批和到岗各自回查原号主，正式工作才产生独立用途。
	v.view(t, v.checker, sent)
	ap := approvalConfirm(t, v.checker, approvalAction(sent, "APPROVE"))
	v.realArrival0030(t, spec, ap)
	owner := db.HcmPerStaffOwner.Query().OnlyX(ctx)
	job := db.HcmPerEmployment.Query().OnlyX(ctx)
	if owner.StaffNo != q.Number || owner.ProofKey != q.Proof || owner.RevisionID != q.RevisionID || db.HcmPerNumberHold.Query().ExistX(ctx) {
		t.Fatal("无档返聘错发新号或替换凭据")
	}
	if !db.HcmPerStaffUse.Query().Where(u.OwnerID(owner.ID), u.PersonID(job.PersonID), u.Role("WORK"), u.EmploymentID(job.ID)).ExistX(ctx) {
		t.Fatal("沿用原号未落工作用途")
	}
}

// realArrival0030 完成独立审批、查验和实际投递。
func (v *intake0035) realArrival0030(t *testing.T, spec, ap object) {
	t.Helper()
	db, ctx := v.db.Client, viewer.NewSystemViewerContext(t.Context())
	r := db.HcmRevision.GetX(ctx, v.d.RevisionID)
	spec["arrivalDate"], spec["segmentNo"], spec["revisionId"] = r.BusinessDate.Format(time.DateOnly), v.draft["segmentNo"], fmt.Sprint(r.ID)
	v.policy(t, "APPROVAL", "entry-"+spec["segmentNo"].(string), spec)
	maker := db.HcmDirectGrant.Query().Where(g.MembershipID(r.OwnerMemberID), g.ItemID("per.entry")).OnlyX(ctx)
	perDirect(t, v.fixture, float64(maker.UserID), "execute")
	(&takeoverSample{approvalEnv: v.approvalEnv, before: r}).confirmArrival(t)
	out := approvalConfirm(t, v.reader, entryAction(ap, "DISPATCH"))
	if out["execution"] != "APPLIED" {
		t.Fatal("入职未生效", out["execution"], out["issue"])
	}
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
