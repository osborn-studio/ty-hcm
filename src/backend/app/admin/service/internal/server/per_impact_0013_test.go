// 在办核验、两人并发和被动失权均使用真实业务表。
package server_test

import (
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperstewardship"
	"go-wind-admin/pkg/entgo/viewer"
)

// fieldCatalog13 核验人必须独立具备原件和核验资格。
func fieldCatalog13(items []object) []object {
	stores := items[0]["objects"].([]object)
	stores[0]["key"] = "4001"
	fields := object{"verification": []string{"read", "write"}, "name": []string{"read"}, "identity.kind": []string{"read"}, "identity.number": []string{"read"}, "identity.photo": []string{"original"}}
	profile := object{"fields": fields, "states": []string{"VERIFY"}}
	return append(approvalItems(items), object{"id": "per.verify", "resource": "personnel", "action": "verify", "name": "核验资料", "objects": stores, "profile": profile})
}

// waiting13 用当前真实绑定建立核验中的同企业登记。
func (l *fieldLab13) waiting13(t *testing.T) {
	t.Helper()
	l.waitingIn13(t, 1)
}

// waitingIn13 登记、原单和当版修订必须同属业务账套。
func (l *fieldLab13) waitingIn13(t *testing.T, book int64) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := l.db.Client.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	s := tx.HcmPerStewardship.Query().Where(hcmperstewardship.MemberID(int64(l.ids[0]))).OnlyX(ctx)
	c := tx.HcmCase.Create().SetTenantID(1).SetBookID(book).SetObjectKey("impact").SetBusinessCode("PER").SetCompanyKey("A").SaveX(ctx)
	// 核验中的修订绑定合成经办人的真实成员和人员关系。
	r := tx.HcmRevision.Create().SetTenantID(1).SetBookID(book).SetCaseID(c.ID).SetRevisionNo(c.CurrentNo).
		SetOwnerMemberID(s.MemberID).SetOwnerBindingID(s.BindingID).SetFormKey("entry").SetFormVersion("1").
		SetSubjectKey("field-subject").SetPayload([]byte("{}")).SetApprovalState("DRAFT").SaveX(ctx)
	tx.HcmPerDocket.Create().SetTenantID(1).SetBookID(book).SetCaseID(c.ID).SetRootCaseID(c.ID).SetRevisionID(r.ID).
		SetKind("ENTRY").SetSubjectKey(*r.SubjectKey).SetCompanyKey(c.CompanyKey).SetOrgID(4001).
		SetOwnerMember(s.MemberID).SetOwnerBindingID(s.BindingID).SetStage("VERIFY").SetFillMode("NONE").SetFillEpoch(1).
		SetAllowedFields([]byte("[]")).SetBasisDigest(strings.Repeat("a", 64)).SetForm([]byte("{}")).ExecX(ctx)
	ensure(t, tx.Commit())
}

// TestPER0013InFlight 预览后插入新单，原凭证即使版本相同也不能覆盖。
func TestPER0013InFlight(t *testing.T) {
	l := newFieldLab13(t)
	l.appoint13(t)
	l.initMatrix13(t)
	q := form13(t, l.reader, 4001)
	matrixCells13(q, "storeView")["salary"] = "read"
	preview13(t, l.reader, q)
	l.waiting13(t)
	l.reader.call(t, fieldsPath13+"save", q, 409)
	l.impact13(t)
}

// impact13 必看项及当前唯一经办失去修改权均拒绝。
func (l *fieldLab13) impact13(t *testing.T) {
	t.Helper()
	for key, right := range map[string]string{"identity.photo": "none", "verification": "read"} {
		q := form13(t, l.reader, 4001)
		matrixCells13(q, "handle")[key] = right
		p := preview13(t, l.reader, q)
		if p["inProgress"] != float64(1) || p["blocked"] != float64(1) {
			t.Fatal("未统计核验中的单据", key)
		}
		// 预览已经识别唯一经办人受阻，实际保存必须再次拦截。
		l.reader.call(t, fieldsPath13+"save", q, 409)
	}
	q := form13(t, l.reader, 4001)
	matrixCells13(q, "storeView")["salary"] = "read"
	if p := preview13(t, l.reader, q); p["eligible"] != float64(1) {
		t.Fatal("遗漏合法核验人")
	}
	save13(t, l.reader, q)
}

// TestPER0013Concurrent 两份独立合法请求只有一个能成功，另一份必须重读。
func TestPER0013Concurrent(t *testing.T) {
	l := newFieldLab13(t)
	l.appoint13(t)
	l.initMatrix13(t)
	srv := httptest.NewServer(l.http)
	defer srv.Close()
	a, b := form13(t, l.reader, 4001), form13(t, l.checker, 4001)
	matrixCells13(a, "storeView")["salary"] = "read"
	matrixCells13(b, "storeView")["exitReason"] = "read"
	// 两次预览都在提交前完成，保证两方从同一版本竞争。
	preview13(t, l.reader, a)
	preview13(t, l.checker, b)
	results := make(chan int, 2)
	for f, q := range map[*fixture]object{l.reader: a, l.checker: b} {
		go func() { code, _ := personnelPost(srv, f.token, fieldsPath13+"save", q); results <- code }()
	}
	got := []int{<-results, <-results}
	slices.Sort(got)
	if !slices.Equal(got, []int{200, 409}) {
		t.Fatal("并发保存未拒绝旧版", got)
	}
}

// TestPER0013Passive 仅一人仍可改，零人沿用且不得由管理员代办。
func TestPER0013Passive(t *testing.T) {
	l := newFieldLab13(t)
	l.appoint13(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	l.db.Client.Membership.UpdateOneID(l.ids[1]).SetEndAt(time.Now().Add(-time.Second)).ExecX(ctx)
	l.initMatrix13(t)
	l.db.Client.Membership.UpdateOneID(l.ids[0]).SetEndAt(time.Now().Add(-time.Second)).ExecX(ctx)
	list := l.call(t, fieldsPath13+"stewards/read", object{"companyKey": "A"}, 200)
	if list["needsBackup"] != true || len(list["memberIds"].([]any)) != 0 {
		t.Fatal("未提示缺位")
	}
	l.call(t, fieldsPath13+"read", object{"companyKey": "A"}, 403)
	l.verifySalary13(t, false)
}
