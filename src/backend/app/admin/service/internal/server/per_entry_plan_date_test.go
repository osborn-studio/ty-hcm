// 改期须按原单的新指令日投影。真实审批与预留在隔离账套完成。
package server_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	access "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	seat "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/identity"
)

// planDateFlow 持有原批准单和独立的员工会话。
type planDateFlow struct {
	*formal0037                   // 入职原单账套
	intake      *intake0035       // 经办与核验
	doc         *ent.HcmPerDocket // 批准前的原始安排
	self        *fixture          // 本人入口
	approved    object            // 终审回执，派发时据此定位原单
}

// newPlanDateFlow 发起指定业务日入职的登记，不设试用期。
func newPlanDateFlow(t *testing.T, offset int) *planDateFlow {
	t.Helper()
	return newPlanTrialFlow(t, offset, 0)
}

// newPlanTrialFlow 按业务日和试用天数发起登记，完成本人填写、证件核验和独立批准。
func newPlanTrialFlow(t *testing.T, offset, trial int) *planDateFlow {
	t.Helper()
	x := startFormalWith0037(t, formalOptions0037{Extend: dailyCatalog61})
	perDirect(t, x.fixture, x.maker.User.UserID, "handle")
	perDirect(t, x.fixture, x.maker.User.UserID, "execute")
	today, err := time.Parse(time.DateOnly, x.firstDay)
	require.NoError(t, err)
	x.prepareApplicant0037(t, formalApplicant0037{Entry: today.AddDate(0, 0, offset).Format(time.DateOnly), TrialDays: trial})
	doc := x.register0037(t)
	v, approved := approveCurrent0037(t, x, doc)
	// 用本人账号重新登录，不复用经办人会话。
	entry := x.db.Client.HcmPerEntryAccess.Query().Where(access.CaseID(doc.CaseID), access.StateNEQ("INVALID")).OnlyX(x.ctx)
	self := x.selfLogin0037(t, v, identity.EntryScope{User: uint32(entry.UserID)})
	return &planDateFlow{x, v, doc, self, approved}
}

// TestPEREntryPlanDate 提前和延后分别核对新日及原日的可见范围。
func TestPEREntryPlanDate(t *testing.T) {
	for _, delta := range []int{-1, 1} {
		t.Run(fmt.Sprint(delta), func(t *testing.T) {
			f := newPlanDateFlow(t, 1)
			next := f.doc.EffectiveOn.AddDate(0, 0, delta).Format(time.DateOnly)
			// 延后须由经办查阅原件并重新核实证件有效期。
			if delta > 0 {
				f.checkExpiryLookup41(t, f.intake, f.doc, next)
			} else {
				child := f.intake.submitDate41(t, f.doc, next, "plan-earlier")
				approvalConfirm(t, f.checker, approvalAction(dateDeskItem41(t, f.formal0037, child), "APPROVE"))
			}
			f.checkPlan(t, next)
			f.checkHeld(t, next)
			f.checkArrival(t, delta < 0)
		})
	}
}

// checkPlan 同一原单必须在列表、工作台、待入职和员工本人页一致。
func (f *planDateFlow) checkPlan(t *testing.T, day string) {
	t.Helper()
	t.Run("list", func(t *testing.T) { f.checkList(t, day) })
	t.Run("daily", func(t *testing.T) {
		page := f.reader.call(t, dailyPath61+"list", object{"day": f.firstDay, "tab": "PENDING"}, 200)
		require.Equal(t, float64(1), page["total"])
		require.Len(t, page["items"], 1)
		item := page["items"].([]any)[0].(object)
		require.Equal(t, day, item["fields"].(object)["date"])
	})
	// 对照经办人与本人两个独立的读取入口。
	t.Run("desk", func(t *testing.T) { f.checkDesk(t, day) })
	t.Run("self", func(t *testing.T) {
		offer := f.intake.selfRead0037(t, f.self)["offer"].(object)
		require.Equal(t, day, offer["start"])
		if old := f.doc.EffectiveOn.Format(time.DateOnly); old != day {
			require.Equal(t, old, offer["previousStart"])
		} else {
			require.Empty(t, offer["previousStart"])
		}
	})
}

// checkList 姓名精确查询与日期筛选必须采用同一有效日。
func (f *planDateFlow) checkList(t *testing.T, day string) {
	t.Helper()
	for _, q := range []object{{}, {"keyword": f.person.Name}, {"from": day, "to": day}} {
		row := pageList1(t, f.reader, "entries", q)
		require.Equal(t, fmt.Sprint(f.doc.CaseID), row["caseId"])
		require.Equal(t, day, row["effectiveOn"])
	}
	// 旧日不再命中。
	if old := f.doc.EffectiveOn.Format(time.DateOnly); old != day {
		out := f.reader.call(t, pageEntries1, object{"from": old, "to": old}, 200)
		require.Equal(t, "0", out["total"])
	}
}

// checkDesk 工作台中只对比原单，不能取到改期子单的日期充数。
func (f *planDateFlow) checkDesk(t *testing.T, day string) {
	t.Helper()
	page := f.reader.call(t, approvalPath+"desk", object{"tab": "mine"}, 200)
	for _, raw := range page["items"].([]any) {
		row := raw.(object)
		if row["caseId"] == fmt.Sprint(f.doc.CaseID) {
			require.Equal(t, day, row["effectiveOn"])
			return
		}
	}
	t.Fatal("工作台缺少原入职单")
}

// checkHeld 最早仍有效的预留从新日开始，提前时新增区间与原预留衔接。
func (f *planDateFlow) checkHeld(t *testing.T, day string) {
	t.Helper()
	held := f.db.Client.HcmPerSeat.Query().Where(seat.State("HELD")).Order(ent.Asc(seat.FieldValidFrom)).AllX(f.ctx)
	require.NotEmpty(t, held)
	require.Equal(t, day, held[0].ValidFrom.Format(time.DateOnly))
	for i := 1; i < len(held); i++ {
		require.NotNil(t, held[i-1].ValidUntil)
		require.True(t, held[i-1].ValidUntil.Equal(held[i].ValidFrom))
	}
}

// checkArrival 到岗按钮只按已落实的新业务日开放。
func (f *planDateFlow) checkArrival(t *testing.T, due bool) {
	t.Helper()
	q := object{"caseId": fmt.Sprint(f.doc.CaseID)}
	detail := f.reader.call(t, arrivalPath42+"detail", q, 200)
	row := pageList1(t, f.reader, "entries", object{"tab": "待到岗"})
	for _, src := range []object{detail, row} {
		require.Contains(t, src["actions"], "CHANGE_PLAN")
		if due {
			require.Contains(t, src["actions"], "ARRIVED")
		} else {
			require.NotContains(t, src["actions"], "ARRIVED")
		}
	}
	f.checkArrivalView(t, row["effectiveOn"])
}

// checkArrivalView 查验页的已批日期须与列表相同，按原日对照会使到店当天不能确认。
func (f *planDateFlow) checkArrivalView(t *testing.T, day any) {
	t.Helper()
	view := f.reader.call(t, verifyPath+"read", object{"caseId": fmt.Sprint(f.doc.CaseID), "purpose": "ARRIVAL"}, 200)
	require.Equal(t, day, view["arrangement"].(object)["date"])
}

// TestPEREntryPlanDateUnchanged 未批准的改期不覆盖原计划，也不使待入职人员消失。
func TestPEREntryPlanDateUnchanged(t *testing.T) {
	f := newPlanDateFlow(t, 1)
	day := f.doc.EffectiveOn.Format(time.DateOnly)
	next := f.doc.EffectiveOn.AddDate(0, 0, -1).Format(time.DateOnly)
	child := f.intake.submitDate41(t, f.doc, next, "plan-return")
	t.Run("pending", func(t *testing.T) { f.checkPlan(t, day) })
	// 退回与重新申请后撤回都仍按原批准日。
	q := approvalAction(dateDeskItem41(t, f.formal0037, child), "RETURN")
	q["reason"] = "请再次核实日期"
	approvalConfirm(t, f.checker, q)
	t.Run("returned", func(t *testing.T) { f.checkPlan(t, day) })
	child = f.intake.submitDate41(t, f.doc, next, "plan-withdraw")
	approvalConfirm(t, f.reader, approvalAction(dateDeskItem41(t, f.formal0037, child), "WITHDRAW"))
	t.Run("withdrawn", func(t *testing.T) { f.checkPlan(t, day) })
	f.checkHeld(t, day)
}

// TestPEREntryPlanDatePostponeToday 原日已到但延后已落实，不能仍按原日放行到岗。
func TestPEREntryPlanDatePostponeToday(t *testing.T) {
	f := newPlanDateFlow(t, 0)
	f.checkArrival(t, true)
	next := f.doc.EffectiveOn.AddDate(0, 0, 1).Format(time.DateOnly)
	f.checkExpiryLookup41(t, f.intake, f.doc, next)
	f.checkArrival(t, false)
	f.checkPlan(t, next)
	f.checkHeld(t, next)
}

// TestPEREntryPlanDateLatest 第二次改期在审时沿用第一次落实日，获批后只取最新代。
func TestPEREntryPlanDateLatest(t *testing.T) {
	f := newPlanDateFlow(t, 2)
	first := f.doc.EffectiveOn.AddDate(0, 0, -1).Format(time.DateOnly)
	one := f.intake.submitDate41(t, f.doc, first, "plan-first")
	approvalConfirm(t, f.checker, approvalAction(dateDeskItem41(t, f.formal0037, one), "APPROVE"))
	two := f.intake.submitDate41(t, f.doc, f.firstDay, "plan-second")
	t.Run("pending", func(t *testing.T) { f.checkPlan(t, first) })
	// 两次均提前，次日曾是生效计划，不能从已封指令中重新读出。
	approvalConfirm(t, f.checker, approvalAction(dateDeskItem41(t, f.formal0037, two), "APPROVE"))
	f.checkPlan(t, f.firstDay)
	f.checkArrival(t, true)
	f.checkHeld(t, f.firstDay)
	out := f.reader.call(t, pageEntries1, object{"from": first, "to": first}, 200)
	require.Equal(t, "0", out["total"])
}
