// 同一待核批次按工作原账套业务日确定主职及截止范围。
package directory

import (
	"fmt"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data"
	z "go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperexitcurrent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"time"
)

// cardJobRow 仅保留业务日和核验工作所需的列。
type cardJobRow struct {
	Name    string     // 当前在职员工姓名，仅在核卡来源有效后可见
	Root    int64      // 人员根
	Subject string     // 原申请自然人
	Work    int64      // 工作
	Book    int64      // 原账套
	Zone    string     // 业务时区
	Company string     // 雇主
	Start   time.Time  // 工作起日
	End     *time.Time // 工作结束界
	Last    *time.Time // 已批准的离职日
	Store   int64      // 主职店
	First   time.Time  // 主职开始
	Until   *time.Time // 主职结束界
}

// joinCardJobs 同时取齐人员及其已归并档案的主职，跨公司在职集合变化不能继续核对。
func joinCardJobs(q *sql.Selector) {
	person, job, book := sql.Table(a.Table).As("origin_employee"), sql.Table(j.Table), sql.Table(z.Table)
	cut, post := sql.Table(e.Table), sql.Table(s.Table)
	q.Join(person).OnP(sql.Or(sql.ColumnsEQ(person.C(a.FieldID), q.C(a.FieldID)), sql.ColumnsEQ(person.C(a.FieldCanonicalID), q.C(a.FieldID)))).On(q.C(a.FieldTenantID), person.C(a.FieldTenantID))
	q.Join(job).On(person.C(a.FieldID), job.C(j.FieldPersonID)).On(q.C(a.FieldTenantID), job.C(j.FieldTenantID))
	q.Join(book).On(job.C(j.FieldOriginBookID), book.C(z.FieldID)).On(q.C(a.FieldTenantID), book.C(z.FieldTenantID))
	// 最后工作日含当天，不能只依赖后台的收权时刻。
	q.LeftJoin(cut).On(job.C(j.FieldID), cut.C(e.FieldEmploymentID)).On(job.C(j.FieldOriginBookID), cut.C(e.FieldBookID)).OnP(sql.IsNull(cut.C(e.FieldClosedAt)))
	q.Join(post).On(job.C(j.FieldID), post.C(s.FieldEmploymentID)).On(q.C(a.FieldTenantID), post.C(s.FieldTenantID))
	q.Where(sql.And(sql.EQ(post.C(s.FieldKind), "PRIMARY"), sql.IsNull(post.C(s.FieldReplacedBy))))
	q.Select().AppendSelectAs(q.C(a.FieldDisplayName), "name").AppendSelectAs(q.C(a.FieldID), "root").AppendSelectAs(q.C(a.FieldPersonKey), "subject").AppendSelectAs(job.C(j.FieldID), "work")
	q.AppendSelectAs(book.C(z.FieldID), "book").AppendSelectAs(book.C(z.FieldTimeZone), "zone").AppendSelectAs(job.C(j.FieldEmployerKey), "company")
	q.AppendSelectAs(job.C(j.FieldValidFrom), "start").AppendSelectAs(job.C(j.FieldValidUntil), "end").AppendSelectAs(cut.C(e.FieldLastDay), "last")
	q.AppendSelectAs(post.C(s.FieldOrgID), "store").AppendSelectAs(post.C(s.FieldValidFrom), "first").AppendSelectAs(post.C(s.FieldValidUntil), "until")
	q.OrderBy(job.C(j.FieldID))
}

// cardJobs 一批读取完整工作集合，工作顺序与换卡提交一致。
func (b *cardBatch) cardJobs(ids []int64) (map[int64][]ProfileWork, error) {
	var rows []cardJobRow
	err := b.x.Tx.HcmPerPerson.Query().Where(a.TenantID(int64(b.x.Actor.TenantID)), a.IDIn(ids...), a.CanonicalIDIsNil(), a.State("ACTIVE")).Modify(joinCardJobs).Scan(b.x.ctx, &rows)
	if err != nil {
		return nil, err
	}
	jobs := map[int64][]ProfileWork{}
	b.subjects = map[int64]string{}
	b.names = map[int64]string{}
	// 只有业务日有效的主职才有核卡门店。
	for _, row := range rows {
		if !row.active(b.x.Now) {
			continue
		}
		store := fmt.Sprint(row.Store)
		use := data.ProfileUse{Work: row.Work, Book: row.Book, Company: row.Company}
		b.subjects[row.Root], b.names[row.Root] = row.Subject, row.Name
		jobs[row.Root] = append(jobs[row.Root], ProfileWork{Use: use, Store: store, Object: b.profileObject(store)})
	}
	return jobs, nil
}

// active 按原账套日期和半开期间判定核对范围。
func (r cardJobRow) active(now time.Time) bool {
	loc, err := time.LoadLocation(r.Zone)
	if err != nil {
		return false
	}
	day := now.In(loc).Format(time.DateOnly)
	if r.Start.Format(time.DateOnly) > day || r.End != nil && day >= r.End.Format(time.DateOnly) || r.Last != nil && day > r.Last.Format(time.DateOnly) {
		return false
	}
	return r.First.Format(time.DateOnly) <= day && (r.Until == nil || day < r.Until.Format(time.DateOnly))
}
