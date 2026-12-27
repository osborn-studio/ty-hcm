// 安装四列席位键后，撤回与退回按本修订归还所有未转实的额外预留。
package server_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0014Slices 同一段号同一修订分成两片，第三片属于另一笔，模拟撤回后续失败及重试。
func TestPER0014Slices(t *testing.T) {
	a := rosterFixture(t)
	guardDocket14(t, a.fixture)
	confirmSources14(t, a)
	for range 2 {
		a.reader.call(t, draftPath+"create", draftCreate14(), 200)
	}
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	revs := db.HcmRevision.Query().Order(ent.Asc(hcmrevision.FieldID)).AllX(ctx)
	f := issueInput(t, a, revs[0])
	// 此例单验释放事务，席位直接按真实外键写入。
	db.HcmPerSeat.CreateBulk(held14(db, revs[0], 1, 1), held14(db, revs[0], 2, 2), held14(db, revs[1], 1, 3)).ExecX(ctx)
	stop := errors.New("模拟后续事件写失败")
	if err := f.release14(ctx, stop); !errors.Is(err, stop) || db.HcmPerSeat.Query().Where(s.State("HELD")).CountX(ctx) != 3 {
		t.Fatal("后续失败未整组回滚", err)
	}
	ensure(t, f.release14(ctx, nil))
	left := db.HcmPerSeat.Query().Where(s.State("HELD")).OnlyX(ctx)
	if left.RevisionID != revs[1].ID || left.Version != 1 || db.HcmPerSeat.Query().Where(s.RevisionID(revs[0].ID), s.State("RELEASED"),
		s.Version(2), s.ReleaseRef(strings.Repeat("a", 64)), s.ReleasedAtNotNil()).CountX(ctx) != 2 {
		t.Fatal("归还范围不等于当前修订持有的两片")
	}
}

// held14 同一单位的三段预约相邻，四列键中只改变片号或修订号。
func held14(db *ent.Client, r *ent.HcmRevision, slice int32, day int) *ent.HcmPerSeatCreate {
	start := time.Date(2029, time.February, day, 0, 0, 0, 0, time.UTC)
	return db.HcmPerSeat.Create().SetTenantID(r.TenantID).SetOriginBookID(r.BookID).SetRevisionID(r.ID).SetSliceNo(slice).
		SetSegmentNo("S").SetQuotaKey("q").SetUnitKey("u").SetOccupancyKey("occ").SetShareKey("A").SetAmount("1").
		SetValidFrom(start).SetValidUntil(start.AddDate(0, 0, 1)).SetState("HELD")
}

// release14 原受理始终持有企业锁，外层统一控制回滚和提交。
func (f issueInput14) release14(ctx context.Context, stop error) error {
	return roles.AttemptTransaction(ctx, f.db, func(tx *ent.Tx) error {
		if _, err := roles.LockPersonnel(ctx, tx, f.actor, roles.AccountOperation{}); err != nil {
			return err
		}
		q := perstore.DocketRelease{Revision: f.revision, At: time.Now(), Proof: strings.Repeat("a", 64)}
		if err := q.Release(ctx, tx); err != nil {
			return err
		}
		return stop
	}).Err
}
