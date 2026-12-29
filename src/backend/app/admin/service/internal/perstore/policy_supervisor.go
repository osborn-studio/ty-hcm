// 上级选择只查核准名册和当日真实工作。发单、导入及执行重查都传业务日，不取账号所属岗位。
package perstore

import (
	"context"
	"fmt"
	"slices"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	org "go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	job "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	exit "go-wind-admin/app/admin/service/internal/data/ent/hcmperexitcurrent"
	person "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	post "go-wind-admin/app/admin/service/internal/data/ent/hcmperpostversion"
	seg "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	pos "go-wind-admin/app/admin/service/internal/data/ent/position"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/roles"
)

// Supervisor 原件中的上级事实必须整组冻结。四项不能从不同日期或不同任职拼接。
type Supervisor struct {
	Person     int64 // 自然人档案
	Employment int64 // 实际工作
	Segment    int64 // 当期任职段
	Post       int64 // 该段对应岗位版
}

// SupervisorRequest Units 只取授权会话已核定范围。空选择请求唯一建议，非空选择必须整组核实。
type SupervisorRequest struct {
	Post    int64      // 本人岗位版
	Subject int64      // 本人，未建档可空
	Units   []int64    // 当日有权选择的组织
	Choice  Supervisor // 人工选定或旧单据冻结值
}

// SupervisorAt 未手选时从上级岗位查候选，多人、缺岗、无人都不得自动提交。
func (q Lookup) SupervisorAt(ctx context.Context, db *ent.Client, r SupervisorRequest) (Supervisor, error) {
	if db == nil || q.Tenant < 1 || q.Book < 1 || q.Day.IsZero() || r.Post < 1 || len(r.Units) == 0 {
		return Supervisor{}, roles.ErrInvalid
	}
	source, err := q.currentRoster(db).Where(post.ID(r.Post)).Only(ctx)
	if err != nil {
		return Supervisor{}, err
	}
	if fmt.Sprint(source.OrgID) != q.Store || !slices.Contains(r.Units, source.OrgID) {
		return Supervisor{}, roles.ErrForbidden
	}
	// 没有默认上级时，允许人事从有权且有效的任职手选。
	target, err := q.managerPost(ctx, q.currentRoster(db), source, r)
	if err != nil {
		return Supervisor{}, err
	}
	return q.pickManager(ctx, db, target, r)
}

// currentRoster 岗位、组织和政策均按原版本核实。账号当前岗位不参与推导。
func (q Lookup) currentRoster(db *ent.Client) *ent.HcmPerPostVersionQuery {
	policies := p.And(p.TenantID(q.Tenant), p.Kind("APPROVAL"), p.State("CONFIRMED"),
		p.ValidFromLTE(q.Day), p.Or(p.ValidUntilIsNil(), p.ValidUntilGT(q.Day)))
	units := org.And(org.TenantID(q.Tenant), org.Status("ON"), org.ValidFromLTE(q.Day),
		org.Or(org.ValidUntilIsNil(), org.ValidUntilGT(q.Day)))
	// 失效或已替代的历史名册不能重新签发。
	return db.HcmPerPostVersion.Query().Where(post.TenantID(q.Tenant), post.BookID(q.Book), post.ReplacedByIsNil(), post.ValidFromLTE(q.Day),
		post.Or(post.ValidUntilIsNil(), post.ValidUntilGT(q.Day)), func(s *sql.Selector) {
			s.Where(sql.In(s.C(post.FieldPolicyID), eligible(p.Table, p.FieldID, policies)))
			s.Where(sql.In(s.C(post.FieldOrgVersionID), eligible(org.Table, org.FieldID, units)))
		}).Order(ent.Asc(post.FieldID)).ForShare()
}

// managerPost 每个手选岗位也须属于授权公司、雇主、账套及组织。
func (q Lookup) managerPost(ctx context.Context, rows *ent.HcmPerPostVersionQuery, v *ent.HcmPerPostVersion, r SupervisorRequest) (*ent.HcmPerPostVersion, error) {
	rows.Where(post.CompanyKey(v.CompanyKey), post.EmployerKey(v.EmployerKey), post.OrgIDIn(r.Units...))
	if r.Choice != (Supervisor{}) {
		rows.Where(post.ID(r.Choice.Post))
	} else {
		if v.ReportsTo == nil {
			return nil, roles.ErrConflict
		}
		rows.Where(post.PositionKey(*v.ReportsTo))
	}
	return rows.Limit(2).Only(ctx)
}

// pickManager 只在任职工作未截止且人员未归并时交付，不能截断多人后擅自默认。
func (q Lookup) pickManager(ctx context.Context, db *ent.Client, v *ent.HcmPerPostVersion, r SupervisorRequest) (Supervisor, error) {
	ok, err := db.Position.Query().Where(pos.TenantID(uint32(q.Tenant)), pos.ID(uint32(v.PositionID)), pos.OrgUnitID(uint32(v.DepartmentID)),
		pos.StatusEQ(pos.StatusOn), pos.DeletedAtIsNil(), pos.Code(v.PositionKey)).Exist(ctx)
	if err != nil {
		return Supervisor{}, err
	}
	if !ok {
		return Supervisor{}, roles.ErrConflict
	}
	// 先按真实岗位和任职段组合取人。
	rows, err := q.managerJobs(db, v, r).Order(ent.Asc(job.FieldID)).Limit(2).ForShare().All(ctx)
	if err != nil {
		return Supervisor{}, err
	}
	if len(rows) != 1 {
		return Supervisor{}, roles.ErrConflict
	}
	return q.freezeSupervisor(ctx, db, v, rows[0])
}

// managerJobs 人员、雇佣、离职截止与任职段取交集，手选不得替换其中任一原号。
func (q Lookup) managerJobs(db *ent.Client, v *ent.HcmPerPostVersion, r SupervisorRequest) *ent.HcmPerEmploymentQuery {
	work := q.managerSegment(v)
	rows := q.eligibleJobs(db, v.EmployerKey, r.Subject)
	// 指定时必须按本人和原任职段重新核实。
	if r.Choice != (Supervisor{}) {
		rows.Where(job.ID(r.Choice.Employment), job.PersonID(r.Choice.Person))
		work = seg.And(work, seg.ID(r.Choice.Segment))
	}
	return rows.Where(func(s *sql.Selector) {
		s.Where(sql.In(s.C(job.FieldID), eligible(seg.Table, seg.FieldEmploymentID, work)))
	})
}

// eligibleJobs 选岗和发单共用工作有效期、档案状态与有效离职截止。
func (q Lookup) eligibleJobs(db *ent.Client, company string, subject int64) *ent.HcmPerEmploymentQuery {
	rows := db.HcmPerEmployment.Query().Where(job.TenantID(q.Tenant), job.EmployerKey(company), job.PersonIDNEQ(subject),
		job.ValidFromLTE(q.Day), job.Or(job.ValidUntilIsNil(), job.ValidUntilGT(q.Day)))
	// 有效离职截止优先于尚未推进的任职状态。
	return rows.Where(func(s *sql.Selector) {

		s.Where(sql.In(s.C(job.FieldPersonID), eligible(person.Table, person.FieldID, person.And(person.TenantID(q.Tenant), person.State("ACTIVE"), person.CanonicalIDIsNil()))))
		s.Where(sql.NotIn(s.C(job.FieldID), eligible(exit.Table, exit.FieldEmploymentID, exit.And(exit.TenantID(q.Tenant), exit.ClosedAtIsNil(), exit.LastDayLT(q.Day)))))
	})
}

// eligible 用 Ent 生成的列和谓词构造子查询，避免按人逐一加载任职。
func eligible[P ~func(*sql.Selector)](table, field string, filter P) *sql.Selector {
	s := sql.Select(field).From(sql.Table(table))
	filter(s)
	return s
}

// managerSegment 不借用其他工作地、组织或已替代的任职。
func (q Lookup) managerSegment(v *ent.HcmPerPostVersion) predicate.HcmPerSegment {
	return seg.And(seg.TenantID(q.Tenant), seg.OrgID(v.OrgID), seg.PositionKey(v.PositionKey), seg.WorksiteKey(v.LocationKey),
		seg.ValidFromLTE(q.Day), seg.Or(seg.ValidUntilIsNil(), seg.ValidUntilGT(q.Day)), seg.ReplacedByIsNil())
}

// freezeSupervisor 当日工作仍须有唯一选中的原段，后续核实原号时不得改挂。
func (q Lookup) freezeSupervisor(ctx context.Context, db *ent.Client, v *ent.HcmPerPostVersion, w *ent.HcmPerEmployment) (Supervisor, error) {
	id, err := db.HcmPerSegment.Query().Where(q.managerSegment(v), seg.EmploymentID(w.ID)).ForShare().OnlyID(ctx)
	if err != nil {
		return Supervisor{}, err
	}
	return Supervisor{Person: w.PersonID, Employment: w.ID, Segment: id, Post: v.ID}, nil
}
