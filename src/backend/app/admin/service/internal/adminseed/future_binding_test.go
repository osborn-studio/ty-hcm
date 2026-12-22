// 预约人员关联未生效时不能将首管分配写给未来人员。
package adminseed

import (
	"crypto/rand"
	"maps"
	"testing"
	"time"
)

// scheduleBinding 模拟外层已登记、人员要到次日才生效的预约关联。
func (f *fixture) scheduleBinding(t *testing.T) {
	t.Helper()
	f.client.HcmPersonBinding.Create().SetUserID(int64(f.user.ID)).SetBoundAt(time.Now().UTC().Add(24 * time.Hour)).
		SetPersonKey(rand.Text()).SetEvidenceRef(rand.Text()).SaveX(sysContext(t))
}

// TestFutureBinding 关联尚未开始时拒绝开通，全部初始化写入随外层事务回滚。
func TestFutureBinding(t *testing.T) {
	f := newFixture(t)
	ctx := sysContext(t)
	f.scheduleBinding(t)
	_, err := f.seed(t, f.input(), true)
	expect(t, err, ErrForbidden)
	// 失败不得残留已启用账套、分配或首管事件。
	if f.client.HcmBook.Query().ExistX(ctx) || f.client.HcmAssignment.Query().ExistX(ctx) || f.client.HcmEvent.Query().ExistX(ctx) {
		t.Fatal("首管关联尚未生效却已启用账套")
	}
}

// TestFutureBindingPostgres 真实库内增开同样受到约束，失败后保留初始配置。
func TestFutureBindingPostgres(t *testing.T) {
	f := prepare(t, postgresClient(t))
	_, err := f.seed(t, f.input(), true)
	expect(t, err, nil)
	before := f.residue(t)
	// 原管理员有未来换绑记录，禁止将该关联用于新账套。
	f.scheduleBinding(t)
	tx, err := f.client.Tx(sysContext(t))
	expect(t, err, nil)
	_, err = Extend(sysContext(t), tx, f.input(), Opener{UserID: f.user.ID, MemberID: f.member.ID, Epoch: 1})
	expect(t, tx.Rollback(), nil)
	expect(t, err, ErrForbidden)
	// 回滚不能影响原账套及其授权事实。
	if !maps.Equal(before, f.residue(t)) {
		t.Fatal("开账失败后原账套或授权记录发生变化")
	}
}
