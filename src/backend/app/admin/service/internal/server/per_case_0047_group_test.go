// 同一张换岗原件切换工资组合，避免同工作同时生成独立调薪。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpay"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperterm"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
)

// groupItems47 换岗和调薪分别发权。
func groupItems47(items []object) []object {
	posts := transferItems(slices.Clone(items))
	pay := payItems47(items)
	for _, it := range posts {
		if action, _ := it["id"].(string); strings.HasPrefix(action, "per.transfer") {
			pay = append(pay, it)
		}
	}
	for _, it := range pay {
		it["objects"] = posts[0]["objects"]
	}
	return pay
}

// groupSetup47 本店有权换岗和独立执行，工资组合由政策核准。
func groupSetup47(t *testing.T, unit string) (*salary47, object) {
	t.Helper()
	return groupChange47(t, "MONTH", unit, "CNY")
}

// groupChange47 用同一流程验证换算方向、仅换币种及同时换单位币种。
func groupChange47(t *testing.T, old, unit, currency string) (*salary47, object) {
	t.Helper()
	s := salaryBase47(t, groupItems47)
	s.seedPay47(t, old, nil)
	a := &transferEnv{termEnv: s.termEnv}
	a.allowPeriod(t, "", "")
	a.transferGrant(t, a.userID, "transfer", "a")
	a.transferGrant(t, a.account, "transfer_approve", "a")
	ctx := viewer.NewSystemViewerContext(t.Context())
	id := a.db.Client.User.Query().Where(user.Username("approval_agent")).OnlyIDX(ctx)
	a.transferGrant(t, id, "transfer_execute", "a")
	a.call(t, transferPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	// 只提供经独立核准的接收岗及薪资组合，不接受明文工资组替换。
	c := storeRoute15{"TRANSFER", true}
	dst := c.target(t, a)
	dst["currency"] = currency
	target := dst
	a.localPosition44(t, "co1")
	q := a.transferInput48(t, target)
	q["payPolicyKey"] = s.newPayPolicy47(t, unit, currency)
	return s, q
}

// newPayPolicy47 另一组独立签发，不替换原工作仍有效的工资组。
func (s *salary47) newPayPolicy47(t *testing.T, unit, currency string) string {
	t.Helper()
	spec := object{"group": "pay2", "payor": "co1", "unit": unit, "currency": currency, "responsibilityVersion": 1}
	q := s.publication11(t, "APPROVAL", "PAYROLL", spec)
	q.Draft.Key, q.Draft.From = "pay-new-group", s.day.Format(time.DateOnly)
	s.publish11(t, q, 0)
	return q.Draft.Key
}

// TestPER0047GroupDocket 单换组沿用原密文，不能顺带加薪。
func TestPER0047GroupDocket(t *testing.T) {
	s, q := groupSetup47(t, "MONTH")
	q["amount"] = "12947.58"
	s.reader.call(t, movePath44, q, 400)
	delete(q, "amount")
	sent := s.sentMove44(t, q)
	s.groupResult47(t, sent, "MONTH")
}

// TestPER0047GroupUnit 改单位必须同单填新金额，只有换岗审批资格不足。
func TestPER0047GroupUnit(t *testing.T) {
	s, q := groupSetup47(t, "HOUR")
	// HR 只选择工资组，计薪单位和工资组合由系统唯一确定。
	delete(q, "payPolicyKey")
	s.reader.call(t, movePath44, q, 400)
	q["amount"] = "12947.58"
	draft := s.reader.call(t, movePath44, q, 200)
	s.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 409)
	perDirect(t, s.fixture, s.account, "pay_approve")
	sent := approvalConfirm(t, s.reader, approvalAction(draft, "SUBMIT"))
	// 审批人须能在同一原单查看准确的新旧单位。
	r := s.checker.call(t, payView47, object{"caseId": sent["caseId"], "requestId": rand.Text()}, 200)
	if r["unit"] != "MONTH" || r["afterUnit"] != "HOUR" || r["after"] != "12947.58" {
		t.Fatal("换单位对照错位")
	}
	s.groupResult47(t, sent, "HOUR")
}

// groupResult47 主岗和待遇同日接续，交接与正式版同时提交。
func (s *salary47) groupResult47(t *testing.T, sent object, unit string) {
	t.Helper()
	ready := approvalConfirm(t, s.checker, approvalAction(sent, "APPROVE"))
	s.confirmMove44(t, s.officer, ready)
	db, ctx := s.db.Client, viewer.NewSystemViewerContext(t.Context())
	next := db.HcmPerPay.Query().Where(hcmperpay.ValidUntilIsNil()).OnlyX(ctx)
	old := db.HcmPerPay.GetX(ctx, s.old.ID)
	axis := db.HcmPerTerm.Query().Where(hcmperterm.Axis("PAY_BASIS"), hcmperterm.ValidUntilIsNil()).OnlyX(ctx)
	if old.ValidUntil == nil || !old.ValidUntil.Equal(s.day) || !next.ValidFrom.Equal(s.day) || next.UnitKey != unit || next.PayGroup != "pay2" || (next.AmountID == old.AmountID) != (unit == "MONTH") {
		t.Fatal("新旧工资段、金额及组合没有同时接续")
	}
	if axis.ValueKey != fmt.Sprint(next.ID) || axis.RevisionID != next.RevisionID || db.HcmPerHandoff.Query().OnlyX(ctx).RevisionID != next.RevisionID {
		t.Fatal("待遇轴或交接未绑定新原单")
	}
}

// TestPER0048PayHandoff 正式待遇与工作、主号同日接续，使用接收公司的核准组合。
func TestPER0048PayHandoff(t *testing.T) {
	s := salaryCatalog47(t, groupItems47)
	a := &transferEnv{termEnv: s.termEnv}
	a.receivingOrg(t)
	a.allowPeriod(t, "", "")
	a.inboundGrants48(t)
	seedMatrix12(t, a.approvalEnv, "co2")
	q := a.transferInput48(t, a.destination("co2"))
	q["payPolicyKey"] = "co2-group"
	// 配置未核准时只允许暂存。补齐政策后必须使用同一份原单送审。
	draft := a.reader.call(t, movePath44, q, 200)
	blocked := a.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 409)
	if blocked["message"] != perstore.ErrDutyMissing.Error() {
		t.Fatal("未提示补资料及核对人")
	}
	s.inboundPolicy48(t)

	a.applyRegistered48(t, draft, s.officer)
	s.assertInboundPay48(t)
}

// inboundGrants48 接收与发薪配置分别授权，执行人只有执行权限。
func (a *transferEnv) inboundGrants48(t *testing.T) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	id := a.db.Client.User.Query().Where(user.Username("approval_agent")).OnlyIDX(ctx)
	for _, store := range []string{"a", "b"} {
		a.transferGrant(t, a.userID, "transfer", store)
		a.transferGrant(t, a.account, "transfer_approve", store)
		a.transferGrant(t, id, "transfer_execute", store)
	}
	a.transferGrant(t, a.userID, per.ConfigLoad, "b")
	a.transferGrant(t, a.account, per.ConfigConfirm, "b")
	a.call(t, transferPath+"publish", a.crossRule15(t, "transfer", "b"), 200)
}

// inboundPolicy48 接收公司及发薪主体由核准的目标政策提供。
func (s *salary47) inboundPolicy48(t *testing.T) string {
	t.Helper()
	spec := object{"group": "pay2", "payor": "co2", "unit": "MONTH", "currency": "CNY", "responsibilityVersion": 1}
	q := s.publication11(t, "APPROVAL", "PAYROLL", spec)
	spec["companyKey"], spec["orgScope"] = "co2", []int64{4002}
	raw, err := json.Marshal(spec)
	ensure(t, err)
	q.Draft.Key, q.Draft.From, q.Draft.Spec = "co2-group", s.day.Format(time.DateOnly), raw
	s.publish11(t, q, 0)
	return q.Draft.Key
}

// assertInboundPay48 原待遇审计不变，接收方的待遇和轴只能引用新雇佣。
func (s *salary47) assertInboundPay48(t *testing.T) {
	t.Helper()
	db, ctx := s.db.Client, viewer.NewSystemViewerContext(t.Context())
	old := db.HcmPerPay.GetX(ctx, s.old.ID)
	next := db.HcmPerPay.Query().Where(hcmperpay.ValidUntilIsNil()).OnlyX(ctx)
	axis := db.HcmPerTerm.Query().Where(hcmperterm.Axis("PAY_BASIS"), hcmperterm.ValidUntilIsNil()).OnlyX(ctx)
	handoff := db.HcmPerHandoff.Query().OnlyX(ctx)
	if old.ValidUntil == nil || !old.ValidUntil.Equal(s.day) || !next.ValidFrom.Equal(s.day) || next.PayGroup != "pay2" || next.AmountID != old.AmountID || next.EmploymentID == old.EmploymentID {
		t.Fatal("调入待遇接续错误")
	}
	if axis.ValueKey != fmt.Sprint(next.ID) || axis.EmploymentID != next.EmploymentID || handoff.EmploymentID == nil || *handoff.EmploymentID != next.EmploymentID || handoff.RevisionID != next.RevisionID || handoff.OwnerKey != "co2" {
		t.Fatal("调入工资交接错位")
	}
}

// TestPER0047GroupMissing 沿用金额也必须仍可验证，不能把已销毁的引用写入新岗。
func TestPER0047GroupMissing(t *testing.T) {
	s, q := groupSetup47(t, "MONTH")
	ctx, db := viewer.NewSystemViewerContext(t.Context()), s.db.Client
	db.HcmPerSecret.UpdateOneID(s.old.AmountID).SetPurgedAt(time.Now()).ClearCipher().ExecX(ctx)
	s.reader.call(t, movePath44, q, 409)
	if db.HcmPerDocket.Query().ExistX(ctx) || db.HcmPerPay.Query().OnlyX(ctx).ValidUntil != nil {
		t.Fatal("失效的组合仍生效")
	}
}
