// 范围读取和受控事项各自复核授权，不以行数代替实际准入判定。
package scopeproof_test

import (
	"testing"
	"time"

	"encoding/json"
	"go-wind-admin/app/admin/service/internal/accesscase"
	"go-wind-admin/app/admin/service/internal/allocation"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeproof"
	"google.golang.org/protobuf/encoding/protojson"
)

// TestORG01PersonalCase 15:59:59、16、18、20 时对照真实业务访问策略。
func TestORG01PersonalCase(t *testing.T) {
	for _, extra := range []bool{false, true} {
		db, key := scopeproof.ORG01Window(t, extra)
		// 日期与偏移均独立给定。
		for _, point := range []struct {
			clock string // 上海时刻。
			allow bool   // 应当准入。
		}{{"15:59:59", true}, {"16:00:00", extra}, {"18:00:00", extra}, {"20:00:00", false}} {
			at, err := time.Parse(time.RFC3339, "2026-02-02T"+point.clock+"+08:00")
			if err != nil {
				t.Fatal(err)
			}
			key.At = at.UTC()
			checkAccess(t, db, key, point.allow)
		}
	}
}

// checkAccess 逐次重读目录、实际条件与明确拒绝。
func checkAccess(t *testing.T, db *ent.Client, key scopeproof.Key, want bool) {
	cat, err := scopecatalog.Load(key.TenantID, key.BookID)
	if err != nil {
		t.Fatal(err)
	}
	proof, err := scopeproof.Inspect(t.Context(), db, key, cat)
	if err != nil {
		t.Fatal(err)
	}
	// 通过真实策略核对完整业务条件。
	c := accesscase.Case{TenantID: key.TenantID, BookID: key.BookID, ID: "view", Title: "门店查看", ItemID: "see", ObjectID: "east", Day: "2026-02-02"}
	in := accesscase.Input{Catalog: cat, Rows: proof.Rows, Denied: proof.Denied(cat, c.ItemID, c.ObjectID), Person: "p1", MemberID: int64(key.MembershipID), At: key.At}
	if result := c.Decide(in); result.Allowed != want {
		t.Fatalf("时刻 %v 访问结果有误，期望 %v，原因 %s", key.At, want, result.Reason)
	}
}

// TestORG01PersonalEncoding 大编号不能先经过浮点转换。
func TestORG01PersonalEncoding(t *testing.T) {
	snap := scopeproof.Personal{BookID: 9007199254740993, Zone: "Asia/Shanghai", At: time.Unix(1, 123456789)}
	raw, err := protojson.Marshal(new(allocation.Store).Mine(snap))
	if err != nil {
		t.Fatal(err)
	}
	// 用普通 JSON 解码器核对线上的实际字段类型和精度。
	var body map[string]map[string]string
	if err = json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	if body["context"]["bookId"] != "9007199254740993" || body["context"]["evaluatedAt"] != "1970-01-01T00:00:01.123456789Z" {
		t.Fatal("大整数或时间精度丢失")
	}
}
