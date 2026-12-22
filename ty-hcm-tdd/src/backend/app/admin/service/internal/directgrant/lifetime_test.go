package directgrant

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/roles"
	"testing"
	"time"
)

// TestDirectWindow 未开始、已开始、刚到期采用同一企业日历与半开时间窗口。
func TestDirectWindow(t *testing.T) {
	f := open(t)
	q := f.request()
	start := f.Now.Add(time.Minute)
	q.From = start.Format(time.RFC3339)
	q.DateFrom, q.DateTo = "2028-05-01", "2028-05-03"
	f.do(q, nil, true)
	f.Records = f.db.HcmDirectGrant.Query().AllX(f.ctx)
	test := func(at time.Time, want string) {
		f.Now = at
		list := f.List()
		if len(list) != 1 || list[0].Status != want || list[0].DateTo != q.DateTo {
			t.Fatalf("状态窗口错误 %s %v", want, list)
		}
	}
	test(start.Add(-time.Nanosecond), "PENDING")
	test(start, "ACTIVE")
	test(start.Add(59*time.Minute), "EXPIRED")
}

// TestDirectDeny 相同窗口可拒绝，重复授予冲突，撤销只能按有效版本进行。
func TestDirectDeny(t *testing.T) {
	f := open(t)
	q := f.request()
	f.do(q, nil, true)
	f.do(q, roles.ErrConflict, false)
	q.Action = "DENY"
	impact, r := f.do(q, nil, true)
	if impact.Effect != "DENY" {
		t.Fatal("拒绝变成授予")
	}
	revoke := &api.DirectChange{UserId: 2, Action: "REVOKE", Reason: "结束限制", RecordId: r.Id, RecordVersion: r.Version}
	_, receipt := f.do(revoke, nil, true)
	if receipt.Version != r.Version+1 {
		t.Fatal("撤销版本未推进")
	}
	f.do(revoke, roles.ErrConflict, false)
	f.checkRemoval(r.Id)
}

// checkRemoval 撤销后仍可查验历史。
func (f *fixture) checkRemoval(id int64) {
	t := f.t
	t.Helper()
	f.Records = f.db.HcmDirectGrant.Query().AllX(f.ctx)
	for _, v := range f.List() {
		if v.Id == id && (v.Status != "REVOKED" || v.RevokeReason != "结束限制" || v.RevokedAt == "") {
			t.Fatal(v)
		}
	}
}

// TestDirectInvalid 非法办理不能插入默认授予。
func TestDirectInvalid(t *testing.T) {
	f := open(t)
	for _, mutate := range []func(*api.DirectChange){
		func(q *api.DirectChange) { q.UserId++ },
		func(q *api.DirectChange) { q.Action = "UNKNOWN" },
		func(q *api.DirectChange) { q.Reason = " " },
		func(q *api.DirectChange) { q.RecordId = 1 },
		func(q *api.DirectChange) { q.DateFrom = "2028-04-30" },
		func(q *api.DirectChange) { q.From = f.Now.Add(-time.Second).Format(time.RFC3339) },
		func(q *api.DirectChange) { q.DateFrom, q.DateTo = "2028-05-02", "2028-05-03" },
	} {
		q := f.request()
		mutate(q)
		f.do(q, roles.ErrInvalid, false)
	}
}

// TestDirectSchedule 预约撤销保留原始窗口，到达撤回时刻后自动失效，不能延后撤销。
func TestDirectSchedule(t *testing.T) {
	f := open(t)
	_, r := f.do(f.request(), nil, true)
	at := f.Now.Add(time.Minute)
	q := &api.DirectChange{UserId: 2, Action: "REVOKE", RecordId: r.Id, RecordVersion: r.Version, Reason: "轮岗", From: stamp(at)}
	_, v := f.do(q, nil, true)
	f.Records = f.db.HcmDirectGrant.Query().AllX(f.ctx)
	if got := f.List()[0]; got.Status != "ACTIVE" || got.RevokedAt != stamp(at) {
		t.Fatal("提前撤权或漏失预约")
	}
	q.From, q.RecordVersion = stamp(at.Add(time.Minute)), v.Version
	f.do(q, roles.ErrConflict, false)
	f.Now = at
	if f.List()[0].Status != "REVOKED" {
		t.Fatal("到点仍有效")
	}
}
