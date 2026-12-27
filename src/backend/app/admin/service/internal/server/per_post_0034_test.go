// 使用实际人员工作、核准岗位版本及独立账号锁内核对用工安排。
package server_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0034Position HR 只能从有效范围选择上级，客户端不得伪造部门、工作地和候选。
func TestPER0034Position(t *testing.T) {
	a := onboardSetup(t)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	day, err := time.Parse(time.DateOnly, time.Now().UTC().Format(time.DateOnly))
	ensure(t, err)
	priorRosterSample(t, a, day)
	catalog0032(t, db, 4001, day)
	p := db.HcmPerPerson.Query().OnlyX(ctx)
	post := db.HcmPerPostVersion.Query().OnlyX(ctx)
	q := data.IssuePosition{Tenant: 1, Book: a.book.ID, Store: 4001, Post: post.ID, Subject: "new-subject"}
	terms := per.IssueTerms{PayGroup: "month", Currency: "CNY", Unit: "元/月", NoTrial: true, Capacity: "COUNT", Eligible: []string{p.PersonKey}, Suggested: []string{p.PersonKey}}
	terms.Arrangement = per.EntryArrangement{Company: "co1", Store: "4001", Position: "post1", Department: "fake", Location: "fake", Relation: "FULL_TIME", PayAmount: "1.50", Start: day.Format(time.DateOnly), Supervisor: p.PersonKey}
	issuePosition0034(t, linkSession(ctx, db), q, terms)
}

// issuePosition0034 在同一企业锁内按不同有效范围与日期核准，不创建任何发号和席位。
func issuePosition0034(t *testing.T, w linkWorker, q data.IssuePosition, terms per.IssueTerms) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	ensure(t, w.operate(ctx, func(c context.Context, tx *ent.Tx) error {
		if _, err := q.Arrange(c, tx, terms); !errors.Is(err, orgfacts.ErrMissing) {
			t.Fatal("自报候选绕过授权", err)
		}
		q.Segments = []int64{tx.HcmPerSegment.Query().OnlyIDX(c)}
		v, err := q.Arrange(c, tx, terms)
		if err != nil || v.Department != "4001" || v.Location != "S1" || v.Supervisor != terms.Arrangement.Supervisor {
			t.Fatal("岗位带出错误", err)
		}
		rejectPosition0034(t, positionProbe0034{ctx: c, tx: tx, q: q, terms: terms}, v.Supervisor)
		return nil
	}))
}

// positionProbe0034 岗位负例沿用正例相同的锁和安排。
type positionProbe0034 struct {
	ctx   context.Context    // 本次请求
	tx    *ent.Tx            // 已获锁事务
	q     data.IssuePosition // 受控岗位范围
	terms per.IssueTerms     // 经办选择的安排
}

// rejectPosition0034 在同一事务用已选上级和过早业务日检查两类不合法选择。
func rejectPosition0034(t *testing.T, s positionProbe0034, supervisor string) {
	t.Helper()
	c, tx, q, terms := s.ctx, s.tx, s.q, s.terms
	q.Subject = supervisor
	if _, err := q.Arrange(c, tx, terms); !errors.Is(err, orgfacts.ErrMissing) {
		t.Fatal("员工不能作为自己的上级")
	}
	q.Subject = "new-subject"
	terms.Arrangement.Start = "2020-01-01"
	if _, err := q.Arrange(c, tx, terms); !errors.Is(err, orgfacts.ErrMissing) {
		t.Fatal("不能沿用未生效岗位")
	}

}
