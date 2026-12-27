// 在专用 PostgreSQL 模式验证真实密文、期限和查阅提交。
package data

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"go-wind-admin/app/admin/service/internal/roles"
	"os"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/pkg/entgo/viewer"
)

// db19 每例只使用自动回收的隔离模式。
func db19(t *testing.T) (*ent.Client, context.Context) {
	t.Helper()
	dsn := os.Getenv("PLAT_TEST_DSN")
	if dsn == "" {
		t.Skip("需专用本机测试库")
	}
	// 在系统测试身份下初始化临时模式。
	ctx := viewer.NewSystemViewerContext(t.Context())
	db, err := localdb.OpenTest(ctx, dsn)
	if err != nil {
		t.Fatal("打开隔离模式失败")
	}
	t.Cleanup(db.Close)
	if err = db.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	// 资料请求与平台企业共用同一锁行。
	db.Client.HcmTenantGuard.Create().SetID(1).ExecX(ctx)
	db.Client.HcmBook.Create().SetID(2).SetTenantID(1).SetCode("TEST").SetName("合成").SetTimeZone("UTC").ExecX(ctx)
	seedJobs19(t, ctx, db.Client)
	return db.Client, ctx
}

// repo19 模拟上游在当前事务重核授权后的安全摘要。
func repo19(t *testing.T, db *ent.Client, keys []SecretKey) SecretRepo {
	ring, err := NewSecretKeys(keys)
	if err != nil {
		t.Fatal(err)
	}
	return SecretRepo{Jobs: jobs19(), Session: roles.Actor{TenantID: 1, BookID: 2, UserID: 7, MembershipID: 3}, DB: db, Keys: ring, Uses: UseGuard{Clock: clock56(PurgeKeep), Scopes: scope56}, Authorize: func(context.Context, *ent.Tx, SecretRead) (string, error) {
		return strings.Repeat("b", 64), nil
	}}
}

// use19 每份用途都有明确账套、归属和时钟。
func use19() SecretUse {
	due := time.Now().UTC().Add(time.Hour)
	return SecretUse{Tenant: 1, Book: 2, Command: 3, Case: 4, Company: "synthetic", Subject: "subject", Scope: "case/4/card", Due: &due}
}

// write19 用真实事务持久化受控字段并返回仅含引用的读取条件。
func write19(t *testing.T, ctx context.Context, r SecretRepo, value []byte) SecretRead {
	tx, err := r.DB.Tx(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := r.Write(ctx, tx, SecretWrite{Use: use19(), Item: "ID", Kind: "PASSPORT", Plain: value})
	if err != nil || tx.Commit() != nil {
		t.Fatal("写入未提交", err)
	}
	return SecretRead{Ref: ref, Book: 2, Scope: use19().Scope, User: 7, Binding: 9, Purpose: "DETAIL"}
}

// TestPER0019View 密文入库，快照不含原文，只有已提交的查阅才可返回。
func TestPER0019View(t *testing.T) {
	db, ctx := db19(t)
	r := repo19(t, db, keys19("ID"))
	raw := []byte("synthetic-sensitive-value")
	q := write19(t, ctx, r, raw)
	row := db.HcmPerSecret.GetX(ctx, q.Ref.ID)
	snap, err := json.Marshal(q.Ref)
	if err != nil || row.Cipher == nil || row.Marker == nil || bytes.Contains(*row.Cipher, raw) || bytes.Contains(snap, raw) {
		t.Fatal("密封或快照错误")
	}
	got, err := r.Read(ctx, q)
	view := db.HcmPerViewLog.Query().OnlyX(ctx)
	// 先有凭据才可返回。
	if err != nil || !bytes.Equal(raw, got) || view.SecretID != row.ID || view.Phase != "GRANTED" || view.UserID != q.User {
		t.Fatal("查阅记录错误")
	}
	rejectViews19(t, ctx, r, q)
	rejectLogFailure19(t, ctx, r, q)
}

// denied19 任何拒绝都必须没有正文。
func denied19(t *testing.T, ctx context.Context, r SecretRepo, q SecretRead) {
	t.Helper()
	if got, err := r.Read(ctx, q); err == nil || got != nil {
		t.Fatal("拒绝仍返回正文")
	}
}

// rejectViews19 修改账套、事项、对象版本、用途或撤销授权。
func rejectViews19(t *testing.T, ctx context.Context, r SecretRepo, q SecretRead) {
	invalid := []SecretRead{q, q, q, q, q}
	invalid[0].Book++
	invalid[1].Scope += "x"
	invalid[2].Ref.Version++
	invalid[3].Ref.Item = "CARD"
	invalid[4].Purpose = "APPROVAL"
	// 对错配逐一验证，不复用上次凭据。
	for _, bad := range invalid {
		denied19(t, ctx, r, bad)
	}
	r.Authorize = nil
	denied19(t, ctx, r, q)
	if r.DB.HcmPerViewLog.Query().CountX(ctx) != 1 {
		t.Fatal("拒绝生成了查阅许可")
	}
}

// rejectLogFailure19 通过真实事务提交钩子失败，验证未提交不能交付。
func rejectLogFailure19(t *testing.T, ctx context.Context, r SecretRepo, q SecretRead) {
	r.Authorize = func(_ context.Context, tx *ent.Tx, _ SecretRead) (string, error) {
		tx.OnCommit(func(ent.Committer) ent.Committer {
			return ent.CommitFunc(func(context.Context, *ent.Tx) error { return errors.New("synthetic") })
		})
		return strings.Repeat("b", 64), nil
	}
	denied19(t, ctx, r, q)
	if r.DB.HcmPerViewLog.Query().CountX(ctx) != 1 {
		t.Fatal("失败留痕没有回滚")
	}
}

// TestPER0019Expiry 到达绝对期限和清除失败封闭期间均拒读。
func TestPER0019Expiry(t *testing.T) {
	db, ctx := db19(t)
	r := repo19(t, db, keys19("ID"))
	q := write19(t, ctx, r, []byte("synthetic"))
	u := db.HcmPerRetention.Query().OnlyX(ctx)
	u.Update().SetDueAt(time.Now().UTC()).SaveX(ctx)
	denied19(t, ctx, r, q)
	// 另件即使期限未到，封闭后也不能读取。
	sealed := write19(t, ctx, r, []byte("synthetic-two"))
	db.HcmPerSecret.UpdateOneID(sealed.Ref.ID).SetEraseState("SEALED").SaveX(ctx)
	denied19(t, ctx, r, sealed)
	if db.HcmPerViewLog.Query().CountX(ctx) != 0 {
		t.Fatal("不可读材料被授准")
	}
}

// TestPER0019Rotation 真实旧行、错误行版本、未核备份逐一阻止退钥。
func TestPER0019Rotation(t *testing.T) {
	db, ctx := db19(t)
	rows := keys19("ID")
	prev := repo19(t, db, rows)
	raw := []byte("synthetic-rotate")
	q := write19(t, ctx, prev, raw)
	old := db.HcmPerSecret.GetX(ctx, q.Ref.ID)
	r := repo19(t, db, append(rows, key19(rows[0].Keys.MatchKey, "ID", 2)))
	// 即使备份已核，库内存量也必须全部处理。
	done := func(context.Context, KeyEdition) error { return nil }
	if r.Retire(ctx, "ID", 1, done) == nil {
		t.Fatal("存量未重封即退钥")
	}
	q.Ref = rotate19(t, ctx, r, q.Ref)
	verifyRetired19(t, ctx, r, q)
	verifyRekey19(t, ctx, r, old)
}

// rotate19 核对换版后旧请求被拒。
func rotate19(t *testing.T, ctx context.Context, r SecretRepo, ref SecretRef) SecretRef {
	next, err := r.Reseal(ctx, ref, 1)
	if err != nil || next.Version != ref.Version+1 {
		t.Fatal("重封失败", err)
	}
	// 重放旧清单不允许第二次落库。
	if _, err = r.Reseal(ctx, ref, 1); err == nil {
		t.Fatal("过期版本被重写")
	}
	return next
}

// verifyRetired19 可恢复备份的核对来源必须由调用方提供且成功。
func verifyRetired19(t *testing.T, ctx context.Context, r SecretRepo, q SecretRead) {
	failed := func(context.Context, KeyEdition) error { return errors.New("unverified") }
	if r.Retire(ctx, "ID", 1, nil) == nil || r.Retire(ctx, "ID", 1, failed) == nil {
		t.Fatal("备份未核即退钥")
	}
	// 备份核对必须针对本次登记版本。
	check := func(_ context.Context, k KeyEdition) error {
		if k.Tenant != 1 || k.Version != 1 || k.Item != "ID" {
			t.Fatal("核对范围错误")
		}
		return nil
	}
	if r.Retire(ctx, "ID", 1, check) != nil || r.Retire(ctx, "ID", 2, check) == nil {
		t.Fatal("退钥状态错误")
	}
	got, err := r.Read(ctx, q)
	if err != nil || string(got) != "synthetic-rotate" {
		t.Fatal("新版不可用")
	}
}

// verifyRekey19 核实落库标记、旧版不可读及新密文。
func verifyRekey19(t *testing.T, ctx context.Context, r SecretRepo, old *ent.HcmPerSecret) {
	row := r.DB.HcmPerSecret.GetX(ctx, old.ID)
	if row.KeyVersion != 2 || *row.Marker != *old.Marker || bytes.Equal(*row.Cipher, *old.Cipher) {
		t.Fatal("标记或密文不符")
	}
	if got, err := r.Keys.verify(old); err == nil || got != nil {
		t.Fatal("退役后旧版仍可解密")
	}
}
