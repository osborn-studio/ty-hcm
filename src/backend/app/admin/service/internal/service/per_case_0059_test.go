// 新人入职从真实无宏工作簿读入，登记、授权和原件均用合成证据。
package service

import (
	"crypto/sha256"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perselect"
)

// hireSheet 固定入职日和安排，默认两名同名者不同登记，留空账号。
func hireSheet(t *testing.T) []perfile.Sheet {
	t.Helper()
	raw, e := perfile.HireLayout.Template([]string{"0001", "0002"})
	if e != nil {
		t.Fatal(e)
	}
	book, e := perfile.ReadWorkbook(raw)
	if e != nil {
		t.Fatal(e)
	}
	// 仅合成测试安排。
	for i := 1; i <= 2; i++ {
		copy(book[0].Rows[i][1:], []string{"合成姓名", "", "公司", "门店", "岗", "兼职工", "月薪组", "1032.45", "2028-02-29", "", "", "是", ""})
	}
	return book
}

// hireSource 只提供本次实际行的已核身份和前件，观察整批读取。
func hireSource(rows []perfile.Row) HireIndex {
	x := directory.ImportIndex{Tenant: 1, Receive: 2, Facts: map[int]perfile.ImportIdentity{}, Reviews: map[int]directory.ImportReview{}, History: map[string]perselect.PriorLine{}}
	m := map[int]HireMatch{}
	for _, r := range rows {
		k := r.Values["入职登记号"]
		f := perfile.ImportIdentity{Subject: "登记" + k, Company: "公司", RegKey: k, Book: 3}
		x.Facts[r.Line] = f
		x.Reviews[r.Line] = directory.ImportReview{Checked: true, Shortage: true, NeedSupervisor: true}
		x.History[f.Origin(x.Tenant)] = perselect.PriorLine{}
		m[r.Line] = HireMatch{Registration: k, Subject: f.Subject, Decision: "NEW", Login: r.Values["登录账号"]}
	}
	return HireIndex{Index: x, Matches: m}
}

// checkedHires 同名同安排者按登记核实为不同新人。
func checkedHires(x HireIndex) {
	for i, h := range x.Matches {
		if h.Registration == "0001" {
			h.Verified = 101
		} else {
			h.Verified = 102
		}
		x.Matches[i] = h
	}
}

// previewHires 仅调用一遍批量核查，模拟 0057 文件验签与 0058 选组。
func previewHires(t *testing.T, book []perfile.Sheet, change func(HireIndex)) HirePreview {
	t.Helper()
	raw, e := perfile.Workbook(book)
	if e != nil {
		t.Fatal(e)
	}
	return previewRawHires(t, raw, change)
}

// previewRawHires 每次重读同一份已签收字节，重新打包可能改变归档成员顺序与全件摘要。
func previewRawHires(t *testing.T, raw []byte, change func(HireIndex)) HirePreview {
	t.Helper()
	p := directory.ImportPreflight{Layout: perfile.HireLayout, Revision: "版本1", Scope: "范围1", First: time.Unix(1800000000, 0), Digest: sha256.Sum256(raw)}
	// 一次读取全部相关身份。
	calls := 0
	got, e := ReviewHires(p, raw, p.First, func(rows []perfile.Row) (HireIndex, error) {
		calls++
		x := hireSource(rows)
		change(x)
		return x, nil
	})
	if e != nil || calls != 1 || len(got.Notices()) != 2 || got.Snapshot() == "" {
		t.Fatal("真实预检失败", e, calls)
	}
	return got
}

// TestPER0059Verify 相同安排的两人不自动合并，逐人核清后编制不足仅提醒。
func TestPER0059Verify(t *testing.T) {
	book := hireSheet(t)
	p := previewHires(t, book, func(HireIndex) {})
	for _, n := range p.Notices() {
		if n.State != "VERIFY" {
			t.Fatal("同名同安排未经核实")
		}
	}
	// 核实后按不同原登记选择。
	p = previewHires(t, book, checkedHires)
	if p.Notices()[0].Key == p.Notices()[1].Key {
		t.Fatal("同名误合并")
	}
	for _, n := range p.Notices() {
		if n.State != "ELIGIBLE" || !n.Shortage || !n.NeedSupervisor {
			t.Fatal("丢失提示或误拦")
		}
	}
	checkHirePrivacy(t, p)
}

// checkHirePrivacy 对外提示不泄露原字段和工资。
func checkHirePrivacy(t *testing.T, p HirePreview) {
	t.Helper()
	raw, e := json.Marshal(p.Notices())
	if e != nil || strings.Contains(string(raw), "合成姓名") || strings.Contains(string(raw), "1032.45") {
		t.Fatal("泄露上传原文")
	}
}

// TestPER0059Account 不同人共用同一账号时须先核对。账号空白才允许走新开户。
func TestPER0059Account(t *testing.T) {
	book := hireSheet(t)
	book[0].Rows[1][2], book[0].Rows[2][2] = "loginA", "loginA"
	book[0].Rows[2][1] = "另一人"
	p := previewHires(t, book, checkedHires)
	requireHireVerify(t, p)
	// 改用独立账号还须核实归属。
	book[0].Rows[2][2] = "loginB"
	p = previewHires(t, book, func(x HireIndex) {
		h := x.Matches[2]
		h.Account = 19
		x.Matches[2] = h
	})
	if p.Notices()[0].State != "ELIGIBLE" || p.Notices()[1].State != "VERIFY" {
		t.Fatal("未区分已核实和未核实的已有账号")
	}
}

// TestPER0059Route 原号已核归属时查原单，返聘办理重入，不能在新人模板开户。
func TestPER0059Route(t *testing.T) {
	p := previewHires(t, hireSheet(t), func(x HireIndex) {
		checkedHires(x)
		a, b := x.Matches[2], x.Matches[3]
		a.Decision, a.Original = "ORIGINAL", "0008"
		b.Decision = "REHIRE"
		x.Matches[2], x.Matches[3] = a, b
	})
	n := p.Notices()
	if n[0].State != "ORIGINAL" || n[1].State != "REHIRE" {
		t.Fatal("未转原单或重入")
	}
}

// TestPER0059Missing 缺证据、串登记和跨批存在可疑人员时均不得直接发单。
func TestPER0059Missing(t *testing.T) {
	for _, alter := range []func(*HireMatch){
		func(h *HireMatch) { h.Decision = "未知" }, func(h *HireMatch) { h.Subject = "另人" }, func(h *HireMatch) { h.Registration = "0002" },
		func(h *HireMatch) { h.Suspect = true }, func(h *HireMatch) { h.Account = 13 }, func(h *HireMatch) { h.Login = "其他账号" },
	} {
		book := hireSheet(t)
		book[0].Rows[2][1] = "不同人"
		p := previewHires(t, book, func(x HireIndex) { h := x.Matches[2]; alter(&h); x.Matches[2] = h })
		if p.Notices()[0].State != "VERIFY" || p.Notices()[1].State != "ELIGIBLE" {
			t.Error("核对影响范围不准确")
		}
	}
}

// TestPER0059Original 已受理后即使换号内容待核也只回原登记，不开放再次发单。
func TestPER0059Original(t *testing.T) {
	book := hireSheet(t)
	first := previewHires(t, book, checkedHires)
	group := first.plan.Groups[0]
	attach := func(x HireIndex) {
		checkedHires(x)
		history := perselect.LineHistory{Group: group.Key, Digest: group.Unit.Digest, State: "ACCEPTED", Attempt: "首次", Count: 1}
		x.Index.History[group.Key] = perselect.PriorLine{ID: 1, Record: history}
	}
	// 同登记换行号保留原结果，改账号指回原单。
	i := group.Unit.Lines[0].Row - 1
	book[0].Rows[1], book[0].Rows[2] = book[0].Rows[2], book[0].Rows[1]
	if previewHires(t, book, attach).Notices()[2-i].State != "ACCEPTED" {
		t.Fatal("重传错误")
	}
	book[0].Rows[3-i][2] = "unknown"
	if previewHires(t, book, attach).Notices()[2-i].State != "ORIGINAL" {
		t.Fatal("改内容未回指原单")
	}
}

// TestPER0059SameProof 两个登记不能借用同一核实证明或者同一真实账号。
func TestPER0059SameProof(t *testing.T) {
	for _, account := range []bool{false, true} {
		book := hireSheet(t)
		if account {
			book[0].Rows[1][2], book[0].Rows[2][2] = "loginA", "loginB"
		}
		p := previewHires(t, book, func(x HireIndex) { duplicateHireProof(x, account) })
		requireHireVerify(t, p)
	}
}

// requireHireVerify 所有冲突登记都先核实，不放行任意一人。
func requireHireVerify(t *testing.T, p HirePreview) {
	t.Helper()
	for _, n := range p.Notices() {
		if n.State != "VERIFY" {
			t.Error("不同登记复用账号或核实证明")
		}
	}
}

// duplicateHireProof 两种登录名可能指向同一账号。
func duplicateHireProof(x HireIndex, account bool) {
	checkedHires(x)
	for i, m := range x.Matches {
		if account {
			m.Account = 7
		} else {
			m.Verified = 100
		}
		x.Matches[i] = m
	}
}
