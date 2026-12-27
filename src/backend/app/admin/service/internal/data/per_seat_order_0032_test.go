// 以正式四列键和真实公司号段验证争席、分片、重放和整单退还。
package data

import (
	"context"
	"errors"
	"strconv"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// seatSources 一个岗位的两个核准期间在闰日交接，后段无界。
const seatSources = `INSERT INTO hcm_org_version(tenant_id,org_id,kind,name,code,status,valid_from,valid_until,effective_at,approval_id,actor_id,evidence)
 VALUES (1,11,'STORE','合成门店','A','ON','2026-01-01',NULL,'2025-12-31 16:00Z','initial-11',1,'approved');
 INSERT INTO sys_positions(id,tenant_id,name,code,org_unit_id) VALUES(11,1,'合成岗位','P11',11);
 INSERT INTO hcm_per_post_version(id,tenant_id,policy_id,company_key,employer_key,book_id,org_id,org_version_id,
 department_id,position_key,position_id,location_key,quota_key,valid_from,valid_until)
 SELECT 13,tenant_id,72,'A','A',1,org_id,id,org_id,'post',11,'store','quota',valid_from,valid_until
 FROM hcm_org_version WHERE tenant_id=1 AND org_id=11;
 INSERT INTO hcm_per_capacity(id,tenant_id,company_key,org_id,position_key,quota_key,limit_count,policy_id,valid_from,valid_until)
 VALUES(81,1,'A',11,'post','quota',1,73,'2028-02-01','2028-02-29'),(82,1,'A',11,'post','quota',1,73,'2028-02-29',NULL);`

// newSeatOrder 份额为零仍占一个单位，工号按相同修订送审。
func newSeatOrder(id int64) SeatOrder {
	n := seatApplication(id)
	key := strconv.FormatInt(id, 10)
	need := per.SeatNeed{Job: "segment-" + key, Kind: "PRIMARY", Quota: "quota", FTE: "0", Period: orgfacts.Period{From: "2028-02-01"}}
	job := SeatJob{Need: need, Company: "A", OrgID: 11, Position: "post", Share: "share", Occupancy: "unit"}
	doc := SeatDocument{TenantID: 1, BookID: 1, CaseID: id, RevisionID: id}
	return SeatOrder{Document: doc, Jobs: []SeatJob{job}, Number: &n}
}

// holdSeat 在外部事务接收冻结后的申请，任何错误都必须回滚号额与编制。
func holdSeat(ctx context.Context, c *ent.Client, q SeatOrder) error {
	return staffTransaction(ctx, c, func(tx *ent.Tx) error {
		_, err := q.Reserve(ctx, tx)
		return err
	})
}

// TestPER0032LastSeat 两份申请争一席，两笔号额原本都足够，败方不能留号。
func TestPER0032LastSeat(t *testing.T) {
	c, db := seatDatabase(t, 99997)
	seedFollowup(t, db, seatSources)
	ctx := t.Context()
	done := make(chan error, 2)
	for _, id := range []int64{2, 3} {
		go func() { done <- holdSeat(ctx, c, newSeatOrder(id)) }()
	}
	// 失败应由业务差额报告，不能等数据库排他才发现。
	a, b := <-done, <-done
	if a != nil {
		a, b = b, a
	}
	if a != nil || !errors.Is(b, orgfacts.ErrConflict) {
		t.Fatal(a, b)
	}
	assertSeatWinner(t, c)
	reloadSeatGuard(t, db)
}

// assertSeatWinner 同一修订同一段不同片号，第一次重放无新增，改变预留期间不能冒认。
func assertSeatWinner(t *testing.T, c *ent.Client) {
	t.Helper()
	h, err := c.HcmPerNumberHold.Query().Only(t.Context())
	if err != nil || h.State != "RESERVED" || h.AcceptSeq != 1 {
		t.Fatal("工号受理", h, err)
	}
	q := newSeatOrder(h.RevisionID)
	if err = holdSeat(t.Context(), c, q); err != nil {
		t.Fatal("重放", err)
	}
	checkSeatReplay(t, c, q)
}

// checkSeatReplay 已有占用只能原样回读。
func checkSeatReplay(t *testing.T, c *ent.Client, q SeatOrder) {
	t.Helper()
	rows, err := c.HcmPerSeat.Query().Order(ent.Asc(hcmperseat.FieldSliceNo)).All(t.Context())
	if err != nil || len(rows) != 2 {
		t.Fatal(len(rows), err)
	}
	// 核准换点拆片，版本和占量均不能随重试变化。
	assertHeldSlices(t, rows, q)
	q.Jobs[0].Need.Period.Until = "2028-02-19"
	if err = holdSeat(t.Context(), c, q); !errors.Is(err, orgfacts.ErrConflict) {
		t.Fatal("改期冒用原修订", err)
	}
}

// assertHeldSlices 按数据库业务日检查半开区间，末段必须无界。
func assertHeldSlices(t *testing.T, rows []*ent.HcmPerSeat, q SeatOrder) {
	t.Helper()
	for i, r := range rows {
		if r.State != "HELD" || r.SliceNo != int32(i+1) || r.RevisionID != q.Document.RevisionID || r.Version != 1 {
			t.Fatal("修订片号", r)
		}
		if r.Amount != "1" || r.UnitKey != "1" || r.QuotaKey != "quota" || r.SegmentNo != q.Jobs[0].Need.Job {
			t.Fatal("实额", r)
		}
	}
	// 同号仍按不同容量版本分开。
	if rows[0].ValidFrom.Format("2006-01-02") != "2028-02-01" || rows[0].ValidUntil == nil || !rows[0].ValidUntil.Equal(rows[1].ValidFrom) {
		t.Fatal("首段日期")
	}
	if rows[1].ValidFrom.Format("2006-01-02") != "2028-02-29" || rows[1].ValidUntil != nil {
		t.Fatal("末段日期")
	}
}

// TestPER0031SeatRollback 末号和末席申请在后续失败时一起释放，重试可正常领到原序位。
func TestPER0031SeatRollback(t *testing.T) {
	c := seatPool(t)
	ctx, q := t.Context(), newSeatOrder(2)
	abort := errors.New("后续失败")
	err := staffTransaction(ctx, c, func(tx *ent.Tx) error {
		result, e := q.Reserve(ctx, tx)
		if e != nil || result.Number.HoldID == 0 || len(result.Seats.Add) != 2 {
			t.Errorf("未同时预留 %v %v", result, e)
		}
		return abort
	})
	// 事务撤销不得消耗受理序和最后一个单位。
	if !errors.Is(err, abort) || c.HcmPerNumberHold.Query().CountX(ctx) != 0 || c.HcmPerSeat.Query().CountX(ctx) != 0 {
		t.Fatal("残留预留", err)
	}
	if err = holdSeat(ctx, c, newSeatOrder(3)); err != nil {
		t.Fatal(err)
	}
	assertSeatWinner(t, c)
}

// seatPool 准备仅剩一个新号和一个单位的合成岗位。
func seatPool(t *testing.T) *ent.Client {
	t.Helper()
	c, db := seatDatabase(t, 99998)
	seedFollowup(t, db, seatSources)
	return c
}
