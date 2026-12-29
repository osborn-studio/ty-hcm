// 审批详情的跨日岗位、关联单记录、原岗沿用和调薪边界。
package server_test

import (
	"crypto/rand"
	"fmt"
	"strings"
	"testing"
	"time"
)

// TestPERPage0003CompareRelation 免占转全职按历史交集显示，预占不能再算缺额。
func TestPERPage0003CompareRelation(t *testing.T) {
	a := labor46(t)
	a.advance7(t, 2)
	part := a.partInput7(false)
	part["effectiveOn"], part["lastDay"] = a.date7(2), a.date7(3)
	a.apply7(t, a.send7(t, postChange45, part))
	a.advance7(t, 4)
	a.reload7()
	sent := a.fullTime46(t, 1)
	d := a.checker.call(t, comparePath, compareQuery(sent), 200)["comparison"].(object)
	// 跨日区间分别对应主岗和短期兼岗。
	posts := d["posts"].([]any)
	if len(posts) != 2 || posts[0].(object)["shortage"] != float64(0) || posts[1].(object)["first"] != a.date7(2) || posts[1].(object)["last"] != a.date7(3) {
		t.Fatal("交集期间或本单占用不符")
	}
	if d["before"].(object)["relation"] != "劳务" || d["after"].(object)["relation"] != "全职" {
		t.Fatal("用工类型须用中文名称")
	}
}

// TestPERPage0003ComparePay 调薪金额沿用专用查阅，通用对照只给入口。
func TestPERPage0003ComparePay(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{})
	a.term7(t, "pay_change")
	a.advance7(t, 1)
	q := a.action7(1)
	q["kind"], q["amount"] = "PAY", "12947.58"
	sent := a.send7(t, movePath44, q)
	row := a.checker.call(t, comparePath, compareQuery(sent), 200)
	if row["comparison"].(object)["payComparison"] != true || strings.Contains(fmt.Sprint(row), "12947.58") || strings.Contains(fmt.Sprint(row), "6300.00") {
		t.Fatal("金额越界或缺少查阅提示")
	}
	// 原受控查询仍须单独核准。
	view := object{"caseId": sent["caseId"], "requestId": rand.Text()}
	r := a.checker.call(t, payView47, view, 200)
	if r["before"] != "6300.00" || r["after"] != "12947.58" || r["unit"] != "MONTH" {
		t.Fatal("调薪专用对照有误")
	}
}

// TestPERPage0003CompareSupport 已批准离职改期时支援按自然止日封顶，记录只归当前单。
func TestPERPage0003CompareSupport(t *testing.T) {
	a := supportExit52(t)
	sent := approvalConfirm(t, a.reader, a.change52("RESCHEDULE_EXIT"))
	d := a.checker.call(t, comparePath, compareQuery(sent), 200)["comparison"].(object)
	posts := d["posts"].([]any)
	if len(posts) != 2 || posts[1].(object)["kind"] != "SECONDMENT" || posts[1].(object)["change"] != "NONE" || posts[1].(object)["proposedLast"] != a.day.AddDate(0, 0, 1).Format(time.DateOnly) {
		t.Fatal("关联支援应随离职结束且不超过自然止日")
	}
	// 原离职受理上记录的关联命令也属于这份申请。
	records, _ := d["records"].([]any)
	if len(records) != 1 || records[0].(object)["action"] != "RESCHEDULE_EXIT" {
		t.Fatal("没有准确归集本单申请事件")
	}
}

// TestPERPage0003CompareKeep 同岗换组不能虚报新占、释放或短缺。
func TestPERPage0003CompareKeep(t *testing.T) {
	s, a := paidSlices44(t)
	originalUse0033(t, a.termEnv)
	sent := s.sentMove44(t, a.samePostInput44(t, s))
	d := a.checker.call(t, comparePath, compareQuery(sent), 200)["comparison"].(object)
	posts := d["posts"].([]any)
	if len(posts) != 1 || posts[0].(object)["change"] != "KEEP" || posts[0].(object)["shortage"] != float64(0) {
		t.Fatal("原岗沿用应保留原实占")
	}
}

// TestPERPage0003CompareEarlier 截止从支援自然止日之后改到之前，仍须显示这次被缩短的支援。
func TestPERPage0003CompareEarlier(t *testing.T) {
	a := supportExit52(t)
	first := approvalConfirm(t, a.reader, a.change52("RESCHEDULE_EXIT"))
	approvalConfirm(t, a.checker, approvalAction(first, "APPROVE"))
	q := a.change52("RESCHEDULE_EXIT")
	last := a.day.Format(time.DateOnly)
	q["exitChange"] = object{"lastDay": last}
	next := approvalConfirm(t, a.reader, q)
	d := a.checker.call(t, comparePath, compareQuery(next), 200)["comparison"].(object)
	// 支援的原末日早于延后过的原工作截止。
	posts := d["posts"].([]any)
	if len(posts) != 2 || posts[1].(object)["originalLast"] != a.day.AddDate(0, 0, 1).Format(time.DateOnly) || posts[1].(object)["proposedLast"] != last {
		t.Fatal("遗漏被缩短的支援或误用主岗原截止")
	}
}
