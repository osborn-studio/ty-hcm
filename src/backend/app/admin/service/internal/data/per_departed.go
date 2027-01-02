// 判断账号关联的人是不是已经离职，重置密码时使用。
package data

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	work "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/orgclock"
)

// AccountWorks 按账号找本人的工作。调用方已经锁住账号代次行和企业。
type AccountWorks struct {
	Tenant int64     // 企业
	User   int64     // 登录账号
	At     time.Time // 办理时刻
}

// Ended 本人有过工作、现在都已截止、也没有将来才开始的工作时为真。没有关联员工或还没有工作的账号为假。
func (q AccountWorks) Ended(ctx context.Context, tx *ent.Tx) (bool, error) {
	root, err := q.person(ctx, tx)
	if err != nil || root == 0 {
		return false, err
	}
	scope := ProfileWorkQuery{Tenant: q.Tenant, Person: root, At: q.At}
	live, err := LockProfileWorks(ctx, tx, scope)
	if err != nil || len(live) > 0 {
		return false, err
	}
	return scope.allStarted(ctx, tx)
}

// person 账号现在关联的本企业员工，按保留档案算。没有时返回零。
func (q AccountWorks) person(ctx context.Context, tx *ent.Tx) (int64, error) {
	bound, err := tx.HcmPersonBinding.Query().Where(b.UserID(q.User), b.EndedAtIsNil()).Only(ctx)
	if ent.IsNotFound(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	// 只开了账号、没有员工档案的人也没有工作可查。
	row, err := tx.HcmPerPerson.Query().Where(p.TenantID(q.Tenant), p.PersonKey(bound.PersonKey)).Only(ctx)
	if ent.IsNotFound(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return rootOf(row), nil
}

// allStarted 至少有一份工作，而且每一份都已经开始过。起始日按各份工作所属账套的时区算。
func (q ProfileWorkQuery) allStarted(ctx context.Context, tx *ent.Tx) (bool, error) {
	roots, err := q.roots(ctx, tx)
	if err != nil {
		return false, err
	}
	jobs, err := tx.HcmPerEmployment.Query().Where(work.TenantID(q.Tenant), work.PersonIDIn(roots...)).All(ctx)
	if err != nil || len(jobs) == 0 {
		return false, err
	}
	zones, err := q.zones(ctx, tx, jobs)
	if err != nil {
		return false, err
	}
	for _, j := range jobs {
		start, err := orgclock.Start(j.ValidFrom.Format(time.DateOnly), zones[j.OriginBookID])
		// 还没到岗的工作说明这个人马上要来上班。
		if err != nil || q.At.Before(start) {
			return false, err
		}
	}
	return true, nil
}
