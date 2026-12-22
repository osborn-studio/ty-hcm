// 使用真实审批、独立权限、旧号和名册回查更正前后归属。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	// 只读核对人员与工号历史。
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

const resolutionPath = "enterprise-personnel/resolutions/"

// resolutionItems 身份纠错的办理和审批不能由普通入职资格替代。
func resolutionItems(items []object) []object {
	items = termItems(items)
	for _, it := range items {
		action := map[string]string{"promote": "resolve", "term_approve": "resolution_approve"}[fmt.Sprint(it["action"])]
		if action != "" {
			items = append(items, object{"action": action, "id": "per." + action, "name": "身份更正" + action, "resource": "personnel", "profile": it["profile"], "objects": it["objects"]})
		}
	}
	return items
}

// resolutionSetup 先核准昨天到岗的自然人。
func resolutionSetup(t *testing.T) *termEnv {
	t.Helper()
	a := setupTermCatalog(t, resolutionItems)
	perDirect(t, a.fixture, a.userID, "resolve")
	perDirect(t, a.fixture, a.account, "resolution_approve")
	a.allowPeriod(t, "", "")
	return a
}

// resolutionSource 对象与可信核验依据仅来自批准原件。
func (a *termEnv) resolutionSource(t *testing.T, kind string, details object) object {
	t.Helper()
	key, day := "res-"+rand.Text(), a.day.Format(time.DateOnly)
	p := object{"bookId": fmt.Sprint(a.book.ID), "company": "co1", "employmentNo": a.job, "store": a.store, "axis": "RESOLUTION", "effectiveOn": day,
		"value": kind, "service": "PER_RESOLUTION", "authority": "LOCAL", "owner": "hr", "resolution": details}
	a.policy(t, "APPROVAL", "resolution-"+key, p)
	return object{"objectId": "a", "axis": "RESOLUTION", "sourceKey": key, "sourceVersion": "1", "requestId": rand.Text(), "effectiveOn": day}
}

// resolveApproval 同一人不得自批。
func (a *termEnv) resolveApproval(t *testing.T, q object) object {
	t.Helper()
	row := a.reader.call(t, resolutionPath+"create", q, 200)
	out := approvalConfirm(t, a.reader, approvalAction(row, "SUBMIT"))
	a.reader.call(t, approvalPath+"preview", approvalAction(out, "APPROVE"), 403)
	return approvalConfirm(t, a.checker, approvalAction(out, "APPROVE"))
}

// resolveApply 批准后到期处理，重放仅返回原结果。
func (a *termEnv) resolveApply(t *testing.T, q object) object {
	t.Helper()
	out := a.resolveApproval(t, q)
	cmd := entryAction(out, "DISPATCH")
	got := approvalConfirm(t, a.reader, cmd)
	if got["execution"] != "APPLIED" {
		t.Fatal("纠错未生效", got["execution"], got["issue"])
	}
	a.reader.call(t, approvalPath+"change", cmd, 200)
	return got
}

// resolutionNumber 工号纠错只改变明确指定的号码，不改变人员身份。
func resolutionNumber() object {
	return object{"from": "P0007", "to": "P0007", "oldStaff": "0007", "newStaff": "A190", "proof": "verified-change"}
}

// TestPERResolutionScope 未获权入口在读取来源前即拒绝。
func TestPERResolutionScope(t *testing.T) {
	a := resolutionSetup(t)
	q := a.resolutionSource(t, "NUMBER", resolutionNumber())
	if got := personnelHTTPCode(t, a.checker, resolutionPath+"create", q); got != 403 {
		t.Fatal("未获权应拒绝", got)
	}
	q["sourceKey"] = "missing-source"
	a.checker.call(t, resolutionPath+"create", q, 403)
	a.reader.call(t, termPath+"create", q, 400)
}

// TestPERResolutionNumber 核对历史行、当前号码和原始绑定。
func TestPERResolutionNumber(t *testing.T) {
	a := resolutionSetup(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	first := db.HcmPerIdentifier.Query().Where(hcmperidentifier.Kind("STAFF")).OnlyX(ctx)
	count := db.HcmPersonBinding.Query().CountX(ctx)
	a.call(t, resolutionPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	got := a.resolveApply(t, a.resolutionSource(t, "NUMBER", resolutionNumber()))
	if sizeOf(got["resolutionItems"]) != 1 || db.HcmPerResolution.Query().CountX(ctx) != 1 {
		t.Fatal("未登记完整差异")
	}
	// 原始凭据及人员绑定不得改写。
	old := db.HcmPerIdentifier.GetX(ctx, first.ID)
	if old.ReplacedBy == nil || old.ValueKey != "0007" || old.ProofRef != first.ProofRef || db.HcmPersonBinding.Query().CountX(ctx) != count {
		t.Fatal("错误覆盖历史")
	}
	row := oneRoster(t, rosterQuery(t, a.reader, object{"day": a.day.Format(time.DateOnly)}))
	if row["staffNo"] != "A190" || row["personNo"] != "P0007" {
		t.Fatal("工号或人号有误")
	}
}

// secondPersonnel 同店第二份独立原单，不能凭姓名自行推定同人。
func (a *termEnv) secondPersonnel(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	var spec object
	ensure(t, json.Unmarshal(db.HcmPerPolicy.Query().Where(hcmperpolicy.PolicyKeyHasPrefix("entry-")).OnlyX(ctx).Spec, &spec))
	secondOrigin(t, a.approvalEnv, "co1")
	spec["sourceKey"] = "row-b"
	out := freeReady(t, a.approvalEnv, spec, "unit2")
	if approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))["execution"] != "APPLIED" {
		t.Fatal("第二份未生效")
	}
}

// TestPERResolutionMergeSplit 当前按保留人计数，拆分必须逐项反向核准。
func TestPERResolutionMergeSplit(t *testing.T) {
	a := resolutionSetup(t)
	a.secondPersonnel(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	a.call(t, resolutionPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	details := object{"from": "P0007", "to": "P0008", "proof": "double-checked", "sealed": []string{"attendance-12", "pay-12"}}
	got := a.resolveApply(t, a.resolutionSource(t, "MERGE", details))
	// 逐项核对引用与待核交接。
	n := sizeOf(got["resolutionItems"])
	old := db.HcmPerPerson.Query().Where(hcmperperson.PersonNo("P0007")).OnlyX(ctx)
	if old.State != "MERGED" || old.CanonicalID == nil || n < 7 || db.HcmPerHandoff.Query().CountX(ctx) != 2 {
		t.Fatal("遗漏合并或封存引用", n)
	}
	a.verifyIdentityCount(t, 1)
	a.checkSplit(t, details, n)
}

// checkSplit 核准拆分时必须带原合并号，历史人号仍能回查更正归属。
func (a *termEnv) checkSplit(t *testing.T, details object, n int) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	old := db.HcmPerPerson.Query().Where(hcmperperson.PersonNo("P0007")).OnlyX(ctx)
	row := oneRoster(t, rosterQuery(t, a.reader, object{"day": a.day.Format(time.DateOnly), "personNo": "P0007"}))
	if row["personNo"] != "P0008" {
		t.Fatal("历史人号未定位到保留人")
	}
	// 拆分必须引用实际合并修订。
	prior := db.HcmPerResolution.Query().FirstX(ctx).RevisionID
	details["from"], details["to"], details["prior"] = "P0008", "P0007", fmt.Sprint(prior)
	details["sealed"] = []string{"pay-12"}
	a.reader.call(t, resolutionPath+"create", a.resolutionSource(t, "SPLIT", details), 409)
	details["sealed"] = []string{"pay-12", "attendance-12"}
	a.resolveApply(t, a.resolutionSource(t, "SPLIT", details))
	if db.HcmPerPerson.GetX(ctx, old.ID).State != "ACTIVE" || db.HcmPerResolution.Query().CountX(ctx) != 2*n {
		t.Fatal("拆分未反向覆盖")
	}
	a.verifyIdentityCount(t, 2)
}

// verifyIdentityCount 同人不同号在正式名册按有效归属汇总。
func (a *termEnv) verifyIdentityCount(t *testing.T, n int) {
	t.Helper()
	out := rosterQuery(t, a.reader, object{"day": a.day.Format(time.DateOnly)})
	if sizeOf(out["items"]) != 2 || fmt.Sprint(out["people"]) != fmt.Sprint(n) {
		t.Fatal("按人汇总不一致", out["people"])
	}
}
