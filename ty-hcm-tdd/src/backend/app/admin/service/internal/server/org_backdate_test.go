// 新增账套的主核算映射可按核准时刻回溯，但不能把今天的原树用于旧月份。
package server_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmbookorg"
	"go-wind-admin/pkg/entgo/viewer"
)

// backdateBook 核准材料与提交请求使用同一精确时刻。
func (x *orgFixture) backdateBook(t *testing.T, row object, from time.Time, status int) {
	t.Helper()
	row["from"] = from.UTC().Format(time.RFC3339Nano)
	raw, err := json.Marshal([]object{row})
	ensure(t, err)
	// 本测试的受控核准源与其他企业隔离。
	file := filepath.Join(t.TempDir(), "dated.json")
	ensure(t, os.WriteFile(file, raw, 0600))
	t.Setenv("PLAT_BOOK_APPROVAL_FILE", file)
	x.call(t, "books", bookPayload(row, row["approvalId"].(string)), status)
}

// todayStart 测试使用实际企业所在地的日界，避免 UTC 零点偏移。
func (x *orgFixture) todayStart(t *testing.T) time.Time {
	t.Helper()
	zone, err := time.LoadLocation("Asia/Shanghai")
	ensure(t, err)
	start, err := time.ParseInLocation(time.DateOnly, x.today, zone)
	ensure(t, err)
	return start
}

// TestOrgBackdateNoEvidence 门店今天启用，早一秒也无核准依据。整单回滚后可在边界正常开账。
func TestOrgBackdateNoEvidence(t *testing.T) {
	x := orgScenario(t)
	id := x.open(t)
	start := x.todayStart(t)
	x.backdateBook(t, approvedOrgBook("EARLY", id), start.Add(-time.Second), 409)
	// 失败不得留下首管、账套或映射。
	ctx, db := viewer.NewSystemViewerContext(t.Context()), x.db.Client
	if db.HcmBook.Query().CountX(ctx) != 1 || db.HcmBookOrg.Query().CountX(ctx) != 1 || db.HcmAssignment.Query().CountX(ctx) != 1 {
		t.Fatal("缺少核准依据时仍写入开账数据")
	}
	x.backdateBook(t, approvedOrgBook("EXACT", id), start, 200)
}

// previousStore 为合成原始数据补一段已核准旧归属。昨天在品牌乙，今天才转入品牌甲。
func (x *orgFixture) previousStore(t *testing.T) (any, time.Time) {
	t.Helper()
	id := x.open(t)
	start := x.todayStart(t)
	day, err := time.Parse(time.DateOnly, x.today)
	ensure(t, err)
	old := start.AddDate(0, 0, -1)
	ctx := viewer.NewSystemViewerContext(t.Context())
	// 测试搭建历史输入，实际开账统一通过 HTTP 受理。
	x.db.Client.HcmOrgVersion.Create().SetTenantID(1).SetOrgID(int64(id.(float64))).SetParentID(3).
		SetActorID(1).SetKind("STORE").SetBrand("b").SetCode("A01").SetName("测试门店").SetStatus("ON").
		SetValidFrom(day.AddDate(0, 0, -1)).SetValidUntil(day).SetEffectiveAt(old).SetAppliedAt(old).
		SetApprovalID("former-store").SetEvidence("合成历史归属").ExecX(ctx)
	return id, start
}

// TestOrgBackdateMoved 今天不同支的品牌与门店，昨天同属一个主核算范围。
func TestOrgBackdateMoved(t *testing.T) {
	x := orgScenario(t)
	id, start := x.previousStore(t)
	x.backdateBook(t, approvedOrgBook("PREVIOUS", 3), start.Add(-time.Hour), 200)
	x.backdateBook(t, approvedOrgBook("OVERLAP", id), start.Add(-time.Second), 409)
	// 刚好在转出后生效可通过，昨日重叠的尝试不占用管理版本。
	x.backdateBook(t, approvedOrgBook("AFTER", id), start, 200)
	ctx := viewer.NewSystemViewerContext(t.Context())
	if x.db.Client.HcmBook.Query().CountX(ctx) != 3 {
		t.Fatal("跨品牌重复核算写入了账套")
	}
}

// TestOrgBackdateEnded 今天的上级昨天未包含此店，已结束的映射不能被今天的树扩张。
func TestOrgBackdateEnded(t *testing.T) {
	x := orgScenario(t)
	id, start := x.previousStore(t)
	x.backdateBook(t, approvedOrgBook("ENDED", 2), start.Add(-time.Hour), 200)
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := x.db.Client
	old := db.HcmBookOrg.Query().Where(hcmbookorg.ApprovalID("ENDED")).OnlyX(ctx)
	db.HcmBookOrg.UpdateOne(old).SetValidUntil(start).ExecX(ctx)
	// 核准起点在昨天仍然合法，原始时刻不能被偷偷截成今日。
	from := start.Add(-time.Minute)
	x.backdateBook(t, approvedOrgBook("ALLOWED", id), from, 200)
	row := db.HcmBookOrg.Query().Where(hcmbookorg.ApprovalID("ALLOWED")).OnlyX(ctx)
	if !row.ValidFrom.Equal(from) {
		t.Fatal("合法回溯起点被替换")
	}
}
