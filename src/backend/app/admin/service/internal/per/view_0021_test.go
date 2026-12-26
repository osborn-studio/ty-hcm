// 核看只核必看原件，不用银行卡、缺件和普通预览拼凑审批依据。
package per

import (
	"strings"
	"testing"
)

// route21 代表一个已登录且由服务端选定来源的实际审批人。
func route21() ViewRoute {
	return ViewRoute{Tenant: 1, Book: 2, User: 3, Binding: 4, Case: 5, Revision: 6, OwnerEpoch: 7,
		Task: 8, Step: 1, Pool: 9, Generation: 1, Purpose: "APPROVAL"}
}

// grant21 构造直接授权的完整依据。
func grant21() ViewGrant {
	return ViewGrant{Route: route21(), Member: 10, Qualification: 1, Source: "synthetic", Scope: strings.Repeat("a", 64), Allowed: true}
}

// originals21 两面各一份，均为审批修订关联的已验真原件。
func originals21() OriginalSet {
	return OriginalSet{Document: "ID", Files: []Original{
		{ID: 10, Edition: 1, Secret: 11, UID: "front", Category: "ID_FRONT", Scope: "front-use"},
		{ID: 12, Edition: 1, Secret: 13, UID: "back", Category: "ID_BACK", Scope: "back-use"},
	}}
}

// TestPER0021Faces 两份正反面、明确双面单件和其他证件资料页，不允许借银行卡补缺。
func TestPER0021Faces(t *testing.T) {
	s := originals21()
	if !s.Valid("APPROVAL") {
		t.Fatal("双面未通过")
	}
	s.Files = s.Files[:1]
	for _, slot := range []string{"ID_FRONT", "ID_BACK", "ID_BOTH", "ID_INFO", "BANK_CARD", "UNKNOWN"} {
		s.Files[0].Category = slot
		if s.Valid("APPROVAL") {
			t.Fatal("缺面或错误资料放行", slot)
		}
	}
	checkSingle21(t, s)
}

// checkSingle21 显式双面同件与其他证件资料页分别核验。
func checkSingle21(t *testing.T, s OriginalSet) {
	s.Files[0].Category = "ID_BOTH"
	s.Confirmed = true
	if !s.Valid("APPROVAL") {
		t.Fatal("明确的双面文件被拒")
	}
	// 护照只核资料页。
	s.Document = "PASSPORT"
	s.Other = true
	s.Confirmed = false
	if s.Valid("APPROVAL") {
		t.Fatal("其他证件沿用身份证核看")
	}
	s.Files[0].Category = "ID_INFO"
	if !s.Valid("APPROVAL") {
		t.Fatal("资料页被拒")
	}
}

// TestPER0021Source 每个来源独立核实，授权不完整、代理资格缺失和用途错误均拒绝。
func TestPER0021Source(t *testing.T) {
	g := grant21()
	if !g.Valid(route21()) {
		t.Fatal("完整直接来源误拒")
	}
	g.Delegated = true
	if g.Valid(route21()) {
		t.Fatal("代理缺少被代理人")
	}
	// 只有补齐原人的绑定和资格才可以代理。
	g.Principal = 31
	g.PrincipalBinding = 32
	g.PrincipalQualification = 33
	if !g.Valid(route21()) {
		t.Fatal("完整代理来源误拒")
	}
	checkSource21(t, g)
}

// checkSource21 不能拿别人的登记拼成授权。
func checkSource21(t *testing.T, g ViewGrant) {
	g.Route.Binding++
	if g.Valid(route21()) {
		t.Fatal("跨绑定复用")
	}
	g = grant21()
	g.Allowed = false
	if g.Valid(route21()) {
		t.Fatal("显式拒绝被放行")
	}
}

// TestPER0021WrongPurpose 用途与所需的锁和任务依据必须一致。
func TestPER0021WrongPurpose(t *testing.T) {
	r := route21()
	bad := []ViewRoute{r, r, r, r, r, r, r, r, r}
	bad[0].Task = 0
	bad[1].Generation = 0
	bad[2].Pool = 0
	bad[3].Review = 1
	bad[4].Purpose = "PREVIEW"
	bad[5].Step = 0
	bad[6].Revision = 0
	bad[7].Purpose = "APPROVE"
	bad[8].OwnerEpoch = 0
	// 任一处缺失都不能签发核看记录。
	for _, v := range bad {
		if v.Valid() {
			t.Fatal("用途错配")
		}
	}
}

// TestPER0021PDF 调用与 0020 相同的结构验证，拒绝伪装后缀及截断。
func TestPER0021PDF(t *testing.T) {
	raw := syntheticPDF()
	if !OriginalBytes("pdf", raw) || OriginalBytes("png", raw) || OriginalBytes("pdf", raw[:12]) {
		t.Fatal("原件格式核验错误")
	}
}

// TestPER0021Unclear 缺少证件类型、重复文件或来源不明的请求不能核看。
func TestPER0021Unclear(t *testing.T) {
	s := originals21()
	s.Document = " "
	if s.Valid("APPROVAL") {
		t.Error("没有证件类型")
	}
	s = originals21()
	s.Files[1].UID = s.Files[0].UID
	if s.Valid("APPROVAL") {
		t.Error("两面借用同一份密文")
	}
	// 未知用途不能退回普通查看。
	s.Files = s.Files[:1]
	if s.Valid("OTHER") {
		t.Error("未知用途")
	}
}

// TestPER0021Documents 多件资料页自身要齐全，不能重复或借用其他类别。
func TestPER0021Documents(t *testing.T) {
	s := originals21()
	s.Document, s.Other = "PASSPORT", true
	s.Files[0].Category, s.Files[1].Category = "ID_INFO", "ID_INFO"
	s.Files = append(s.Files, Original{ID: 15, Edition: 1, Secret: 16, UID: "additional", Scope: "synthetic", Category: "ID_INFO"})
	if !s.Valid("APPROVAL") {
		t.Error("多件资料页被误拒")
	}
	s.Files[2].UID = s.Files[1].UID
	if s.Valid("APPROVAL") {
		t.Error("用同一密文凑数")
	}
	// 身份证的固定两面不接受额外的资料页。
	id := originals21()
	id.Files = append(id.Files, s.Files[0])
	if id.Valid("APPROVAL") {
		t.Error("额外资料借审批传送")
	}
}
