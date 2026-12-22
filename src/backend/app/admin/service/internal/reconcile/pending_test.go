// 已受理操作和结果未明的指令均独立冻结，数据未变也不得自动切换。
package reconcile

import (
	"crypto/rand"
	"strings"
	"testing"
)

// TestPendingBlocksSwitch 同一快照仍存在未决请求时禁止切换。不同模式或空快照不能用于回退。
func TestPendingBlocksSwitch(t *testing.T) {
	db, ctx := testDB(t)
	a, err := db.Account(ctx, "pending", rand.Text())
	check(t, err)
	// 使用命令表真实受理状态，不创建替代登记簿。
	cmd := db.Client.HcmCommand.Create().SetTenantID(int64(a.TenantID)).SetActorKey("review").SetRequestKey(rand.Text()).
		SetObjectKey("record").SetActionCode("submit").SetRequestDigest(strings.Repeat("a", 64)).SetTraceID(rand.Text()).
		SetOutcome("ACCEPTED").SetResultRef("pending").SaveX(ctx)
	frozen, err := Capture(ctx, db.Client)
	check(t, err)
	audit := Compare(frozen, frozen)
	if audit.CanSwitch() || !audit.CanRestore() || len(audit.Pending) != 1 || audit.Pending[0] != (Key{Table: "hcm_command", ID: cmd.ID}) {
		t.Fatal(audit)
	}
	// 空基线一律阻断，不能用空数据误判成功。
	if Compare(Snapshot{}, Snapshot{}).CanRestore() {
		t.Fatal("空快照误放行")
	}
}
