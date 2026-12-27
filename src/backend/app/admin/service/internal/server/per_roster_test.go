// 真实两方登录、人工入职、服务重启及按日名册回查。
package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"net/http"
	"testing"
	"time"
	// 仅在测试服务回环读取。
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/pkg/entgo/viewer"
	"net/http/httptest"
)

const rosterPath = "enterprise-personnel/roster/"

// rosterFixture 独立名册资格只授予当前合成账号和已核准门店。
func rosterFixture(t *testing.T) *approvalEnv {
	t.Helper()
	a := approvalAt(t, rosterItems, "4001")
	material62(t, a)
	ctx := viewer.NewSystemViewerContext(t.Context())
	id := a.db.Client.User.Query().Where(user.Username(a.reader.login["username"].(string))).OnlyIDX(ctx)
	perDirect(t, a.fixture, id, "roster")
	perDirect(t, a.fixture, id, "note")
	return a
}

// rosterItems 允许对当前门店的核准字段使用原值，姓名无原文权。
func rosterItems(items []object) []object {
	stores := items[0]["objects"].([]object)
	stores[0]["key"] = "4001"
	for _, item := range items {
		if item["id"] != "per.roster" {
			continue
		}
		fields := item["profile"].(object)["fields"].(object)
		for _, key := range []string{"personNo", "company", "employmentNo", "segmentNo", "position", "payGroup", "store", "status", "note", "origin", "relation", "period", "department"} {
			fields[key] = []string{"read"}
		}
	}
	// 可写备注与可读名册分别审批。
	note := object{"fields": object{"note": []string{"write"}}, "states": []string{"STATELESS"}}
	return append(approvalItems(items), object{"id": "per.note", "resource": "personnel", "action": "note", "name": "员工备注", "objects": stores, "profile": note})
}

// rosterQuery 使用回环连接，身份与账户均来自真实登录。
func rosterQuery(t *testing.T, f *fixture, q object) object {
	t.Helper()
	srv := httptest.NewServer(f.http)
	defer srv.Close()
	code, out := personnelPost(srv, f.token, rosterPath+"list", q)
	if code != 200 {
		t.Fatal("名册请求失败", code, out["reason"])
	}
	return out
}

// TestPERRosterDaily 仅实际生效后可回查，角色未获权不能借用审批范围。
func TestPERRosterDaily(t *testing.T) {
	a := rosterFixture(t)
	spec := onboardFixture(t, a)
	out := executionReady(t, a)
	authorizeOnboard(t, a, spec)
	q := object{"day": spec["arrivalDate"]}
	denyRoster(t, a.checker, q)
	if sizeOf(rosterQuery(t, a.reader, q)["items"]) != 0 {
		t.Fatal("批准未生效即进入名册")
	}
	approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	verifyOnboard(t, a)
	// 重建服务与会话，用业务日读取。
	restartPersonnel(t, a.reader)
	checkDaily(t, a, rosterQuery(t, a.reader, q))
	day, err := time.Parse(time.DateOnly, spec["arrivalDate"].(string))
	ensure(t, err)
	if sizeOf(rosterQuery(t, a.reader, object{"day": day.AddDate(0, 0, -1).Format(time.DateOnly)})["items"]) != 0 {
		t.Fatal("入职前已有在职结果")
	}
}

// checkDaily 掩码、永久号和实际主职互相对应。
func checkDaily(t *testing.T, a *approvalEnv, out object) {
	t.Helper()
	if sizeOf(out["items"]) != 1 || fmt.Sprint(out["people"], out["employments"], out["segments"]) != "1 1 1" || out["snapshot"] == nil {
		t.Fatal("名册统计或快照不完整")
	}
	row := out["items"].([]any)[0].(object)
	if row["name"] != nil || row["personNo"] != "P0007" || row["staffNo"] != "0007" || row["status"] != "PROBATION" || row["store"] != "4001" {
		t.Fatal("名册字段或姓名权限不正确")
	}
	// 原单、任务和可见段应一一对应。
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := a.db.Client
	if row["segmentNo"] != db.HcmPerSegment.Query().OnlyX(ctx).SegmentNo || db.HcmTask.Query().OnlyX(ctx).State == "OPEN" || row["caseId"] != fmt.Sprint(db.HcmCase.Query().OnlyIDX(ctx)) {
		t.Fatal("原单、主职或任务不对应")
	}
}

// denyRoster 以实际状态区分接口缺失和权限拒绝。
func denyRoster(t *testing.T, f *fixture, q object) {
	t.Helper()
	srv := httptest.NewServer(f.http)
	defer srv.Close()
	raw, err := json.Marshal(q)
	ensure(t, err)
	req, err := http.NewRequestWithContext(t.Context(), "POST", srv.URL+"/admin/v1/"+rosterPath+"list", bytes.NewReader(raw))
	ensure(t, err)
	req.Header.Set("Authorization", "Bearer "+f.token)
	req.Header.Set("Content-Type", "application/json")
	// 仅验证返回码，不输出原始请求。
	resp, err := srv.Client().Do(req)
	ensure(t, err)
	defer cleanup.Finish(resp.Body.Close)
	if resp.StatusCode != 403 {
		t.Fatal("审批资格不能读取名册，预期403，实际", resp.StatusCode)
	}
}
