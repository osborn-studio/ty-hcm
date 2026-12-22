// 复用真实编辑事务核对同批投影的顺序与来源。
package allocation

import (
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/roles"
	"google.golang.org/protobuf/proto"
	"testing"
	"time"
)

// TestORG01ReviewImmediate 同一批两种角色均独立核对，不加入动态确认时间。
func TestORG01ReviewImmediate(t *testing.T) {
	f := prepareEditor(t)
	tx := f.target()
	rows := f.inputs()
	impacts, _, err := ApplyEditor(f.ctx, tx, f.q, rows)
	if err != nil || len(impacts) != 2 {
		t.Fatal(err)
	}
	// 两次选择按原输入顺序输出，各自只包含所选门店。
	for n, v := range impacts {
		r := v.GetReview()
		if r.GetRoleId() != rows[n].RoleId || r.Action != "ASSIGN" || r.SourceVersion != "v1" || r.BeforeCount != 0 || r.AfterCount != 1 || len(r.AfterRows) != 1 {
			t.Fatal("缺少独立角色的核对记录")
		}
		line := r.AfterRows[0]
		if !line.Immediate || line.From != "" || line.Until != rows[n].Until || line.ObjectId != rows[n].Choices[0].ObjectIds[0] || line.DateFrom != f.q.At.In(time.FixedZone("UTC+8", 8*3600)).Format(time.DateOnly) {
			t.Fatal("即时条件与选择不一致")
		}
	}
}

// TestORG01ReviewMove 组织收紧只改变对象期限，申请和业务日沿用同一次选择。
func TestORG01ReviewMove(t *testing.T) {
	f := prepareEditor(t)
	tx := f.target()
	change := f.pendingMove(tx)
	rows := f.inputs()[1:]
	rows[0].Until = moment(change.Add(time.Hour))
	impacts, _, err := ApplyEditor(f.ctx, tx, f.q, rows)
	if err != nil {
		t.Fatal(err)
	}
	v := impacts[0]
	line := v.Review.AfterRows[0]
	if v.Until != rows[0].Until || line.Until != moment(change) || line.DateFrom == line.DateTo || line.ObjectId != "west" {
		t.Fatal("未区分申请、归属和跨日条件")
	}
}

// TestORG01ReviewMidnight 在同一小时内核对预演与锁内算法，跨午夜仅改变判定时刻。
func TestORG01ReviewMidnight(t *testing.T) {
	f := prepareEditor(t)
	edge := f.q.At.UTC().Truncate(time.Hour).Add(2 * time.Hour)
	offset := (edge.Hour()+12)%24 - 12
	zone := fmt.Sprintf("Etc/GMT%+d", offset)
	f.db.HcmBook.Update().SetTimeZone(zone).ExecX(f.ctx)
	first, sum := f.checkBoundary(edge.Add(-2*time.Second), edge, "")
	later, same := f.checkBoundary(edge.Add(-time.Second), edge, "")
	next, changed := f.checkBoundary(edge, edge, "")
	if !proto.Equal(first, later) || sum != same || sum == changed || first.DateFrom == next.DateFrom || first.DateTo != next.DateTo {
		t.Fatal("即时核对未区分跨秒与跨日")
	}
	checkBooking(t, f, edge)
}

// checkBoundary 预览、确认使用同一申请截止但临时目标编号不同。
func (f *editorFixture) checkBoundary(at, edge time.Time, from string) (*api.MemberScopeLine, string) {
	f.t.Helper()
	f.q.At = at
	tx := f.target()
	rows := f.inputs()[:1]
	rows[0].Until, rows[0].From = moment(edge.Add(time.Hour)), from
	impacts, sum, err := ApplyEditor(f.ctx, tx, f.q, rows)
	if err != nil {
		f.t.Fatal(err)
	}
	if err = tx.Rollback(); err != nil {
		f.t.Fatal(err)
	}
	return impacts[0].Review.AfterRows[0], sum
}

// checkBooking 预约带偏移且精度完整。预约已过则不能续用旧条件。
func checkBooking(t *testing.T, f *editorFixture, edge time.Time) {
	start := edge.Add(123 * time.Nanosecond)
	from := start.In(time.FixedZone("UTC+5:45", 20700)).Format(time.RFC3339Nano)
	line, _ := f.checkBoundary(edge.Add(-time.Second), edge, from)
	if line.Immediate || line.From != moment(start) || line.DateFrom != line.DateTo {
		t.Fatal("单日预约错位")
	}
	f.q.At = start.Add(time.Nanosecond)
	tx := f.target()
	rows := f.inputs()[:1]
	rows[0].From, rows[0].Until = from, moment(edge.Add(time.Hour))
	if _, _, err := ApplyEditor(f.ctx, tx, f.q, rows); err != roles.ErrInvalid {
		t.Fatal("旧预约进入过去仍被受理", err)
	}
}

// TestORG01ReviewInvalid 不完整日期、非法区间、过期及越权不能产生核对结果。
func TestORG01ReviewInvalid(t *testing.T) {
	f := prepareEditor(t)
	tx := f.target()
	for _, change := range invalidReviewInputs(f.q.At) {
		rows := f.inputs()[:1]
		change(rows[0])
		if v, _, err := ApplyEditor(f.ctx, tx, f.q, rows); err != roles.ErrInvalid || v != nil {
			t.Fatal("越界输入未拒绝", err)
		}
	}
	// 目标期限比上限更短也不得越过。
	x := operation{}
	x.now = f.q.At
	end := x.now.Add(time.Minute)
	x.target.EndAt = &end
	if x.period(f.inputs()[0]) != roles.ErrInvalid {
		t.Fatal("超目标期限")
	}
}

// invalidReviewInputs 每次仅改一个条件，避免前项失败掩盖其他边界。
func invalidReviewInputs(now time.Time) []func(*api.AllocationInput) {
	return []func(*api.AllocationInput){
		func(r *api.AllocationInput) { r.Choices[0].DateFrom = "2026-12-20" },
		func(r *api.AllocationInput) { r.Choices[0].DateTo = "2026-12-20" },
		func(r *api.AllocationInput) { r.Choices[0].DateFrom, r.Choices[0].DateTo = "2026-12-21", "2026-12-20" },
		func(r *api.AllocationInput) { r.From = r.Until },
		func(r *api.AllocationInput) { r.From = "2026-12-21T00:00:00" },
		func(r *api.AllocationInput) { r.Until = moment(now.Add(13 * time.Hour)) },
		func(r *api.AllocationInput) { r.Choices[0].ObjectIds = []string{"west"} },
	}
}

// TestORG01ReviewDifference 逐字段比对独立预期与破坏样本，不把缺失消息看作空范围。
func TestORG01ReviewDifference(t *testing.T) {
	f := prepareEditor(t)
	tx := f.target()
	rows := f.inputs()[:1]
	day := f.q.At.In(time.FixedZone("UTC+8", 28800)).Format(time.DateOnly)
	rows[0].Choices[0].DateFrom, rows[0].Choices[0].DateTo = day, day
	impacts, _, err := ApplyEditor(f.ctx, tx, f.q, rows)
	if err != nil {
		t.Fatal(err)
	}
	// 独立建立所选的一条核准条件，并与完整消息比较。
	line := &api.MemberScopeLine{ItemId: "view", ItemName: "查看排班", ObjectId: "east", ObjectName: "东店", Immediate: true, Until: rows[0].Until, DateFrom: day, DateTo: day}
	ctx := &api.ScopeContext{BookId: fmt.Sprint(f.q.Actor.BookID), TimeZone: "Asia/Shanghai"}
	expected := &api.MemberScopeReview{Context: ctx, RoleId: f.first, Action: "ASSIGN", SourceVersion: "v1", AfterRows: []*api.MemberScopeLine{line}, AfterCount: 1}
	got := impacts[0].Review
	if !proto.Equal(expected, got) || proto.Equal(expected, nil) {
		t.Fatal("完整核对消息不一致")
	}
	checkBrokenReviews(t, expected, got)
}

// checkBrokenReviews 仅作为契约反例，用户编辑请求没有返回核对行的入口。
func checkBrokenReviews(t *testing.T, want, got *api.MemberScopeReview) {
	for _, change := range []func(*api.MemberScopeReview){
		func(r *api.MemberScopeReview) { r.AfterRows = nil },
		func(r *api.MemberScopeReview) { r.AfterRows = append(r.AfterRows, r.AfterRows[0]); r.AfterCount++ },
		func(r *api.MemberScopeReview) {
			r.AfterRows = append(r.AfterRows, &api.MemberScopeLine{ObjectId: "west"})
			r.AfterCount++
		},
		func(r *api.MemberScopeReview) { r.RoleId++ },
		func(r *api.MemberScopeReview) { r.SourceVersion = "v2" },
		func(r *api.MemberScopeReview) { r.AfterRows[0].Group = "伪造" },
		func(r *api.MemberScopeReview) { r.BeforeRows = r.AfterRows; r.BeforeCount = 1 },
	} {
		bad := proto.Clone(got).(*api.MemberScopeReview)
		change(bad)
		if proto.Equal(want, bad) {
			t.Fatal("未识别破坏样本")
		}
	}
}
