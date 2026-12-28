package server_test

import (
	"crypto/rand"
	"testing"
	"time"
)

// TestPER0071ArrivalPhotoLifecycle 同一到岗原件链接只在待到岗有效，结束或改期在审均失效。
func TestPER0071ArrivalPhotoLifecycle(t *testing.T) {
	t.Run("改期审批中", arrivalPhotoPending63)
	t.Run("没办成", arrivalPhotoBlocked63)
	t.Run("已取消", arrivalPhotoCanceled63)
	t.Run("已入职", arrivalPhotoCompleted63)
}

// arrivalPhotoPending63 改期申请送审后，原到岗链接立即失效。
func arrivalPhotoPending63(t *testing.T) {
	e, f, arg := arrivalPhotoCase63(t)
	q := object{"caseId": e.caseID, "revisionId": e.revision, "day": e.x.firstDay, "requestId": rand.Text()}
	e.x.reader.call(t, datePath41+"preview", q, 200)
	q["reason"] = "双方确认调整到岗日"
	e.x.reader.call(t, datePath41+"submit", q, 200)
	f.call(t, verifyPath+"material/view", arg, 403)
}

// arrivalPhotoBlocked63 确认入职受阻后，旧链接不得再显示原件。
func arrivalPhotoBlocked63(t *testing.T) {
	e, f, arg := arrivalPhotoCase63(t)
	blocked := approvalConfirm(t, e.x.reader, entryAction(e.approved, "BLOCK"))
	if blocked["execution"] != "BLOCKED" {
		t.Fatal("未形成受阻结果")
	}
	f.call(t, verifyPath+"material/view", arg, 403)
}

// arrivalPhotoCanceled63 核实未到岗并取消入职后，旧链接不得再显示原件。
func arrivalPhotoCanceled63(t *testing.T) {
	e, f, arg := arrivalPhotoCase63(t)
	reasonVault0016(t, e.x.reader)
	q := cancel0017(e.approved, "NO_SHOW")
	q["reason"] = "本人及门店核实取消本次入职"
	approvalConfirm(t, e.x.reader, q)
	f.call(t, verifyPath+"material/view", arg, 403)
}

// arrivalPhotoCompleted63 到岗并完成入职后，原到岗权限不再适用。
func arrivalPhotoCompleted63(t *testing.T) {
	e, f, arg := arrivalPhotoCase63(t)
	e2eReschedule(t, &e)
	e2eReportAndInspect(t, &e)
	e2eDispatch(t, &e)
	f.call(t, verifyPath+"material/view", arg, 403)
}

// photoStoreCatalog63 只增加门店查看职责，不引入另一套组织和字段配置。
func photoStoreCatalog63(items []object) []object {
	fields := object{"name": []string{"read"}, "staffNo": []string{"read"}}
	profile := object{"fields": fields, "states": []string{"ACTIVE"}}
	row := object{"id": "per.storeView", "name": "看本店资料", "action": "storeView", "resource": "personnel", "profile": profile, "objects": items[0]["objects"]}
	return append(items, row)
}

// startArrivalPhoto63 配置门店查看和正式到岗执行所需的完整目录。
func startArrivalPhoto63(t *testing.T) e2eCase {
	t.Helper()
	x := startFormalWith0037(t, formalOptions0037{Extend: func(rows []object) []object { return dailyCatalog61(photoStoreCatalog63(e2eCatalog(rows))) }})
	x.manager0037(t)
	perDirect(t, x.fixture, x.account, "checkName")
	perDirect(t, x.fixture, float64(x.maker.User.UserID), "execute")
	e2eService(t, x)
	x.person.Name = "端到端新人"
	day, err := time.Parse(time.DateOnly, x.day)
	if err != nil {
		t.Fatal(err)
	}
	x.day = day.AddDate(0, 0, 1).Format(time.DateOnly)
	return e2eStartApplicant(t, x, e2eMode{mode: "SELF", future: true})
}

// arrivalPhotoCase63 门店负责人兼到岗确认人先实际读到本单证件原件。
func arrivalPhotoCase63(t *testing.T) (e2eCase, *fixture, object) {
	t.Helper()
	e := startArrivalPhoto63(t)
	e2eFillSelf(t, &e)
	e2eVerifyOriginals(t, &e)
	e2eNameReview(t, &e)
	f := e.x.approvalAgent(t, "storeView", "execute", "entry")
	e2eSubmitAndApprove(t, &e)
	arg := object{"caseId": e.caseID, "assetId": e.photos["ID_BOTH"].id, "edition": e.photos["ID_BOTH"].edition}
	f.call(t, verifyPath+"material/view", arg, 200)
	return e, f, arg
}
