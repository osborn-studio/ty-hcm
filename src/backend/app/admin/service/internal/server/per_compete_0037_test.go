// P27 按两名不同员工和两份足够的工号余量验证原件核验、编制争用和释放重提。
package server_test

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	n "go-wind-admin/app/admin/service/internal/data/ent/hcmpernumberhold"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	o "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffowner"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/pkg/entgo/viewer"
)

// vacancy0037 先核准单个岗位的额度和两份新号，再发单，不增加预留或预设核验结果。
func vacancy0037(t *testing.T, count int32) *intake0035 {
	t.Helper()
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	a := approvalChecker(t, entryAt(t, personnelFixture(t, reviewCatalog0037), "4001", "upload", "withdraw", "verify"))
	installSeat0032(t, a.fixture)
	onboardFixture(t, a)
	draft := a.completeEntry(t, true)
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	// 两份申请都采用同一个实际岗位，时间覆盖用工期间。
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	day, err := time.Parse(time.DateOnly, time.Now().UTC().Format(time.DateOnly))
	ensure(t, err)
	rule := post0032(t, db, 4001, day)
	limit0032(db, rule, 4001, day).SetLimitCount(count).ExecX(ctx)
	rev := db.HcmRevision.Query().OnlyX(ctx)
	a.openSeries0037(t, rev, "co1", 99997)
	ensure(t, issueInput(t, a, rev).personIssue0034(ctx, true))
	return a.openIntake0035(t, draft)
}

// fillReviewed0037 每份资料独立上传、捕获和逐项核实，第二人有不同的姓名、证件、联系及卡号。
func (v *intake0035) fillReviewed0037(t *testing.T, other bool) {
	t.Helper()
	q := v.form0035(t)
	if other {
		q.Form.Name, q.Form.Holder = "第二合成员工", "第二合成员工"
		q.Form.Number, q.Form.Card, q.Form.Phone = "990000200002290028", "0012 3456 7890", "+8613800000000"
		q.Format.Phone = func(s string) bool { return s == "+8613800000000" }
	}
	ensure(t, v.capture0035(q))
	// HR 必须独立处理两个原件的每项实际比对。
	for _, field := range []per.PhotoField{per.IDType, per.IDName, per.IDNumber, per.IDExpiry, per.CardNumber, per.CardBank, per.CardHolder} {
		v.verifyField0037(t, field)
	}
}

// reviewSet0037 保留审核依据、命令、版号及证据的持久化摘要，不记录员工资料。
func (v *intake0035) reviewSet0037(t *testing.T) string {
	t.Helper()
	rows := v.db.Client.HcmPerReview.Query().Where(r.RevisionID(v.d.RevisionID), r.State("PASS")).Order(ent.Asc(r.FieldID)).AllX(v.ctx)
	if len(rows) != 7 {
		t.Fatal("缺少七项人工核验", len(rows))
	}
	_, sum := digestSpec(t, object{"checks": rows})
	return sum
}

// TestPER0037ZeroVacancy 零编制不挡发单、本人提交和核实，实际送审不能留下工号或编制。
func TestPER0037ZeroVacancy(t *testing.T) {
	v := vacancy0037(t, 0)
	v.fillReviewed0037(t, false)
	before := v.reviewSet0037(t)
	v.rejectVacancy0037(t)
	db, ctx := v.db.Client, v.ctx
	if before != v.reviewSet0037(t) || db.HcmPerNumberHold.Query().ExistX(ctx) || db.HcmPerSeat.Query().ExistX(ctx) || db.HcmTask.Query().ExistX(ctx) {
		t.Fatal("零编制未保留核验或出现部分受理")
	}
}

// rejectVacancy0037 取得完整预览后，最终送审仍须在企业锁内拒绝零编制。
func (v *intake0035) rejectVacancy0037(t *testing.T) {
	t.Helper()
	q := pendingAction(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	out := v.reader.call(t, approvalPath+"change", q, 409)
	if out["reason"] != "PER_CONFLICT" {
		t.Fatal("零编制未报办理冲突", out["reason"])
	}
}

// TestPER0037DifferentApplicants 两名正式申请同时送审，败方保留原核验并可在胜方撤回后直接送审。
func TestPER0037DifferentApplicants(t *testing.T) {
	limit := int64(2)
	x := startFormalWith0037(t, formalOptions0037{Limit: &limit})
	first := x.fillFormal0037(t, formalApplicant0037{})
	x2 := *x
	x2.people = 1
	second := x2.fillFormal0037(t, formalApplicant0037{})
	a, b := first.reviewSet0037(t), second.reviewSet0037(t)
	one := pendingAction(t, first.reader, approvalAction(first.draft, "SUBMIT"))
	two := pendingAction(t, second.reader, approvalAction(second.draft, "SUBMIT"))
	// 同一张原单的重传不能冒充两位申请人。
	got := perContentionRun(t, first.reader, one, two)
	win, lose := perContentionWinner(t, got)
	if perContentionCaseID(t, lose.action) == first.d.CaseID {
		first, second = second, first
		a, b = b, a
	}
	if perContentionCaseID(t, win.action) != first.d.CaseID || first.reviewSet0037(t) != a || second.reviewSet0037(t) != b {
		t.Fatal("送审覆盖另一人核验或受理了错误的原单")
	}
	first.retryVacancy0037(t, second, win.reply)
}

// retryVacancy0037 占用跟随胜方受理，撤回后下一位直接使用原来的核验版。
func (v *intake0035) retryVacancy0037(t *testing.T, other *intake0035, sent object) {
	t.Helper()
	v.onlySeat0037(t)
	before := other.reviewSet0037(t)
	db, ctx := v.db.Client, v.ctx
	loser := db.HcmPerDocket.GetX(ctx, other.d.ID)
	if loser.Stage != "VERIFY" || loser.Version != other.d.Version {
		t.Fatal("败方原单发生变化")
	}
	approvalConfirm(t, v.reader, approvalAction(sent, "WITHDRAW"))
	// 无需新拍、重核或重建申请即可取得原公司已空出的这一个席位。
	approvalConfirm(t, v.reader, approvalAction(other.draft, "SUBMIT"))
	other.onlySeat0037(t)
	if before != other.reviewSet0037(t) || db.HcmPerSeat.Query().Where(s.State("RELEASED"), s.RevisionID(v.d.RevisionID)).CountX(ctx) != 1 {
		t.Fatal("撤回没有仅退原单或败方被迫重核")
	}
}

// onlySeat0037 只对本名员工留一份，且没有发号。
func (v *intake0035) onlySeat0037(t *testing.T) {
	t.Helper()
	db, ctx := v.db.Client, v.ctx
	held := db.HcmPerSeat.Query().Where(s.State("HELD")).OnlyX(ctx)
	number := db.HcmPerNumberHold.Query().Where(n.EndedAtIsNil()).OnlyX(ctx)
	if held.RevisionID != v.d.RevisionID || number.RevisionID != v.d.RevisionID || number.State != "RESERVED" || db.HcmPerStaffOwner.Query().Where(o.RevisionID(v.d.RevisionID)).ExistX(ctx) {
		t.Fatal("非受理员工占用或提前发号")
	}
}
