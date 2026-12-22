// 先预约门店调入，再开目标品牌的主核算账套，也不能造成未来重复主核算。
package server_test

import (
	"encoding/json"
	"entgo.io/ent/dialect/sql"
	"go-wind-admin/pkg/entgo/viewer"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestOrgHistoryBooks 逆序办理也要验证全段有效性。
func TestOrgHistoryBooks(t *testing.T) {
	x := orgScenario(t)
	id := x.open(t)
	x.move(t, id)
	store := approvedOrgBook("store", id)
	brand := approvedOrgBook("brand", 3)
	raw, err := json.Marshal([]object{store, brand})
	ensure(t, err)
	file := filepath.Join(t.TempDir(), "book.json")
	ensure(t, os.WriteFile(file, raw, 0600))
	t.Setenv("PLAT_BOOK_APPROVAL_FILE", file)
	x.call(t, "books", bookPayload(store, "SHOP"), 200)
	x.call(t, "books", bookPayload(brand, "SECOND"), 409)
	ctx := viewer.NewSystemViewerContext(t.Context())
	if x.db.Client.HcmBook.Query().CountX(ctx) != 2 {
		t.Fatal("冲突开账未回滚")
	}
}

// approvedOrgBook 所有链接从同一时点持续生效，覆盖下一当地日。
func approvedOrgBook(key string, id any) object {
	return object{"tenantId": 1, "operatorId": 1, "memberId": 1, "epoch": 1, "approvalId": key,
		"from": time.Now().UTC().Format(time.RFC3339), "until": time.Now().UTC().Add(time.Hour).Format(time.RFC3339),
		"orgId": id, "adminId": 1, "adminMemberId": 1, "adminEpoch": 1, "business": "HR", "purpose": "PRIMARY", "includeChildren": true, "evidence": "合成组织开账核准"}
}

// TestOrgHistorySync 模拟服务停机跨日，首次读取应落实已到期核准变更并保留回读能力。
func TestOrgHistorySync(t *testing.T) {
	x := orgScenario(t)
	id := x.open(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	now := time.Now().UTC()
	db := x.db.Client
	version := db.HcmOrgVersion.Query().Order(func(s *sql.Selector) { s.OrderBy(sql.Desc("id")) }).FirstX(ctx)
	if version.OrgID != int64(id.(float64)) {
		t.Fatal("测试未定位门店")
	}
	db.HcmOrgVersion.UpdateOneID(version.ID).SetName("今日店名").SetEffectiveAt(now.Add(-time.Minute)).ClearAppliedAt().ExecX(ctx)
	// 篡改为非核准时刻时必须拒绝投影，复原档案后再重试。
	x.call(t, "org-units?all=true", nil, 409)
	db.HcmOrgVersion.UpdateOneID(version.ID).SetEffectiveAt(version.EffectiveAt).ExecX(ctx)
	if memberEntry(t, x.fixture, "org-units", id)["name"] != "今日店名" {
		t.Fatal("首次回读没有应用已到期修订")
	}
	if db.HcmOrgVersion.GetX(ctx, version.ID).AppliedAt == nil {
		t.Fatal("未记录生效结果")
	}
}
