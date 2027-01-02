// 本人今天有效的工作：按原账套日期裁剪，每类事实各查一次，未生效的安排不进入结果。
package directory

import (
	"fmt"
	"maps"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	k "go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	o "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffowner"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
	m "go-wind-admin/app/admin/service/internal/data/ent/hcmperterm"
	"go-wind-admin/app/admin/service/internal/orgclock"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// hired 入职日期优先用登记的真实日期，旧记录没有时用雇佣起始日。
func (w *profileWork) hired() string {
	if w.job.HiredOn != nil {
		return w.job.HiredOn.Format(time.DateOnly)
	}
	return w.job.ValidFrom.Format(time.DateOnly)
}

// covers 判断一段期间是否包含这份工作的今天，结束日当天不算在内。
func (w *profileWork) covers(from time.Time, until *time.Time) bool {
	return atDay(w.day, rosterSpan(from, until))
}

// employments 各地时区与 UTC 最多差一天，先放宽一天查出，再按账套日期裁剪。
func (r *profileLoad) employments() error {
	today := r.scope.At.UTC().Truncate(24 * time.Hour)
	rows, err := r.db.HcmPerEmployment.Query().Where(e.TenantID(r.tenant), e.PersonIDIn(r.people...), e.ValidFromLTE(today.AddDate(0, 0, 1)),
		e.Or(e.ValidUntilIsNil(), e.ValidUntilGT(today.AddDate(0, 0, -1)))).
		Select(e.FieldID, e.FieldTenantID, e.FieldOriginBookID, e.FieldEmploymentNo, e.FieldEmployerKey, e.FieldRelationKind,
			e.FieldValidFrom, e.FieldValidUntil, e.FieldHiredOn).All(r.ctx)
	if err != nil {
		return err
	}
	for _, j := range rows {
		r.works[j.ID] = &profileWork{job: j, relation: j.RelationKind}
	}
	return nil
}

// calendars 按每份工作的原账套时区确定今天，去掉今天不在雇佣期内的工作。
func (r *profileLoad) calendars() error {
	zones, err := r.zones()
	if err != nil {
		return err
	}
	// 账套缺失或时区无效时不能猜日期。
	for id, w := range r.works {
		if w.day, err = orgclock.Day(r.scope.At, zones[w.job.OriginBookID]); err != nil {
			return err
		}
		if !w.covers(w.job.ValidFrom, w.job.ValidUntil) {
			delete(r.works, id)
		}
	}
	return nil
}

// zones 一次取出各份工作原账套的时区。
func (r *profileLoad) zones() (map[int64]string, error) {
	var books []int64
	for _, w := range r.works {
		books = append(books, w.job.OriginBookID)
	}
	rows, err := r.db.HcmBook.Query().Where(k.TenantID(r.tenant), k.IDIn(books...)).Select(k.FieldID, k.FieldTimeZone).All(r.ctx)
	if err != nil {
		return nil, err
	}
	out := map[int64]string{}
	for _, row := range rows {
		out[row.ID] = row.TimeZone
	}
	return out, nil
}

// exits 过了最后工作日的工作立即不再显示，未到日期的安排不透露。
func (r *profileLoad) exits() error {
	jobs := map[int64]*ent.HcmPerEmployment{}
	for id, w := range r.works {
		jobs[id] = w.job
	}
	cuts, err := perstore.LoadExitSchedules(r.ctx, r.db, r.tenant, jobs)
	if err != nil {
		return err
	}
	for id, cut := range cuts {
		state, err := cut.At(r.scope.At)
		if err != nil {
			return err
		}
		if state.OffRoster {
			delete(r.works, id)
		}
	}
	return nil
}

// segments 只认今天有效的主岗，同一天有两个主岗说明数据有误，必须报冲突。
func (r *profileLoad) segments() error {
	rows, err := r.db.HcmPerSegment.Query().Where(s.TenantID(r.tenant), s.EmploymentIDIn(r.ids()...), s.Kind("PRIMARY"), s.ReplacedByIsNil()).
		Select(s.FieldID, s.FieldEmploymentID, s.FieldValidFrom, s.FieldValidUntil, s.FieldOrgID, s.FieldDepartmentID, s.FieldPositionKey, s.FieldSupervisorID).All(r.ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		w := r.works[row.EmploymentID]
		if !w.covers(row.ValidFrom, row.ValidUntil) {
			continue
		}
		if w.seg != nil {
			return roles.ErrConflict
		}
		w.seg = row
	}
	// 今天没有主岗的工作不显示，包括还没到岗的。
	maps.DeleteFunc(r.works, func(_ int64, w *profileWork) bool { return w.seg == nil })
	return nil
}

// terms 状态和用工类型各取今天有效的一条，用工类型没有变更过时沿用雇佣登记。
func (r *profileLoad) terms() error {
	rows, err := r.db.HcmPerTerm.Query().Where(m.TenantID(r.tenant), m.EmploymentIDIn(r.ids()...), m.AxisIn("STATUS", "RELATION"), m.ReplacedByIsNil()).
		Select(m.FieldID, m.FieldEmploymentID, m.FieldAxis, m.FieldValueKey, m.FieldValidFrom, m.FieldValidUntil).All(r.ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		w := r.works[row.EmploymentID]
		if !w.covers(row.ValidFrom, row.ValidUntil) {
			continue
		}
		if row.Axis == "STATUS" {
			w.status = row.ValueKey
		} else {
			w.relation = row.ValueKey
		}
	}
	return nil
}

// numbers 工号按这份工作的使用记录取，不读同表存放证件号的人员标识。
func (r *profileLoad) numbers() error {
	uses, err := r.db.HcmPerStaffUse.Query().Where(u.TenantID(r.tenant), u.EmploymentIDIn(r.ids()...), u.Role("WORK"), u.ReplacedByIsNil()).
		Select(u.FieldID, u.FieldEmploymentID, u.FieldCompanyKey, u.FieldOwnerID, u.FieldValidFrom, u.FieldValidUntil).All(r.ctx)
	if err != nil {
		return err
	}
	owners := map[int64]int64{}
	var ids []int64
	for _, row := range uses {
		// 公司不一致的记录不采用，避免把别家的工号带过来。
		w := r.works[valueOf(row.EmploymentID)]
		if row.CompanyKey == w.job.EmployerKey && w.covers(row.ValidFrom, row.ValidUntil) {
			owners[w.job.ID] = row.OwnerID
			ids = append(ids, row.OwnerID)
		}
	}
	return r.staffNumbers(owners, ids)
}

// staffNumbers 一次取出工号原文，没有登记的留空。
func (r *profileLoad) staffNumbers(owners map[int64]int64, ids []int64) error {
	rows, err := r.db.HcmPerStaffOwner.Query().Where(o.TenantID(r.tenant), o.IDIn(ids...)).
		Select(o.FieldID, o.FieldStaffNo).All(r.ctx)
	if err != nil {
		return err
	}
	numbers := map[int64]string{}
	for _, row := range rows {
		numbers[row.ID] = row.StaffNo
	}
	for id, owner := range owners {
		r.works[id].staffNo = numbers[owner]
	}
	return nil
}

// jobs 一次批量换成中文名称，没有有效工作时返回空列表。
func (r *profileLoad) jobs() ([]MyProfileJob, error) {
	works := r.sorted()
	out := make([]MyProfileJob, 0, len(works))
	if len(works) == 0 {
		return out, nil
	}
	q, err := r.nameBatch(works)
	if err != nil {
		return nil, err
	}
	names, err := data.LoadPersonnelNames(r.ctx, r.db, q)
	if err != nil {
		return nil, err
	}
	// 名称与工作等长同序，逐份写出。
	for n, w := range works {
		out = append(out, w.project(names[n]))
	}
	return out, nil
}

// nameBatch 公司、门店、部门和岗位名称全企业共用，任取一本账套即可一次查完。
func (r *profileLoad) nameBatch(works []*profileWork) (data.NameBatch, error) {
	q := data.NameBatch{Tenant: r.scope.Tenant, Book: works[0].job.OriginBookID}
	latest := ""
	for _, w := range works {
		latest = max(latest, w.day)
		q.Rows = append(q.Rows, data.NameKeys{Company: w.job.EmployerKey, Store: fmt.Sprint(w.seg.OrgID),
			Department: segmentDepartmentID(w.seg), Position: w.seg.PositionKey, Relation: w.relation})
	}
	// 各账套时区不同的时候按较晚的一天取名称，保持只查一次。
	day, err := time.Parse(time.DateOnly, latest)
	q.Day = day
	return q, err
}

// project 逐项写出白名单字段，旧任职没有登记部门时留空，不显示成名称缺失。
func (w *profileWork) project(n data.NameKeys) MyProfileJob {
	out := MyProfileJob{Company: n.Company, StaffNo: w.staffNo, Department: n.Department, Store: n.Store, Position: n.Position,
		Supervisor: w.supervisor, Relation: n.Relation, Status: dailyStatus(w.status), HiredOn: w.hired()}
	if w.seg.DepartmentID == nil {
		out.Department = ""
	}
	return out
}
