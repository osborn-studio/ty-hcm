// 专用 PostgreSQL 随机测试模式验证分钟额度和同范围活动批次。
package perstore_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// quotaTrial 本例只需要 Ent 数据表和活动范围索引，不运行升级。
func quotaTrial(t *testing.T) (context.Context, *ent.Tx) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	db, err := localdb.OpenTest(ctx, os.Getenv("PLAT_TEST_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	// 在本例随机模式内安装同版手写模型生成表。
	if err = db.Client.Schema.Create(ctx); err != nil {
		t.Fatal(err)
	}
	tx, err := db.Client.Tx(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return ctx, tx
}

// rollbackQuota 在测试上下文取消前回滚合成数据。
func rollbackQuota(t *testing.T, tx *ent.Tx) {
	t.Helper()
	if err := tx.Rollback(); err != nil {
		t.Error(err)
	}
}

// quotaBatches 同一自然人两个账号各五份文件，不依赖真实业务或凭据。
func quotaBatches(t *testing.T, ctx context.Context, tx *ent.Tx, at time.Time) {
	t.Helper()
	rows := []*ent.HcmPerBatchCreate{}
	// 生成构造器，最后只批量落库一次。
	for i := int64(1); i <= 10; i++ {
		owner := i%2 + 1
		rows = append(rows, tx.HcmPerBatch.Create().SetTenantID(1).SetBookID(2).SetOwnerID(owner).SetBindingID(owner).
			SetCommandID(i).SetKind("EXPORT").SetScopeDigest(strings.Repeat("a", 64)).SetCriteria([]byte("{}")).SetSnapshotVersion(1).
			SetDigest(strings.Repeat("b", 64)).SetState("COMPLETED").SetCreatedAt(at.Add(time.Duration(i-11)*time.Second)).SetExpiresAt(at.Add(time.Hour)))
	}
	if err := tx.HcmPerBatch.CreateBulk(rows...).Exec(ctx); err != nil {
		t.Fatal(err)
	}
}

// quotaBindings 分别建立两账号及一名其他人，可核对同范围互斥。
func quotaBindings(t *testing.T, ctx context.Context, tx *ent.Tx, at time.Time) {
	t.Helper()
	rows := []*ent.HcmPersonBindingCreate{}
	for i, person := range []string{"合成人甲", "合成人甲", "合成人乙"} {
		id := int64(i + 1)
		rows = append(rows, tx.HcmPersonBinding.Create().SetID(id).SetUserID(id).SetPersonKey(person).SetBoundAt(at.Add(-time.Hour)).SetEvidenceRef("合成"))
	}
	if err := tx.HcmPersonBinding.CreateBulk(rows...).Exec(ctx); err != nil {
		t.Fatal(err)
	}
}

// TestPER0064FileQuota 跨账号合计，每人每账套滚动十次，恰逢边界释放。
func TestPER0064FileQuota(t *testing.T) {
	ctx, tx := quotaTrial(t)
	defer rollbackQuota(t, tx)
	at := time.Unix(1800000000, 0)
	quotaBindings(t, ctx, tx, at)
	quotaBatches(t, ctx, tx, at)
	q := perstore.ExportQuota{Tenant: 1, Book: 2, Person: "合成人甲", Now: at}
	key := strings.Repeat("a", 64)
	if wait, err := q.File(ctx, tx, "EXPORT", key); err != nil || wait != 50*time.Second {
		t.Fatal("等待时间", wait, err)
	}
	checkQuotaBoundary(t, ctx, tx, q)
	checkBusyScope(t, ctx, tx, at)
}

// checkQuotaBoundary 换账和窗口边界分别核对。
func checkQuotaBoundary(t *testing.T, ctx context.Context, tx *ent.Tx, q perstore.ExportQuota) {
	t.Helper()
	key := strings.Repeat("a", 64)
	at := q.Now
	q.Book = 3
	if wait, err := q.File(ctx, tx, "EXPORT", key); err != nil || wait != 0 {
		t.Fatal("跨账串额", err)
	}
	q.Book, q.Now = 2, at.Add(50*time.Second)
	if wait, err := q.File(ctx, tx, "EXPORT", key); err != nil || wait != 0 {
		t.Fatal("未在边界释放", err)
	}
}

// checkBusyScope 另一人同范围不同类可办，同类冲突。
func checkBusyScope(t *testing.T, ctx context.Context, tx *ent.Tx, at time.Time) {
	t.Helper()
	key := strings.Repeat("a", 64)
	err := tx.HcmPerBatch.Create().SetTenantID(1).SetBookID(2).SetOwnerID(1).SetBindingID(1).
		SetCommandID(11).SetKind("EXPORT").SetScopeDigest(key).SetCriteria([]byte("{}")).SetSnapshotVersion(1).
		SetDigest(key).SetState("PROCESSING").SetCreatedAt(at).SetExpiresAt(at.Add(time.Hour)).Exec(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// 另一主体尚有额度。
	q := perstore.ExportQuota{Tenant: 1, Book: 2, Person: "合成人乙", Now: at}
	if _, e := q.File(ctx, tx, "EXPORT", key); !errors.Is(e, roles.ErrConflict) {
		t.Fatal("重复重任务", e)
	}
	if wait, e := q.File(ctx, tx, "PAYROLL", key); e != nil || wait != 0 {
		t.Fatal("种类或身份未隔离", e)
	}
}

// TestPER0064PreviewQuota 预览六十次后停到第一笔退出，换人或换账不串额。
func TestPER0064PreviewQuota(t *testing.T) {
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	at := time.Unix(1800000000, 0)
	q := perstore.ExportQuota{Tenant: 1, Book: 2, Person: "合成人甲", Now: at}
	for i := 0; i < 60; i++ {
		if wait, err := q.Preview(); err != nil || wait != 0 {
			t.Fatal(i, wait, err)
		}
	}
	// 窗口边界前保留精确余量。
	q.Now = at.Add(59900 * time.Millisecond)
	if wait, err := q.Preview(); err != nil || wait != 100*time.Millisecond {
		t.Fatal(wait, err)
	}
	checkPreviewBoundary(t, q, at)
}

// checkPreviewBoundary 新主体额度独立，原主体在一分钟整恢复。
func checkPreviewBoundary(t *testing.T, q perstore.ExportQuota, at time.Time) {
	t.Helper()
	q.Person = "合成人乙"
	if wait, err := q.Preview(); err != nil || wait != 0 {
		t.Fatal("换人", wait, err)
	}
	q.Person, q.Now = "合成人甲", at.Add(time.Minute)
	if wait, err := q.Preview(); err != nil || wait != 0 {
		t.Fatal("边界", wait, err)
	}
}
