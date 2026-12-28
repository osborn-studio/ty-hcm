// 正式导入只读编制试算。每个岗位、入职日独立提醒，不预占新号或给同批行排优先级。
package service

import (
	"context"
	"errors"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	post "go-wind-admin/app/admin/service/internal/data/ent/hcmperpostversion"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perstore"
	"strconv"
	"time"
)

// intakeSeatKey 同一门店的同岗同日只算一次，不能使用表内自报的额度编号。
type intakeSeatKey struct {
	position string // 岗位业务键
	day      string // 入职日
}

// previewSeats 先读本账套核准岗位，再批量读跨账套共用的额度和已占单位。
func (x HireIndex) previewSeats(ctx context.Context, tx *ent.Tx, j directory.IntakeJob, rows []perfile.Row) error {
	q := j.Intake.Lookup
	posts, err := intakePosts(ctx, tx, j)
	if err != nil {
		return err
	}
	// 同一份资格只核本店实际登记的岗位，格式错误仍交给行报告。
	order := data.SeatOrder{Document: data.SeatDocument{TenantID: q.Tenant, BookID: q.Book}}
	groups := x.seatGroups(rows)
	for key := range groups {
		if job, ok := key.seatJob(posts); ok {
			order.Jobs = append(order.Jobs, job)
		}
	}
	if len(order.Jobs) == 0 {
		return nil
	}
	// 试算只返回提示，不创建岗位占用。
	var facts perstore.OpeningGroup
	if err = order.OpeningCapacity(ctx, tx, &facts); err != nil {
		return err
	}
	return x.flagShortage(groups, order.Jobs, facts)
}

// intakePosts 只读本次签认公司及门店尚未替换的岗位版本。
func intakePosts(ctx context.Context, tx *ent.Tx, j directory.IntakeJob) ([]*ent.HcmPerPostVersion, error) {
	q := j.Intake.Lookup
	store, err := strconv.ParseInt(q.Store, 10, 64)
	if err != nil {
		return nil, err
	}
	return tx.HcmPerPostVersion.Query().Where(post.TenantID(q.Tenant), post.BookID(q.Book), post.OrgID(store), post.EmployerKey(j.Company), post.ReplacedByIsNil()).All(ctx)
}

// seatGroups 忽略无需占编、格式错误及未通过登记校验的行。
func (x HireIndex) seatGroups(rows []perfile.Row) map[intakeSeatKey][]int {
	groups := map[intakeSeatKey][]int{}
	for _, row := range rows {
		if !x.Index.Reviews[row.Line].Checked || len(row.Issues) > 0 || row.Values["是否占用编制"] != "是" {
			continue
		}
		key := intakeSeatKey{row.Values["岗位"], row.Values["入职日期"]}
		groups[key] = append(groups[key], row.Line)
	}
	return groups
}

// seatJob 只对入职日仍有效的岗位版本发起试算。
func (k intakeSeatKey) seatJob(posts []*ent.HcmPerPostVersion) (data.SeatJob, bool) {
	for _, p := range posts {
		if p.PositionKey != k.position || p.ValidFrom.Format(time.DateOnly) > k.day || p.ValidUntil != nil && p.ValidUntil.Format(time.DateOnly) <= k.day {
			continue
		}
		source := "intake:" + strconv.FormatInt(p.ID, 10) + ":" + k.day
		need := per.SeatNeed{Kind: "PRIMARY", FTE: "1", Job: source, Quota: p.QuotaKey, Period: orgfacts.Period{From: k.day}}
		return data.SeatJob{Need: need, Company: p.EmployerKey, Position: p.PositionKey, OrgID: p.OrgID, Share: "1", Occupancy: source}, true
	}
	return data.SeatJob{}, false
}

// flagShortage 零额度或已有占用造成的缺口只作提示，凭据异常不能当作空位。
func (x HireIndex) flagShortage(groups map[intakeSeatKey][]int, jobs []data.SeatJob, facts perstore.OpeningGroup) error {
	for _, j := range jobs {
		_, err := per.PlanSeats([]per.SeatNeed{j.Need}, facts.Limits, facts.Seats)
		if err == nil {
			continue
		}
		var gap *per.SeatGap
		if !errors.As(err, &gap) {
			return err
		}
		// 发单前不改变原组是否可选，送审时仍须重验。
		for _, line := range groups[intakeSeatKey{j.Position, j.Need.Period.From}] {
			v := x.Index.Reviews[line]
			v.Shortage = true
			x.Index.Reviews[line] = v
		}
	}
	return nil
}
