// 只以测试替身模拟 0034 同一事务，按登记锁定、核权并按人独立提交。
package service

import (
	"context"
	"errors"
	"sync"

	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// fakeHires 多份预检共享已提交原件，模拟同一企业锁，不在业务服务中维护进程内锁。
type fakeHires struct {
	mu              sync.Mutex          // 测试替身的临界区
	entries         map[string]HireLock // 已提交的原登记回执
	opens, issues   int                 // 真正提交的开户和发单次数
	tweak           func(*HireLock)     // 锁内核验变动
	denied          int                 // 仅指定行失权
	lose, fail, bad bool                // 提交失联、开户失败、伪造用途
}

// Recheck 按选组批量核对权限，隐藏的组不得发单。
func (f *fakeHires) Recheck(_ directory.ImportPreflight, groups []perstore.ImportGroup) (map[int]bool, error) {
	ok := map[int]bool{}
	for _, g := range groups {
		for _, l := range g.Lines {
			ok[l.Row] = l.Row != f.denied
		}
	}
	return ok, nil
}

// WithRegistration 按企业加登记号定位，只有整笔成功才对下次查询可见。
func (f *fakeHires) WithRegistration(_ context.Context, k HireKey, run func(HireIssuer) error) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	tx := &fakeHireTx{db: f, key: k}
	if e := run(tx); e != nil {
		return e
	}
	return f.commit(tx)
}

// commit 模拟同事务发布，只有完整回执才计入办理次数。
func (f *fakeHires) commit(tx *fakeHireTx) error {
	k := tx.key
	if tx.saved == nil {
		return nil
	}
	if f.entries == nil {
		f.entries = map[string]HireLock{}
	}
	f.entries[k.Group.Key] = *tx.saved
	f.issues++
	if k.Match.Login == "" {
		f.opens++
	}
	// 服务端已提交，调用者没有收到响应。
	if f.lose {
		f.lose = false
		return context.DeadlineExceeded
	}
	return nil
}

// fakeHireTx 不返回账号、初始密码或激活凭证。
type fakeHireTx struct {
	db    *fakeHires // 共享已提交原件
	key   HireKey    // 本次受理键
	saved *HireLock  // 提交前暂存
}

// Current 没有历史时也必须提供已查明未收的完整证明。
func (t *fakeHireTx) Current(context.Context) (HireLock, error) {
	k := t.key
	l, ok := t.db.entries[k.Group.Key]
	if !ok {
		route := k.Group.Lines[0]
		ref := perstore.ImportRef{Tenant: k.Group.Tenant, Book: k.Group.Book, Batch: 17, Group: int64(route.Row), Attempt: "a" + k.Group.Key[:16], Key: k.Group.Key, Digest: k.Group.Digest}
		a := perstore.ImportAttempt{Ref: ref, Unit: k.Group, Items: map[int]int64{route.Row: 501}}
		l = HireLock{Allowed: true, At: k.Basis.First, Person: k.Person, Match: k.Match, Attempt: a, Receipt: perstore.ImportReceipt{Ref: ref, State: "VERIFIED_EMPTY"}}
	}
	if t.db.tweak != nil {
		t.db.tweak(&l)
	}
	return l, nil
}

// Issue 代表 0034 及原批关联同一事务，失败不得提交半份回执。
func (t *fakeHireTx) Issue(ctx context.Context, q HireOrder) (perstore.ImportReceipt, error) {
	l, _ := t.Current(ctx)
	if t.db.fail || q.Registration != l.Match.Registration || q.RequestID != l.Attempt.Ref.Attempt || q.Row.Values["入职登记号"] != q.Registration || q.Mode != "SELF" {
		return perstore.ImportReceipt{}, errors.New("未发单")
	}
	a := l.Attempt
	id := int64(100 + t.db.issues)
	link := perstore.ImportLink{Ref: a.Ref, Item: 501, Route: a.Unit.Lines[0]}
	link.Mirror = perstore.ImportMirror{Attempt: a.Ref.Attempt, Command: 800 + id, CommandBook: a.Ref.Book, RevisionBook: a.Ref.Book, CommandCase: id, RevisionCase: id, Revision: id + 1, Use: "DRAFT"}
	// 已落本单待填写稿，不占工号或编制。
	if t.db.bad {
		link.Mirror.Use = "REVIEW"
	}
	l.Receipt = perstore.ImportReceipt{Ref: a.Ref, Case: id, Revision: id + 1, State: "ACCEPTED", Lines: []perstore.ImportLink{link}}
	t.saved = &l
	return l.Receipt, nil
}
