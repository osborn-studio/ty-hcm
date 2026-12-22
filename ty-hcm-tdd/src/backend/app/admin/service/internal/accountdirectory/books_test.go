// 多账套归属及其他账套当前、预约关系的隔离验收。
package accountdirectory

import (
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// addAdditionalBook 添加编码唯一的额外账套。
func (f *fixture) addAdditionalBook(t *testing.T, code, status string) *ent.HcmBook {
	t.Helper()
	return f.db.HcmBook.Create().SetTenantID(int64(f.tenant.ID)).SetCode(code).SetName(code).
		SetTimeZone("Asia/Shanghai").SetStatus(status).SaveX(f.ctx)
}

// addAccountEvent 写入账号创建或后续管理依据。
func (f *fixture) addAccountEvent(t *testing.T, a account, book *ent.HcmBook, code string) {
	t.Helper()
	f.db.HcmEvent.Create().SetTenantID(int64(f.tenant.ID)).SetBookID(book.ID).SetTraceID("trace-" + code + fmt.Sprint(a.user.ID)).
		SetObjectKey(fmt.Sprintf("account:%d", a.user.ID)).SetEventCode(code).SetActorKey("synthetic").
		SetOutcome("COMPLETED").SetDetails([]byte(`{}`)).SaveX(f.ctx)
}

// TestMultiBookAttribution 多账套未分配账号必须有本账套归属依据。
func TestMultiBookAttribution(t *testing.T) {
	f := newFixture(t)
	other := f.addAdditionalBook(t, "book-other", "ENABLED")
	unassigned := f.addAccount(t, accountSpec{username: "unassigned", epoch: true})
	created := f.addAccount(t, accountSpec{username: "created", epoch: true})
	otherCreated := f.addAccount(t, accountSpec{username: "other-created", epoch: true})
	managed := f.addAccount(t, accountSpec{username: "managed", epoch: true})
	assigned := f.addAccount(t, accountSpec{username: "assigned", epoch: true})
	f.addAccountEvent(t, created, f.book, "ACCOUNT_CREATE")
	f.addAccountEvent(t, otherCreated, other, "ACCOUNT_CREATE")
	f.addAccountEvent(t, managed, f.book, "ACCOUNT_DISABLE")
	r := f.addRole(t, "BookRole", "ON", "ENABLED")
	f.addAssignment(t, assignmentInput{account: assigned, book: f.book, role: r, from: f.at.Add(-time.Hour), until: f.at.Add(time.Hour)})
	rows, total, err := List(f.ctx, f.db, f.scope(), Filter{})
	expectError(t, err, nil)
	assertAccountIDs(t, rows, total, created.user.ID, managed.user.ID, assigned.user.ID)
	_, err = One(f.ctx, f.db, f.scope(), unassigned.user.ID)
	expectError(t, err, ErrNotFound)
}

// TestOtherBookAssignments 其他账套当前或预约分配优先遮蔽本账套事件。
func TestOtherBookAssignments(t *testing.T) {
	f := newFixture(t)
	other := f.addAdditionalBook(t, "book-assignments", "ENABLED")
	current := f.addAccount(t, accountSpec{username: "other-current", epoch: true})
	future := f.addAccount(t, accountSpec{username: "other-future", epoch: true})
	expired := f.addAccount(t, accountSpec{username: "other-expired", epoch: true})
	revoked := f.addAccount(t, accountSpec{username: "other-revoked", epoch: true})
	r := f.addRole(t, "OtherBook", "ON", "ENABLED")
	// 为每个合成账号写入本账套归属事件。
	for _, a := range []account{current, future, expired, revoked} {
		f.addAccountEvent(t, a, f.book, "ACCOUNT_CREATE")
	}
	from, until := f.at.Add(-time.Hour), f.at.Add(24*time.Hour)
	revokedAt := f.at.Add(-time.Minute)
	f.addAssignment(t, assignmentInput{account: current, book: other, role: r, from: from, until: until})
	f.addAssignment(t, assignmentInput{account: future, book: other, role: r, from: f.at.Add(time.Hour), until: until})
	f.addAssignment(t, assignmentInput{account: expired, book: other, role: r, from: from, until: f.at.Add(-time.Minute)})
	f.addAssignment(t, assignmentInput{account: revoked, book: other, role: r, from: from, until: until, revoked: &revokedAt})
	rows, total, err := List(f.ctx, f.db, f.scope(), Filter{})
	expectError(t, err, nil)
	assertAccountIDs(t, rows, total, expired.user.ID, revoked.user.ID)
}

// TestOtherBookDelegations 其他账套当前或预约委托同样遮蔽双方账号。
func TestOtherBookDelegations(t *testing.T) {
	f := newFixture(t)
	other := f.addAdditionalBook(t, "book-delegations", "ENABLED")
	current := f.addAccount(t, accountSpec{username: "delegate-current", epoch: true})
	future := f.addAccount(t, accountSpec{username: "delegate-future", epoch: true})
	peer := f.addAccount(t, accountSpec{username: "delegate-peer", epoch: true})
	currentBinding := f.addBinding(t, bindingInput{account: current, person: "current-person", bound: f.at.Add(-time.Hour)})
	futureBinding := f.addBinding(t, bindingInput{account: future, person: "future-person", bound: f.at.Add(-time.Hour)})
	peerBinding := f.addBinding(t, bindingInput{account: peer, person: "peer-person", bound: f.at.Add(-time.Hour)})
	// 为每个合成账号写入本账套归属事件。
	for _, a := range []account{current, future, peer} {
		f.addAccountEvent(t, a, f.book, "ACCOUNT_CREATE")
	}
	from, until := f.at.Add(-time.Hour), f.at.Add(24*time.Hour)
	f.addDelegation(t, delegationInput{key: "other-current", book: other, principal: current, delegate: peer, from: from, until: until}, currentBinding, peerBinding)
	f.addDelegation(t, delegationInput{key: "other-future", book: other, principal: future, delegate: peer, from: f.at.Add(time.Hour), until: until}, futureBinding, peerBinding)
	rows, total, err := List(f.ctx, f.db, f.scope(), Filter{})
	expectError(t, err, nil)
	assertAccountIDs(t, rows, total)
}

// TestCurrentBookDelegationAttribution 本账套委托本身也是明确分配归属。
func TestCurrentBookDelegationAttribution(t *testing.T) {
	f := newFixture(t)
	f.addAdditionalBook(t, "book-second", "ENABLED")
	a := f.addAccount(t, accountSpec{username: "own-principal", epoch: true})
	b := f.addAccount(t, accountSpec{username: "own-delegate", epoch: true})
	ab := f.addBinding(t, bindingInput{account: a, person: "own-a", bound: f.at.Add(-time.Hour)})
	bb := f.addBinding(t, bindingInput{account: b, person: "own-b", bound: f.at.Add(-time.Hour)})
	f.addDelegation(t, delegationInput{key: "own-current", book: f.book, principal: a, delegate: b,
		from: f.at.Add(-time.Hour), until: f.at.Add(time.Hour)}, ab, bb)
	rows, total, err := List(f.ctx, f.db, f.scope(), Filter{})
	expectError(t, err, nil)
	assertAccountIDs(t, rows, total, a.user.ID, b.user.ID)
}

// assertAccountIDs 按标识顺序核对完整授权集合及过滤总数。
func assertAccountIDs(t *testing.T, rows []Row, total int64, ids ...uint32) {
	t.Helper()
	if total != int64(len(ids)) || len(rows) != len(ids) {
		t.Fatalf("账号集合或总数错误：%+v，total=%d", rows, total)
	}
	// 逐项核对稳定 ID 升序。
	for i, id := range ids {
		if rows[i].ID != id {
			t.Fatalf("账号顺序错误：%+v", rows)
		}
	}
}
