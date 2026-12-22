// PostgreSQL 真实事务竞争下的恢复时刻与唯一生效范围。
package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"testing"
	"time"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/accounts"
	"go-wind-admin/app/admin/service/internal/adminrecovery"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// TestRecoveryBookLockExpiry 排队时尚有效、取得账套锁后已到期的批准不得写入。
func TestRecoveryBookLockExpiry(t *testing.T) {
	f := prepareRecovery(t)
	f.expire(true)
	tx, err := f.db.Client.Tx(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup.Finish(tx.Rollback)
	// 只阻塞最后的账套行锁，确保核验时刻不取事务开始时间。
	tx.HcmBook.Query().Where(hcmbook.ID(f.book.ID)).Modify(func(q *sql.Selector) { q.ForUpdate() }).OnlyX(f.ctx)
	done := f.delayedRecovery(t)
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	// 锁释放后必须明确拒绝，不能只返回唯一键冲突。
	if err := <-done; !errors.Is(err, adminrecovery.ErrInvalid) || f.db.Client.HcmCommand.Query().ExistX(f.ctx) {
		t.Fatal("等待账套锁时越过授权截止仍获准", err)
	}
}

// delayedRecovery 等待锁持有期间批准过期，持锁前命令不得完成。
func (f *recoveryCase) delayedRecovery(t *testing.T) <-chan error {
	t.Helper()
	in, err := recoveryInput()
	if err != nil {
		t.Fatal(err)
	}
	in.Until = time.Now().UTC().Add(400 * time.Millisecond).Truncate(time.Microsecond)
	done := make(chan error, 1)
	go func() { done <- adminrecovery.Recover(f.ctx, f.db.Client, in) }()
	// 无法取得账套锁时不可提前受理或拒绝。
	select {
	case err := <-done:
		t.Fatal("未等待账套锁", err)
	case <-time.After(time.Until(in.Until) + 50*time.Millisecond):
	}
	return done
}

// TestRecoverTwoCandidates 两名已核准人员各持独立账号锁，同一账套仅一名恢复成功。
func TestRecoverTwoCandidates(t *testing.T) {
	f := prepareRecovery(t)
	f.expire(false)
	first, err := recoveryInput()
	if err != nil {
		t.Fatal(err)
	}
	second := f.secondCandidate(t, first)
	done := make(chan error, 2)
	// 两次恢复请求不同，均能复用同一管理规则，无分配排斥约束可代替企业锁。
	go func() { done <- adminrecovery.Recover(f.ctx, f.db.Client, first) }()
	go func() { done <- adminrecovery.Recover(f.ctx, f.db.Client, second) }()
	a, b := <-done, <-done
	if (a == nil) == (b == nil) || !errors.Is(errors.Join(a, b), adminrecovery.ErrConflict) || f.db.Client.HcmCommand.Query().CountX(f.ctx) != 1 {
		t.Fatal("同账套多账号并发恢复结果不唯一", a, b)
	}
}

// secondCandidate 同一企业、同一账套，使用两个独立绑定和批准。
func (f *recoveryCase) secondCandidate(t *testing.T, first adminrecovery.Input) adminrecovery.Input {
	t.Helper()
	other := *f
	other.username, other.secret = rand.Text(), rand.Text()
	other.createCandidate(t)
	prev := f.db.Client.HcmPersonBinding.Query().OnlyX(f.ctx)
	// 本次目录同时包含两个拥有独立人员核准记录的候选人。
	key, ref := rand.Text(), rand.Text()
	f.db.Client.HcmPersonBinding.Create().SetUserID(int64(other.uid)).SetPersonKey(key).SetEvidenceRef(ref).SetBoundAt(time.Now()).SaveX(f.ctx)
	id, book := first.TenantID, fmt.Sprint(first.BookID)
	recoveryFile(t, "PLAT_VERIFIED_PEOPLE_FILE", []accounts.Person{
		{TenantID: id, BookID: book, Name: "管理人一", PersonKey: first.PersonKey, EvidenceRef: prev.EvidenceRef},
		{TenantID: id, BookID: book, Name: "管理人二", PersonKey: key, EvidenceRef: ref}})
	recoveryFile(t, "PLAT_SCOPE_CATALOG_FILE", []scopecatalog.Catalog{{TenantID: id, BookID: book, Version: "v2",
		Managers: []scopecatalog.Manager{{UserID: first.UserID, PersonKey: first.PersonKey}, {UserID: other.uid, PersonKey: key}}, Items: []scopecatalog.Item{}}})
	return adminrecovery.Input{TenantID: id, BookID: first.BookID, UserID: other.uid, PersonKey: key, Until: first.Until, Approval: rand.Text(), RequestID: rand.Text()}
}
