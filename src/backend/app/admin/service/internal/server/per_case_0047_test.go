// 调薪通过正式工资组、密封金额和公用审批池核对，不使用外部待遇批准号。
package server_test

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpay"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperterm"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/server"
	"go-wind-admin/pkg/entgo/viewer"
)

const payView47 = "enterprise-personnel/moves/pay"

// payItems47 只有专门的工资审批权能读前后金额。
func payItems47(items []object) []object {
	items = policyActions11(closingItems0017(items))
	for _, it := range items {
		if it["id"] == "per.pay_change" {
			f := it["profile"].(object)["fields"].(object)
			f["salary"], f["history.salary"] = []string{"read", "write"}, []string{"read"}
		}
	}
	f := object{"employmentNo": []string{"read"}, "effectiveOn": []string{"read"}, "term": []string{"read"}, "history.salary": []string{"read"}, "salary": []string{"read"}}
	return append(items, object{"id": "per.pay_approve", "name": "调薪核准", "resource": "personnel", "action": "pay_approve", "objects": items[0]["objects"], "profile": approvalProfile("approve", f)})
}

// salary47 新老金额采用同一企业密封器，确认人无金额权限。
type salary47 struct {
	*termEnv
	vault   *per.Envelope  // 合成密封器
	officer *fixture       // 独立确认
	old     *ent.HcmPerPay // 原有效待遇
	grant   object         // 专用审批授权
}

// paySetup47 用昨日正式工作和独立核准的工资组创建起始待遇。
func paySetup47(t *testing.T) *salary47 {
	t.Helper()
	return salaryCatalog47(t, payItems47)
}

// salaryCatalog47 只在支援用例中加入接收店及支援办理权限。
func salaryCatalog47(t *testing.T, catalog func([]object) []object) *salary47 {
	t.Helper()
	s := salaryBase47(t, catalog)
	s.seed47(t)
	return s
}

// salaryBase47 同一份工作可从不同的已核准工资单位发起变更。
func salaryBase47(t *testing.T, catalog func([]object) []object) *salary47 {
	t.Helper()
	a := setupTermCatalog(t, catalog)
	// 给核准与办理分配独立的原始授权。
	perDirect(t, a.fixture, a.userID, per.ConfigLoad)
	perDirect(t, a.fixture, a.account, per.ConfigConfirm)
	perDirect(t, a.fixture, a.userID, "pay_change")
	s := &salary47{termEnv: a, officer: a.approvalAgent(t, "term_execute", "term_terminate")}
	s.vault = moveVault47(t, s.reader, s.checker, s.officer).Reader(1, "SALARY", 1)
	a.publishTerms(t)
	installPool0015(t, a.fixture)
	return s
}

// moveVault47 仅为合成测试装配同一企业的说明、工资用途，逐个请求仍须验权。
func moveVault47(t *testing.T, accounts ...*fixture) *data.PersonnelKeys {
	t.Helper()
	rows := vaultRows19()
	rows[0].Item, rows[1].Item = "SALARY", "EXEMPT_REASON"
	defer clear(rows)
	keys, err := data.LoadPersonnelKeys(vaultFile19(t, rows))
	ensure(t, err)
	for _, f := range accounts {
		f.http = server.NewPersonnelHTTP(f.platform, f.db.Client, keys)
	}
	return keys
}

// seed47 待遇轴的值引用真实 pay 行，不把金额写入工作和主岗。
func (s *salary47) seed47(t *testing.T) {
	t.Helper()
	s.seedPay47(t, "MONTH", nil)
}

// seedPay47 按实际核准的单位及适用店建立原待遇，金额使用企业工资用途。
func (s *salary47) seedPay47(t *testing.T, unit string, stores []int64) {
	t.Helper()
	db, ctx := s.db.Client, viewer.NewSystemViewerContext(t.Context())
	seg := db.HcmPerSegment.Query().OnlyX(ctx)
	spec := object{"group": seg.PayGroup, "payor": seg.PayorKey, "unit": unit, "currency": seg.Currency, "responsibilityVersion": 1}
	q := s.publication11(t, "APPROVAL", "PAYROLL", spec)
	q.Draft.From = seg.ValidFrom.Format(time.DateOnly)
	var id int64
	if len(stores) == 0 {
		id = s.publish11(t, q, 0)
	} else {
		spec["orgScope"] = stores
		id = s.approvedPayroll47(t, "two-shops", spec, seg.ValidFrom)
	}
	// 原金额关联昨日到岗人员和原修订。
	secret := s.amount47(t, seg)
	s.old = db.HcmPerPay.Create().SetTenantID(1).SetOriginBookID(1).SetRevisionID(seg.RevisionID).SetEmploymentID(seg.EmploymentID).
		SetPayGroup(seg.PayGroup).SetCurrency(seg.Currency).SetUnitKey(unit).SetPolicyID(id).SetAmountID(secret).SetValidFrom(seg.ValidFrom).SaveX(ctx)
	db.HcmPerTerm.Create().SetTenantID(1).SetOriginBookID(1).SetRevisionID(seg.RevisionID).SetEmploymentID(seg.EmploymentID).
		SetAxis("PAY_BASIS").SetValueKey(fmt.Sprint(s.old.ID)).SetProofRef(seg.ProofRef).SetValidFrom(seg.ValidFrom).ExecX(ctx)
}

// amount47 金额仅在用例内加密，避免把合成明文送入数据库日志。
func (s *salary47) amount47(t *testing.T, seg *ent.HcmPerSegment) int64 {
	t.Helper()
	db, ctx := s.db.Client, viewer.NewSystemViewerContext(t.Context())
	ref := per.SecretRef{Tenant: 1, UID: rand.Text(), Item: "SALARY", Version: 1}
	raw, err := s.vault.Seal(ref, []byte("11832.26"))
	ensure(t, err)
	job := db.HcmPerEmployment.GetX(ctx, seg.EmploymentID)
	return db.HcmPerSecret.Create().SetTenantID(1).SetUID(ref.UID).SetItem(ref.Item).SetPersonID(job.PersonID).
		SetKeyVersion(1).SetCipher(raw).SetDigest(fmt.Sprintf("%x", sha256.Sum256(raw))).SaveX(ctx).ID
}

// salaryInput47 独立调薪不接受前值和单位。
func (s *salary47) salaryInput47(t *testing.T) object {
	t.Helper()
	q := s.moveInput44(t, 0)
	q["kind"], q["amount"], q["reason"] = "PAY", "12947.58", "合成调薪说明"
	return q
}

// TestPER0047Docket 无调薪批准人不得送审，独立执行人不可读金额。
func TestPER0047Docket(t *testing.T) {
	s := paySetup47(t)
	q := s.salaryInput47(t)
	draft := s.reader.call(t, movePath44, q, 200)
	s.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 409)
	s.grant = perDirect(t, s.fixture, s.account, "pay_approve")
	sent := approvalConfirm(t, s.reader, approvalAction(draft, "SUBMIT"))
	s.compare47(t, sent)
	// 批准只产生指令，不可提前写入待遇。
	ready := approvalConfirm(t, s.checker, approvalAction(sent, "APPROVE"))
	s.checkCounts(t, 2, 0)
	s.readAt47(t, 0, amount47{"MONTH", "CNY", "11832.26"})
	s.confirmMove44(t, s.officer, ready)
	s.actual47(t)
	s.readAt47(t, -1, amount47{"MONTH", "CNY", "11832.26"})
	s.readAt47(t, 0, amount47{"MONTH", "CNY", "12947.58"})
}

// compare47 当前有权的应办人可见单位、币种和前后金额，执行人不可查看。
func (s *salary47) compare47(t *testing.T, sent object) {
	t.Helper()
	q := object{"caseId": sent["caseId"], "requestId": rand.Text()}
	s.officer.call(t, payView47, q, 403)
	q["requestId"] = rand.Text()
	r := s.checker.call(t, payView47, q, 200)
	if r["before"] != "11832.26" || r["after"] != "12947.58" || r["unit"] != "MONTH" || r["currency"] != s.old.Currency {
		t.Fatal("调薪前后对照不完整")
	}
	db, ctx := s.db.Client, viewer.NewSystemViewerContext(t.Context())
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	row := db.HcmRevision.GetX(ctx, d.RevisionID)
	if bytes.Contains(d.Form, []byte("12947.58")) || bytes.Contains(row.Payload, []byte("12947.58")) || bytes.Contains(row.Snapshot, []byte("12947.58")) {
		t.Fatal("原件含明文金额")
	}
}

// actual47 只切金额及其引用，保证正式版本与日期一一对应。
func (s *salary47) actual47(t *testing.T) {
	t.Helper()
	s.checkCounts(t, 3, 1)
	db, ctx := s.db.Client, viewer.NewSystemViewerContext(t.Context())
	old := db.HcmPerPay.GetX(ctx, s.old.ID)
	p := db.HcmPerPay.Query().Where(hcmperpay.ValidUntilIsNil()).OnlyX(ctx)
	axis := db.HcmPerTerm.Query().Where(hcmperterm.Axis("PAY_BASIS"), hcmperterm.ValidUntilIsNil()).OnlyX(ctx)
	if old.ValidUntil == nil || !old.ValidUntil.Equal(s.day) || !p.ValidFrom.Equal(s.day) || axis.ValueKey != fmt.Sprint(p.ID) || axis.RevisionID != p.RevisionID || p.AmountID == old.AmountID || p.PolicyID != old.PolicyID {
		t.Fatal("未接续原待遇和待遇轴")
	}
	// 按实际引用解密，防止新行沿用旧金额。
	r := db.HcmPerSecret.GetX(ctx, p.AmountID)
	raw, err := s.vault.Open(per.SecretRef{Tenant: 1, UID: r.UID, Item: "SALARY", Version: r.KeyVersion}, *r.Cipher)
	if err != nil || string(raw) != "12947.58" {
		t.Fatal("新待遇错用金额")
	}
}

// approved47 保留批准人当时真实选中的授权，后续只操作原人。
func (s *salary47) approved47(t *testing.T) object {
	t.Helper()
	s.grant = perDirect(t, s.fixture, s.account, "pay_approve")
	sent := s.sentMove44(t, s.salaryInput47(t))
	return approvalConfirm(t, s.checker, approvalAction(sent, "APPROVE"))
}

// TestPER0047Revoked 一般审批权保留，失去调薪专权后不得执行、恢复或认定永久失效。
func TestPER0047Revoked(t *testing.T) {
	s := paySetup47(t)
	ready := s.approved47(t)
	q := pendingAction(t, s.officer, entryAction(ready, "DISPATCH"))
	revoke := directRequest(t, s.fixture, s.account, "REVOKE")
	revoke["recordId"], revoke["recordVersion"] = s.grant["id"], s.grant["version"]
	directCommit(t, s.fixture, revoke)
	// 旧预览失效后按实际临时受阻登记，不产生永久终止决定。
	s.officer.call(t, approvalPath+"change", q, 409)
	blocked := approvalConfirm(t, s.officer, entryAction(ready, "BLOCK"))
	s.officer.call(t, approvalPath+"preview", entryAction(blocked, "RESTORE"), 409)
	s.officer.call(t, approvalPath+"preview", endRequest(blocked), 403)
	db, ctx := s.db.Client, viewer.NewSystemViewerContext(t.Context())
	if blocked["issue"] != "PER_DEPENDENCY" || db.HcmPerDecision.Query().CountX(ctx) != 0 || db.HcmPerPay.Query().OnlyX(ctx).ValidUntil != nil {
		t.Fatal("暂时缺权被当成永久失权")
	}
	s.readAt47(t, 0, amount47{"MONTH", "CNY", "11832.26"})
	s.checkCounts(t, 2, 0)
}

// TestPER0047Ended 原批准人绑定有真实结束证据才可独立终止，原待遇和实占不动。
func TestPER0047Ended(t *testing.T) {
	s := paySetup47(t)
	ready := s.approved47(t)
	db, ctx := s.db.Client, viewer.NewSystemViewerContext(t.Context())
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	task := db.HcmTask.Query().Where(hcmtask.RevisionID(d.RevisionID)).OnlyX(ctx)
	db.HcmPersonBinding.UpdateOneID(*task.AssigneeBindingID).SetEndedAt(time.Now().UTC()).SetEvidenceRef("ended-pay-officer").AddVersion(1).ExecX(ctx)
	// 本次批准不能转让给其他人。
	blocked := approvalConfirm(t, s.officer, entryAction(ready, "BLOCK"))
	closed := approvalConfirm(t, s.officer, endRequest(blocked))
	if closed["execution"] != "TERMINATED" || db.HcmPerPay.Query().OnlyX(ctx).ValidUntil != nil {
		t.Fatal("未按原依据关闭或改变了原待遇")
	}
	s.checkCounts(t, 2, 0)
}

// loanPayItems47 两类事项共用同一正式工作，审批动作不能互代。
func loanPayItems47(items []object) []object {
	loans := loanItems(slices.Clone(items))
	pay := payItems47(items)
	for _, it := range loans {
		if action, _ := it["id"].(string); strings.HasPrefix(action, "per.secondment") {
			pay = append(pay, it)
		}
	}
	for _, it := range pay {
		it["objects"] = loans[0]["objects"]
	}
	return pay
}

// TestPER0047DuringSupport 用真实接收、批准与支援结果验证调薪不重切主岗或派出份额。
func TestPER0047DuringSupport(t *testing.T) {
	s := salaryCatalog47(t, loanPayItems47)
	a := &transferEnv{termEnv: s.termEnv}
	a.receivingOrg(t)
	a.allowPeriod(t, "", "")
	for _, store := range []string{"a", "b"} {
		a.transferGrant(t, a.userID, "secondment", store)
		a.transferGrant(t, a.account, "secondment_approve", store)
	}
	a.call(t, loanPath+"publish", a.crossRule15(t, "secondment", "b"), 200)
	a.loanApply(t, a.loanSpec(t))
	// 以数据库中实际段及原实占作完整对照。
	before := s.postFacts47(t)
	ready := s.approved47(t)
	s.confirmMove44(t, s.officer, ready)
	if s.postFacts47(t) != before || s.db.Client.HcmPerPay.Query().CountX(viewer.NewSystemViewerContext(t.Context())) != 2 {
		t.Fatal("支援中调薪改变了任职或份额")
	}
}

// postFacts47 固定顺序读取正式主岗和支援段，含份额、占用依据和期间。
func (s *salary47) postFacts47(t *testing.T) string {
	t.Helper()
	db, ctx := s.db.Client, viewer.NewSystemViewerContext(t.Context())
	rows := db.HcmPerSegment.Query().Order(ent.Asc("id")).AllX(ctx)
	if len(rows) != 2 || rows[1].Kind != "SECONDMENT" || rows[1].ParentID == nil || *rows[1].ParentID != rows[0].ID || rows[1].ShareKey != rows[0].ShareKey {
		t.Fatal("缺少共用原份额的有效支援")
	}
	_, sum := digestSpec(t, object{"posts": rows, "seat": db.HcmPerSeat.Query().OnlyX(ctx)})
	return sum
}

// TestPER0047NoRead 写权限不包含同一份许可下的查看用途时不允许填金额。
func TestPER0047NoRead(t *testing.T) {
	s := salaryCatalog47(t, func(items []object) []object {
		rows := payItems47(items)
		for _, it := range rows {
			if it["id"] == "per.pay_change" {
				it["profile"].(object)["fields"].(object)["salary"] = []string{"write"}
			}
		}
		return rows
	})
	s.reader.call(t, movePath44, s.salaryInput47(t), 403)
	if s.db.Client.HcmPerDocket.Query().CountX(viewer.NewSystemViewerContext(t.Context())) != 0 {
		t.Fatal("无查看用途仍保存了调薪草稿")
	}
}
