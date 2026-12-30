// 从冻结申请和同一工作原段还原变动前后，金额不经过该投影。
package directory

import (
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmperterm"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"maps"
	"time"
)

// comparison 本次事务内的只读数据。
type comparison struct {
	handling        bool                       // 仅已核实原单编辑权的经办人
	submission      int64                      // 关联单在原离职单登记的申请命令
	job             *ent.HcmPerEmployment      // 已授权工作
	*approvalTicket                            // 已核待办
	doc             *ent.HcmPerDocket          // 当前办理登记
	out             *api.PersonnelCompareReply // 接口结果
	detail          *api.PersonnelComparison   // 终审专用内容
	fields          perstore.FieldVersions     // 本次涉及的各公司资料版
	base            per.FieldMatrix            // 原店资料权限
	day             string                     // 观察原工作的日期
	segments        []*ent.HcmPerSegment       // 该工作的原始岗位
	primary         *ent.HcmPerSegment         // 观察日主职
	posts           []*comparePost             // 获授权的逐岗期间
}

// compareFinal 只开放已有办理登记的正式申请。
func (t *approvalTicket) compareFinal() (*api.PersonnelCompareReply, error) {
	d := t.owners.docket
	if !t.matchesDocket(d) || t.pool.docket.ID != d.ID || t.pool.docket.Version != d.Version {
		return nil, ErrConflict
	}
	c := &comparison{approvalTicket: t, doc: d, detail: &api.PersonnelComparison{}}
	c.out = &api.PersonnelCompareReply{Comparison: c.detail}
	// 各种申请只读本次办理所需资料。
	if err := c.loadFields(); err != nil {
		return nil, err
	}
	if err := c.project(); err != nil {
		return nil, err
	}
	if err := c.approvalExemption(); err != nil {
		return nil, err
	}
	if err := c.history(); err != nil {
		return nil, err
	}
	return c.finishComparison()
}

// finishComparison 复提交提示和后续按钮只向当前审批人开放。
func (c *comparison) finishComparison() (*api.PersonnelCompareReply, error) {
	if err := c.submittedChanges(); err != nil {
		return nil, err
	}
	var item api.WorkItem
	c.poolActions(&item)
	c.detail.Actions, c.detail.Generation = item.Actions, c.Value.Generation
	return c.out, nil
}

// loadFields 一次读完所有办理范围，各项分店裁剪。
func (c *comparison) loadFields() error {
	companies, err := c.docketCompanies(c.doc)
	if err != nil {
		return err
	}
	companies = c.relatedCompanies(companies)
	c.fields, err = perstore.LoadFieldVersions(c.ctx, c.Tx.Client(), c.row.TenantID, companies)
	if err != nil {
		return err
	}
	// 当前店缺配置不回退默认矩阵。
	f, ok := c.fields.Resolve(c.doc.CompanyKey, c.doc.OrgID)
	if !ok {
		return ErrForbidden
	}
	c.base = f.Matrix
	return nil
}

// duty 草稿不可借用终审的字段权限。
func (c *comparison) duty() string {
	if c.handling {
		return "handle"
	}
	return "approvalView"
}

// allows 原店和调入店各按本次实际职责授权。
func (c *comparison) allows(key string) bool { return c.base.Allows(c.duty(), key, false) }

// project 只投影当前步骤所需的对应单种。
func (c *comparison) project() error {
	switch {
	case c.doc.Kind == "ENTRY":
		return c.entryComparison()
	case c.doc.Kind == "IDENTITY" && c.body.Profile != nil:
		return c.profileComparison(c.body.Profile)
	case c.doc.Kind == "ENTRY_DATE":
		return c.dateComparison()
	case c.doc.Kind == "RESOLUTION" && c.body.Pair != nil && c.body.Term != nil:
		return c.pairDetails()
	case c.row.FormKey == "exit" && c.body.Term != nil:
		return c.exitDetails()
	}
	return c.workChange()
}

// workChange 仅冻结的工作异动可展示前后岗位。
func (c *comparison) workChange() error {
	if c.doc.Kind != "MOVE" || c.body.Term == nil {
		return ErrForbidden
	}
	// 只沿原单指定的工作取数。
	p := c.body.Term
	c.day, c.detail.Kind = p.Day, p.Axis
	c.detail.MoveType = compareText(c.body.moveLabel())
	if err := c.readWork(); err != nil {
		return err
	}
	if err := c.moveDetails(); err != nil {
		return err
	}
	return c.finishPosts()
}

// readWork 绑定工作、本人和实际主职，不能借人事单查询其它工作。
func (c *comparison) readWork() error {
	id := valueOf(c.doc.EmploymentID)
	people, err := loadWorkNumbers(c.ctx, c.Tx.Client(), c.row.TenantID, []int64{id})
	if err != nil {
		return err
	}
	w := people[id]
	if w == nil || w.root == nil || w.root.PersonKey != c.partyRoot(c.doc.SubjectKey) || w.job.EmploymentNo != c.body.Term.Job || w.job.EmployerKey != c.doc.CompanyKey {
		return ErrConflict
	}
	// 关联字段不得跨工作复用。
	c.job = w.job
	c.personFields(w)
	if err := c.loadSegments(id); err != nil {
		return err
	}
	return c.arrangement(w.job)
}

// personFields 仅投影本次审批所需工号。
func (c *comparison) personFields(w *workNumbers) {
	if c.allows("name") {
		c.out.Name = &w.root.DisplayName
	}
	if c.allows("staffNo") {
		no, _ := w.at(c.day)
		c.out.StaffNo = compareText(no)
	}
	if c.allows("date") {
		c.out.Date = &c.day
	}
}

// loadSegments 固定批次，先确定当前主岗，具体副岗再按冻结范围选择。
func (c *comparison) loadSegments(id int64) error {
	rows, err := c.Tx.HcmPerSegment.Query().Where(s.TenantID(c.row.TenantID), s.EmploymentID(id), s.ReplacedByIsNil()).Order(ent.Asc(s.FieldID)).All(c.ctx)
	if err != nil {
		return err
	}
	// 主职必须唯一且位于核准的原店。
	c.segments = rows
	for _, r := range rows {
		if r.Kind == "PRIMARY" && atDay(c.beforeMoveDay(), rosterSpan(r.ValidFrom, r.ValidUntil)) {
			if c.primary != nil || r.OrgID != c.doc.OrgID {
				return ErrConflict
			}
			c.primary = r
		}
	}
	if c.primary == nil {
		return ErrConflict
	}
	return nil
}

// arrangement 只取当日正式属性，不读待遇密文或工资依据。
func (c *comparison) arrangement(j *ent.HcmPerEmployment) error {
	day, err := time.Parse(time.DateOnly, c.beforeMoveDay())
	if err != nil {
		return ErrConflict
	}
	rows, err := c.Tx.HcmPerTerm.Query().Where(h.TenantID(j.TenantID), h.EmploymentID(j.ID), h.AxisIn("RELATION", "STATUS", "GRADE"), h.ReplacedByIsNil(), h.ValidFromLTE(day), h.Or(h.ValidUntilIsNil(), h.ValidUntilGT(day))).All(c.ctx)
	if err != nil {
		return err
	}
	// 读取适用的用工类型、状态及职级。
	b := c.primary
	keys := data.NameKeys{Company: j.EmployerKey, Store: fmt.Sprint(b.OrgID), Department: fmt.Sprint(valueOf(b.DepartmentID)), Position: b.PositionKey, PayGroup: b.PayGroup, Worksite: b.WorksiteKey, Relation: j.RelationKind}
	for _, r := range rows {
		if r.Axis == "RELATION" {
			keys.Relation = r.ValueKey
		}
	}
	if err = c.arrangementLabels(keys); err != nil {
		return err
	}
	c.attributes(rows)
	return nil
}

// arrangementLabels 两侧在业务日查同一批中文名，互不沿用权限。
func (c *comparison) arrangementLabels(before data.NameKeys) error {
	target := c.body.Term.Target
	names, err := c.compareLabels(c.day, c.arrangementKeys(before))
	if err != nil {
		return err
	}
	// 未指定新岗时保持同一份已授权安排。
	c.detail.Before = c.compareArrangement(c.base, names[0])
	c.out.Position = compareText(c.detail.Before["position"])
	c.detail.After = maps.Clone(c.detail.Before)
	if target == nil {
		c.relationLabels(names)
		return nil
	}
	// 调入信息按目标店单独裁剪。
	v, ok := c.fields.Resolve(target.Company, numericStore(target.Store))
	if !ok {
		return ErrForbidden
	}
	c.detail.After = c.compareArrangement(v.Matrix, names[1])
	return nil
}

// arrangementKeys 分别保留调动和兼岗选择的接收部门。
func (c *comparison) arrangementKeys(before data.NameKeys) []data.NameKeys {
	keys := []data.NameKeys{before}
	if c.body.Term.Axis == "RELATION" && c.body.Term.Target == nil {
		group := before.PayGroup
		if r := c.body.Payroll; r != nil {
			group = r.Group
		}
		return append(keys, data.NameKeys{Company: before.Company, Store: before.Store, PayGroup: group, Relation: c.body.Term.Value})
	}
	// 调店目标的部门来自原申请选择，兼岗则取原分派部门。
	target := c.body.Term.Target
	if target != nil {
		dept := c.body.AssignmentDept
		if c.body.Selection != nil {
			dept = c.body.Selection.Department
		}
		keys = append(keys, data.NameKeys{Company: target.Company, Store: target.Store, Department: dept, Position: target.Position, PayGroup: target.PayGroup, Worksite: target.Worksite, Relation: target.Relation})
	}
	return keys
}

// numericStore 非规范门店键不得映射到其它组织。
func numericStore(store string) int64 {
	id, err := per.RecordID(store)
	if err != nil || fmt.Sprint(id) != store {
		return -1
	}
	return id
}

// compareArrangement 仅获权项目出现在返回对象，工作地点跟随门店。
func (c *comparison) compareArrangement(m per.FieldMatrix, n data.NameKeys) map[string]string {
	out := map[string]string{"company": n.Company, "store": n.Store, "position": n.Position, "department": n.Department, "payGroup": n.PayGroup, "relation": n.Relation}
	maps.DeleteFunc(out, func(k, _ string) bool { return !m.Allows(c.duty(), k, false) })
	if m.Allows(c.duty(), "store", false) {
		out["worksite"] = n.Worksite
	}
	return out
}

// attributes 状态和职级只在相应变动中追加，不将待遇引用误作新值。
func (c *comparison) attributes(rows []*ent.HcmPerTerm) {
	p := c.body.Term
	if (p.Axis == "STATUS" || p.Axis == "GRADE") && c.allows("status") {
		key := map[string]string{"STATUS": "status", "GRADE": "grade"}[p.Axis]
		for _, r := range rows {
			if r.Axis == p.Axis {
				c.detail.Before[key] = r.ValueKey
			}
		}
		c.detail.After[key] = p.Value
	}
	// 金额查询单独按原薪资权限核验。
	if c.changesAmount() && c.allows("salary") && c.allows("history.salary") {
		yes := true
		c.detail.PayComparison = &yes
	}
}

// compareText 未填值和未授权值均不输出空字符串。
func compareText(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

// relationLabels 同岗变更逐项应用工资组与用工类型的现行字段许可。
func (c *comparison) relationLabels(names []data.NameKeys) {
	if len(names) > 1 && c.body.Payroll != nil && c.allows("payGroup") {
		c.detail.After["payGroup"] = names[1].PayGroup
	}
	if len(names) > 1 && c.allows("relation") {
		c.detail.After["relation"] = names[1].Relation
	}

}

// beforeMoveDay 换岗或改类型生效后原段已在前一日结束，回看原安排不能误用新岗。
func (c *comparison) beforeMoveDay() string {
	if c.doc.Kind != "MOVE" || c.execution == nil || c.execution.State != "APPLIED" {
		return c.day
	}
	switch c.body.Term.Axis {
	case "TRANSFER", "RELATION", "GRADE", "STATUS":
		return lastDayOf(c.day)
	}
	return c.day
}
