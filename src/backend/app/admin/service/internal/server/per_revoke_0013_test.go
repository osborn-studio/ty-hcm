// 菜单与指定同一套资格，重试、回退均以主库记录为准。
package server_test

import (
	"crypto/rand"
	"net/http"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmperstewardship"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/pkg/entgo/viewer"
)

// hasFields13 新版路由与其他工作台并存，不凭角色名称判断。
func hasFields13(t *testing.T, f *fixture) bool {
	t.Helper()
	for _, row := range entryRoot(t, f, "1")["children"].([]any) {
		if row.(object)["name"] == "PersonnelFieldSettings" {
			return true
		}
	}
	return false
}

// TestPER0013Revoke 有权撤销保留另两位，撤销后旧页面及本人菜单即失效。
func TestPER0013Revoke(t *testing.T) {
	l := newFieldLab13(t)
	if hasFields13(t, l.reader) || hasFields13(t, l.fixture) {
		t.Fatal("管理员或未指定人有菜单")
	}
	saved := l.appoint13(t)
	if !hasFields13(t, l.reader) || hasFields13(t, l.fixture) {
		t.Fatal("未按当前任期控制菜单")
	}
	// 先保留撤权前的真实页面版本，随后验证原页面和菜单同时失效。
	l.initMatrix13(t)
	old := form13(t, l.reader, 4001)
	preview13(t, l.reader, old)
	l.changeStewards13(t, saved)
	if hasFields13(t, l.reader) {
		t.Fatal("撤销后仍有菜单")
	}
	l.reader.call(t, fieldsPath13+"save", old, 403)
	l.checker.call(t, fieldsPath13+"read", object{"companyKey": "A"}, 200)
	l.checker.call(t, draftPath+"create", draftCreate(), 403)
}

// changeStewards13 新增第三人后再撤销第一名，旧任期仍可追溯。
func (l *fieldLab13) changeStewards13(t *testing.T, saved object) {
	t.Helper()
	q := object{"companyKey": "A", "reason": "补充一人", "updateMask": "memberIds", "memberIds": append(l.ids, l.third), "requestKey": rand.Text(), "expectedVersion": saved["version"]}
	path := fieldsPath13 + "stewards/set"
	added := l.call(t, path, q, 200)
	q["reason"], q["memberIds"], q["requestKey"] = "取消一人", []uint32{l.ids[1], l.third}, rand.Text()
	l.call(t, path, q, 409)
	q["expectedVersion"] = added["version"]
	l.call(t, path, q, 200)
	ctx := viewer.NewSystemViewerContext(t.Context())
	if l.db.Client.HcmPerStewardship.Query().Where(hcmperstewardship.EndedAtNotNil(), hcmperstewardship.EndCommandIDNotNil()).CountX(ctx) != 1 {
		t.Fatal("撤销缺原任期或审计号")
	}
}

// TestPER0013Rollback 模拟密封设施不可用，原命令、记录和通知必须同退。
func TestPER0013Rollback(t *testing.T) {
	l := newFieldLab13(t)
	l.appoint13(t)
	q := form13(t, l.reader, 0)
	preview13(t, l.reader, q)
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := l.db.Client
	before := db.HcmCommand.Query().CountX(ctx)
	next := l.plain
	// 只替换本次密封依赖，保留原会话和已核准的修改请求。
	l.reader.http = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(directory.WithFieldVault(r.Context(), nil)))
	})
	l.reader.call(t, fieldsPath13+"save", q, 503)
	if db.HcmPerFieldPolicy.Query().ExistX(ctx) || db.HcmCommand.Query().CountX(ctx) != before || db.HcmPerSecret.Query().CountX(ctx) != 1 {
		t.Fatal("未整体回滚")
	}
}
