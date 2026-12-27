// 首次出现的同名候选也必须进入锁保护，不能只在签署中比较摘要。
package server_test

import (
	"testing"
	"time"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0016CandidateLocked 双连接验证首次候选在读取期间不可被另一事务改写。
func TestPER0016CandidateLocked(t *testing.T) {
	a := takeoverFixture(t)
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	p := a.nameCandidate(t, "P0010")
	a.otherPrimary16(t, p)
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := a.db.Client.Tx(ctx)
	ensure(t, err)
	defer func() { _ = tx.Rollback() }()
	scope := perstore.CandidateScope{Tenant: 1, Day: time.Now().UTC(), People: []int64{p.ID}, InProgress: directory.CandidateDockets(ctx, tx, 1)}
	ensure(t, scope.Load(ctx, tx))
	_, err = a.db.Client.HcmPerPerson.Query().Where(hcmperperson.ID(p.ID)).ForUpdate(sql.WithLockAction(sql.SkipLocked)).Only(ctx)
	if !ent.IsNotFound(err) {
		t.Fatal("首次出现的候选未被锁定", err)
	}
}
