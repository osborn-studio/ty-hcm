// 用真实绑定和授权核对身份纠错对账号的影响。
package server_test

import (
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	// 读取合成账号的原始归属。
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/pkg/entgo/viewer"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// mergePair 在同一授权范围内准备两份已生效的独立来源。
func mergePair(t *testing.T) (*termEnv, object) {
	t.Helper()
	a := resolutionSetup(t)
	a.secondPersonnel(t)
	a.call(t, resolutionPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	return a, object{"from": "P0007", "to": "P0008", "proof": "double-checked"}
}

// registerPerson 在本次独立目录中提供平台所需的核验凭据。
func registerPerson(t *testing.T, person string) {
	t.Helper()
	const key = "PLAT_VERIFIED_PEOPLE_FILE"
	raw, err := os.ReadFile(os.Getenv(key))
	ensure(t, err)
	var rows []object
	ensure(t, json.Unmarshal(raw, &rows))
	rows = append(rows, object{"tenantId": 1, "bookId": "1", "personKey": person, "name": "合成原人员", "evidenceRef": "test-old"})
	// 核准清单只在当前测试目录使用。
	raw, err = json.Marshal(rows)
	ensure(t, err)
	path := filepath.Join(t.TempDir(), "people.json")
	ensure(t, os.WriteFile(path, raw, 0600))
	t.Setenv(key, path)
}

// bindOrigin 通过管理端登记待核人员的原账号，授予可验证的独立读取权限。
func (a *termEnv) bindOrigin(t *testing.T) (*fixture, int64) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	p := db.HcmPerPerson.Query().Where(hcmperperson.PersonNo("P0007")).OnlyX(ctx)
	registerPerson(t, p.PersonKey)
	in := editorInput(t, a.fixture)
	data := in["directory"].(object)["data"].(object)
	data["username"], in["personKey"] = "old_resolution_member", p.PersonKey
	a.call(t, editorPath+"/preview", in, 200)
	id := a.call(t, editorPath+"/apply", in, 200)["id"]
	// 记录旧账号已成功进入。
	perDirect(t, a.fixture, id, "roster")
	client := perLoginHTTP(t, a.fixture, object{"username": data["username"], "password": data["password"], "grant_type": "password"})
	client.call(t, perCapabilitiesPath, nil, 200)
	return client, db.HcmPersonBinding.Query().Where(hcmpersonbinding.PersonKey(p.PersonKey)).OnlyX(ctx).UserID
}

// TestPERResolutionAccount 解绑只保留历史依据，旧会话失效且不移交直授权限。
func TestPERResolutionAccount(t *testing.T) {
	a, pair := mergePair(t)
	client, id := a.bindOrigin(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	epoch := db.HcmAccountEpoch.GetX(ctx, id).Version
	got := a.resolveApply(t, a.resolutionSource(t, "MERGE", pair))
	if sizeOf(got["resolutionItems"]) < 6 || db.HcmAccountEpoch.GetX(ctx, id).Version != epoch+1 {
		t.Fatal("未核准账号影响或失效代次错误")
	}
	client.call(t, perCapabilitiesPath, nil, 401)
	// 保留历史，不得将原账号自动转给保留人。
	if db.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(id)).OnlyX(ctx).EndedAt == nil ||
		db.HcmDirectGrant.Query().Where(hcmdirectgrant.UserID(id), hcmdirectgrant.RevokedAtIsNil()).CountX(ctx) != 0 {
		t.Fatal("未清退绑定和资格")
	}
}

// TestPERResolutionDrift 审批后新增的绑定必须重新核准，执行不得擅自扩大清退范围。
func TestPERResolutionDrift(t *testing.T) {
	a, pair := mergePair(t)
	out := a.resolveApproval(t, a.resolutionSource(t, "MERGE", pair))
	client, id := a.bindOrigin(t)
	result := approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if result["execution"] == "APPLIED" || db.HcmPerResolution.Query().CountX(ctx) != 0 || db.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(id)).OnlyX(ctx).EndedAt != nil {
		t.Fatal("扩大批准范围")
	}
	client.call(t, perCapabilitiesPath, nil, 200)
}

// TestPERResolutionValidate 合并、拆分与工号更正均要使用无歧义的来源。
func TestPERResolutionValidate(t *testing.T) {
	a, pair := mergePair(t)
	for _, row := range []object{{"from": "P0007", "to": "P0007", "proof": "double"}, {"from": "P0007", "to": "P0008", "proof": "double", "sealed": []string{"pay", "pay"}}, {"from": "P0007", "to": "P0008", "proof": "double", "fromKey": "fake"}} {
		a.reader.call(t, resolutionPath+"create", a.resolutionSource(t, "MERGE", row), 409)
	}
	pair["prior"] = "1"
	a.reader.call(t, resolutionPath+"create", a.resolutionSource(t, "SPLIT", pair), 409)
	// 已有不同归属的工号不可占用。
	change := resolutionNumber()
	change["newStaff"] = "0008"
	a.reader.call(t, resolutionPath+"create", a.resolutionSource(t, "NUMBER", change), 409)
}

// TestPERResolutionNumberLookup 旧工号仍回查核准后的当前号码。
func TestPERResolutionNumberLookup(t *testing.T) {
	a := resolutionSetup(t)
	client, id := a.bindOrigin(t)
	a.call(t, resolutionPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	a.resolveApply(t, a.resolutionSource(t, "NUMBER", resolutionNumber()))
	row := oneRoster(t, rosterQuery(t, a.reader, object{"day": a.day.Format(time.DateOnly), "staffNo": "0007"}))
	if row["staffNo"] != "A190" || fmt.Sprint(id) == "0" {
		t.Fatal("旧号未回查")
	}
	client.call(t, perCapabilitiesPath, nil, 200)
}
