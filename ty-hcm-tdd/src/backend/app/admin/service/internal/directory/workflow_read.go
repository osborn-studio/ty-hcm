package directory

import (
	"encoding/json"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/app/admin/service/internal/flow"
)

// workData 为原单当前修订的完整办理依据。查询只投影获权字段。
type workData struct {
	Original            string        `json:",omitempty"` // 被编辑的原节点摘要
	ReturnedByException bool          // 是否异常退回，供下一修订交接核验
	Value               flow.Revision // 状态机的本人、受理与当前经办事实
	Form                *api.WorkForm // 固定表单
	Scope               uint32        // 提交时核对的稳定对象
	Evidence            string        // 附件摘要
	Approved            flow.Actor    // 最终实办人员
}

// ticket 读取同一账套的当前或历史修订，待办和指令通过原修订关联。
type ticket struct {
	*workSession
	workData
	ended     bool              // 原身份已获证据确认结束
	record    *ent.HcmCase      // 稳定原单
	row       *ent.HcmRevision  // 当前查看的修订
	tasks     []*ent.HcmTask    // 包含历史代次
	execution *ent.HcmExecution // 最终批准后才有
}

// caseRef 对象审计与执行回查采用同一个稳定前缀。
func caseRef(id int64) string { return fmt.Sprintf("case:%d", id) }

// tickets 单对象及工作台共用分批装载，禁止逐单访问数据库。
func (x *workSession) tickets(id int64) ([]*ticket, error) {
	a := x.Actor
	if x.me == nil {
		return nil, nil
	}
	query := x.Tx.HcmCase.Query().Where(hcmcase.TenantID(int64(a.TenantID)), hcmcase.BookID(a.BookID), hcmcase.BusinessCodeIn("CREATE", "MOVE", "UPDATE", "MERGE", "DISABLE"))
	if id > 0 {
		query.Where(hcmcase.ID(id))
	}
	rows, err := query.All(x.ctx)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return x.revisions(rows)
}

// join 不使用来自客户端的组织或角色字段做权限判断。
func (x *workSession) join(cases map[int64]*ent.HcmCase, rows []*ent.HcmRevision) ([]*ticket, error) {
	var out []*ticket
	lookup := map[int64]*ticket{}
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		t := &ticket{workSession: x, row: r, record: cases[r.CaseID]}
		if json.Unmarshal(r.Payload, &t.workData) != nil || !t.consistent() {
			return nil, ErrConflict
		}
		out = append(out, t)
		lookup[r.ID] = t
		ids = append(ids, r.ID)
	}
	if len(ids) == 0 {
		return out, nil
	}
	if err := x.attach(ids, lookup); err != nil {
		return nil, err
	}
	return out, x.markEnded(out)
}

// consistent 冗余状态不一致时禁止继续执行。
func (t *ticket) consistent() bool {
	r, v := t.row, t.Value
	return t.record != nil && t.Form.GetOrganization() != nil && t.record.BusinessCode == t.Form.Business && v.Number == r.RevisionNo && v.Version == r.Version &&
		v.State == r.ApprovalState && int64(v.Owner.MemberID) == r.OwnerMemberID && v.Owner.BindingID == r.OwnerBindingID && t.Scope != 0
}

// attach 批量取各次实办记录与执行回执。
func (x *workSession) attach(ids []int64, lookup map[int64]*ticket) error {
	a := x.Actor
	tasks, err := x.Tx.HcmTask.Query().Where(hcmtask.TenantID(int64(a.TenantID)), hcmtask.BookID(a.BookID), hcmtask.RevisionIDIn(ids...)).
		Order(ent.Asc(hcmtask.FieldID)).All(x.ctx)
	if err != nil {
		return err
	}
	for _, r := range tasks {
		t := lookup[r.RevisionID]
		t.tasks = append(t.tasks, r)
	}
	rows, err := x.Tx.HcmExecution.Query().Where(hcmexecution.TenantID(int64(a.TenantID)), hcmexecution.BookID(a.BookID), hcmexecution.RevisionIDIn(ids...)).All(x.ctx)
	if err != nil {
		return err
	}
	for _, r := range rows {
		lookup[r.RevisionID].execution = r
	}
	return nil
}

// find 旧修订只可查询，状态迁移必须锁定当前修订。
func (x *workSession) find(id int64, rev int32) (*ticket, []*ticket, error) {
	if id <= 0 || rev < 0 || x.me == nil {
		return nil, nil, ErrForbidden
	}
	all, err := x.tickets(id)
	if err != nil {
		return nil, nil, err
	}
	for _, t := range all {
		if rev == t.Value.Number || rev == 0 && t.current() {
			return t, all, nil
		}
	}
	return nil, nil, ErrForbidden
}

// current 指向最新修订。
func (t *ticket) current() bool { return t.record.CurrentNo == t.Value.Number }

// revisions 收集原单与历史版本。
func (x *workSession) revisions(rows []*ent.HcmCase) ([]*ticket, error) {
	a := x.Actor
	cases := map[int64]*ent.HcmCase{}
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		cases[r.ID] = r
		ids = append(ids, r.ID)
	}
	revisions, err := x.Tx.HcmRevision.Query().Where(hcmrevision.TenantID(int64(a.TenantID)), hcmrevision.BookID(a.BookID),
		hcmrevision.FormKey("org"), hcmrevision.CaseIDIn(ids...)).Order(ent.Desc(hcmrevision.FieldUpdatedAt), ent.Desc(hcmrevision.FieldID)).All(x.ctx)
	if err != nil {
		return nil, err
	}
	return x.join(cases, revisions)
}
