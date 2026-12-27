// 两家门店的名册、调动与审批各自授权，岗位使用真实平台记录。
package server_test

import (
	"crypto/rand"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// transferItems 使用实际门店号，两份独立许可各有完整字段。
func transferItems(items []object) []object {
	items = receptionItems15(termItems(items), "transfer")
	stores := items[0]["objects"].([]object)
	stores[1]["key"] = "4002"
	return transferActions47(items)
}

// transferActions47 正式入职目录仅增三项独立调动许可，避免重复安装整套旧表单。
func transferActions47(items []object) []object {
	stores := items[0]["objects"].([]object)
	fields := object{"employmentNo": []string{"read"}, "effectiveOn": []string{"read"}, "assignment": []string{"write"}}
	edit := object{"fields": fields, "states": []string{"DRAFT"}, "flow": "submit", "node": "submit"}
	review := approvalProfile("approve", object{"employmentNo": []string{"read"}, "effectiveOn": []string{"read"}, "assignment": []string{"read"}})
	execute := object{"fields": review["fields"], "states": []string{"READY", "CHECKING", "BLOCKED"}, "flow": "confirm", "node": "execute"}
	items = append(items, object{"id": "per.transfer_execute", "resource": "personnel", "action": "transfer_execute", "name": "恢复调动", "objects": stores, "profile": execute})
	return append(items, object{"id": "per.transfer", "resource": "personnel", "action": "transfer", "name": "调动", "objects": stores, "profile": edit},
		object{"id": "per.transfer_approve", "resource": "personnel", "action": "transfer_approve", "name": "调动审批", "objects": stores, "profile": review})
}

// transferEnv 使用上一个完整月份的十六日，不依赖运行时恰逢十六号。
type transferEnv struct {
	*termEnv
	grant object // 接收门店操作授权
}

// transferGrant 只改变合成账号的指定范围和业务日期。
func (a *transferEnv) transferGrant(t *testing.T, id any, action, store string) object {
	t.Helper()
	q := directRequest(t, a.fixture, id, "GRANT")
	q["objectId"], q["itemId"], q["dateFrom"] = ""+store, "per."+action, a.day.AddDate(0, 0, -15).Format(time.DateOnly)
	// 正式切换后直授须先有独立核准件，再按最新预览令牌提交。
	grantDocument(t, directApproval(t, a.fixture, q))
	return directCommit(t, a.fixture, q)
}

// transferSetup 核准人员先在甲店实际入职。
func transferSetup(t *testing.T, both bool) *transferEnv {
	t.Helper()
	return setupTransferItems(t, both, transferItems)
}

// setupTransferItems 沿用相同的真实入职，按用例独立指定目录。
func setupTransferItems(t *testing.T, both bool, items func([]object) []object) *transferEnv {
	t.Helper()
	x := approvalAt(t, items, "4001")
	db, ctx := x.db.Client, viewer.NewSystemViewerContext(t.Context())
	id := db.User.Query().Where(user.Username(x.reader.login["username"].(string))).OnlyIDX(ctx)
	now := time.Now().UTC()
	day := time.Date(now.Year(), now.Month()-1, 16, 0, 0, 0, 0, time.UTC)
	a := &transferEnv{termEnv: &termEnv{x, day, "", id}}
	// 入职相关授权与调动分别颁发。
	a.history(t)
	priorRosterSample(t, x, day.AddDate(0, 0, -15))
	a.job = db.HcmPerEmployment.Query().OnlyX(ctx).EmploymentNo
	a.receivingOrg(t)
	a.rights(t, both)
	return a
}

// history 通过管理员真实撤销再授予覆盖上月的业务日，授权时刻保持当前。
func (a *transferEnv) history(t *testing.T) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	rows := a.db.Client.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemIDIn("per.entry", "per.upload", "per.approve")).AllX(ctx)
	if len(rows) != 3 {
		t.Fatal("缺少初始授权", len(rows))
	}
	// 逐一通过真实接口更新测试账号的时间范围。
	for _, row := range rows {
		revoke := directRequest(t, a.fixture, row.UserID, "REVOKE")
		revoke["recordId"], revoke["recordVersion"] = row.ID, row.Version
		directCommit(t, a.fixture, revoke)
		a.transferGrant(t, row.UserID, row.ItemID[4:], "a")
	}
}

// receivingOrg 接收店有独立岗位和版本，不修改原店任何事实。
func (a *transferEnv) receivingOrg(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	parent := db.OrgUnit.Query().Where(orgunit.Code("A")).OnlyIDX(ctx)
	db.OrgUnit.Create().SetID(4002).SetTenantID(1).SetParentID(parent).SetCode("S2").SetName("二店").SetType("DIVISION").SaveX(ctx)
	db.Position.Create().SetTenantID(1).SetOrgUnitID(4002).SetCode("post2").SetName("接收岗位").SetStatus("ON").ExecX(ctx)
	day, start := entryOriginDay(t, a.book.TimeZone)
	db.HcmOrgVersion.Create().SetTenantID(1).SetOrgID(4002).SetParentID(int64(parent)).SetKind("STORE").SetName("二店").SetCode("S2").SetStatus("ON").
		SetApprovalID("org-S2").SetEvidence("组织版本核准").SetActorID(1).SetValidFrom(day).SetEffectiveAt(start).SetAppliedAt(start).ExecX(ctx)
	db.HcmBookOrg.Create().SetTenantID(1).SetBookID(a.book.ID).SetOrgID(4002).SetPurpose("PRIMARY").SetBusiness("HR").SetValidFrom(start).SetEvidence("批准范围").ExecX(ctx)
}

// rights 调动授权与名册读取分别颁发。
func (a *transferEnv) rights(t *testing.T, both bool) {
	t.Helper()
	a.transferGrant(t, a.userID, "transfer", "a")
	a.transferGrant(t, a.userID, "roster", "a")
	if both {
		a.grant = a.transferGrant(t, a.userID, "transfer", "b")
	}
	for _, store := range []string{"a", "b"} {
		a.transferGrant(t, a.account, "transfer_approve", store)
	}
	q := a.crossRule15(t, "transfer", "b")
	a.call(t, transferPath+"publish", q, 200)
}

// source 核准调动来源只传引用到请求，岗位和份额取自独立批准件。
func (a *transferEnv) source(t *testing.T, to string, at time.Time) object {
	t.Helper()
	key, day := "move-"+rand.Text(), at.Format(time.DateOnly)
	spec := object{"bookId": fmt.Sprint(a.book.ID), "company": "co1", "employmentNo": a.job, "store": a.store, "axis": "TRANSFER",
		"effectiveOn": day, "service": "PER_TRANSFER", "authority": "LOCAL", "owner": "hr-office", "target": a.destination(to)}
	a.policy(t, "APPROVAL", "transfer-"+key, spec)
	a.policy(t, "APPROVAL", "occ2", object{"bookId": fmt.Sprint(a.book.ID), "company": to, "store": "4002", "sourceKey": key, "sourceVersion": "1",
		"segmentNo": "segment-02", "arrivalDate": day, "quota": "quota2", "unit": "unit2", "share": "share1", "amount": "1", "reserve": true})
	return object{"objectId": "a", "effectiveOn": day, "sourceKey": key, "sourceVersion": "1", "requestId": rand.Text()}
}

// destination 接收方必须单独批准实际岗位、责任和核算信息。
func (a *transferEnv) destination(to string) object {
	dest := object{"object": "b", "company": to, "store": "4002", "segmentNo": "segment-02", "occupancy": "occ2", "position": "post2", "quota": "quota2",
		"worksite": "S2", "relation": "full", "zone": a.book.TimeZone, "payGroup": "pay2", "operator": "shop-manager", "legal": to,
		"declarant": "tax2", "center": "store-2", "calendar": "cal1", "ratio": "1", "payor": to, "currency": "CNY"}
	if to != "co1" {
		// 调入新工作采用 0046 正式关系码，同雇主原关系继续使用旧样本。
		dest["relation"] = "FULL_TIME"
		dest["staffNo"], dest["status"] = "0008", "PROBATION"
	}
	return dest
}
