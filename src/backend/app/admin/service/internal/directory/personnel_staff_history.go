// 锁内由未替代的工作、人员根、原始号主及工作主号重建目标公司的号史。
package directory

import (
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	i "go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	o "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffowner"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// staffSource 只在本次受理或生效事务内使用，不能从用户指定原工号。
type staffSource struct {
	*approvalTicket
	q        *perstore.StaffLookup           // 当前目标公司
	people   []int64                         // 原根及合并记录
	subjects []string                        // 历次核准的稳定键
	jobs     []*ent.HcmPerEmployment         // 当期及历史工作
	owners   map[int64]*ent.HcmPerStaffOwner // 原始号主
}

// staffHistory 缺历史时不能用零条可见行代替完整核验。
func (t *approvalTicket) staffHistory(n *data.NumberRequest, d *ent.HcmPerDocket) error {
	src := staffSource{approvalTicket: t, q: &n.Lookup, subjects: []string{d.SubjectKey}}
	if err := src.identities(d); err != nil {
		return err
	}
	if err := src.history(); err != nil {
		return err
	}
	n.Lookup.Complete = true
	return nil
}

// identities 核准本人未建档时也要防止错发到已经存在的正式人员。
func (x *staffSource) identities(d *ent.HcmPerDocket) error {
	q := x.Tx.HcmPerPerson.Query().Where(p.TenantID(d.TenantID))
	if d.PersonID == nil {
		exists, err := q.Where(p.PersonKey(d.SubjectKey)).Exist(x.ctx)
		if err == nil && exists {
			return ErrConflict
		}
		return err
	}
	// 企业内原键和当前根必须经同一人员核实。
	rows, err := q.Where(p.Or(p.ID(*d.PersonID), p.CanonicalID(*d.PersonID))).ForShare().All(x.ctx)
	if err != nil {
		return err
	}
	return x.collectRoots(rows, *d.PersonID)
}

// collectRoots 只有当前有效根可以承接历史号，合并前各键仍参与追溯。
func (x *staffSource) collectRoots(rows []*ent.HcmPerPerson, person int64) error {
	found := false
	for _, r := range rows {
		if r.ID == person && r.State == "ACTIVE" && r.CanonicalID == nil {
			x.q.Root, found = r.PersonKey, true
		}
		x.people = append(x.people, r.ID)
		x.subjects = append(x.subjects, r.PersonKey)
	}
	if !found {
		return ErrConflict
	}
	return nil
}

// history 有保留号或旧标识但无可核工作时必须先补原册。
func (x *staffSource) history() error {
	q := x.q
	owners, err := x.Tx.HcmPerStaffOwner.Query().Where(o.TenantID(q.TenantID), o.CompanyKey(q.Company), o.SubjectKeyIn(x.subjects...)).ForShare().All(x.ctx)
	if err != nil {
		return err
	}
	x.owners = map[int64]*ent.HcmPerStaffOwner{}
	for _, row := range owners {
		x.owners[row.ID] = row
	}
	// 全部工作都在目标公司及同一企业范围。
	x.jobs, err = x.Tx.HcmPerEmployment.Query().Where(e.TenantID(q.TenantID), e.EmployerKey(q.Company), e.PersonIDIn(x.people...)).ForShare().All(x.ctx)
	if err != nil {
		return err
	}
	if len(x.jobs) == 0 {
		return x.noHistory()
	}
	return x.rehire()
}

// rehire 有历史工作的返聘先核覆盖范围，再核每份原号用途。
func (x *staffSource) rehire() error {
	x.q.Rehire = true
	if err := x.permissions(); err != nil {
		return err
	}
	return x.uses()
}

// noHistory 无系统内工作时，只有可追溯到原双人核对的旧册可沿用。
func (x *staffSource) noHistory() error {
	q := x.q
	ids, err := x.Tx.HcmPerIdentifier.Query().Where(i.TenantID(q.TenantID), i.PersonIDIn(x.people...), i.Namespace(q.Company), i.Kind("STAFF"), i.ReplacedByIsNil()).Select(i.FieldValueKey).Strings(x.ctx)
	if err != nil {
		return err
	}
	if len(x.owners) == 0 && len(ids) == 0 {
		return nil
	}
	if len(ids) != 0 {
		return ErrConflict
	}
	// 原主管已核实的两份签字仅供沿用判断，审批不返回旧册明细。
	history, err := data.RosterHistory(x.ctx, x.Tx, x.owners, q.Root)
	if err != nil {
		return err
	}
	q.History, q.Rehire, q.CanRead = history, true, true
	return nil
}

// permissions 用原经办当前的名册授权及字段矩阵逐份检查历史主岗，不向受理人披露隐藏履历。
func (x *staffSource) permissions() error {
	ids := make([]int64, 0, len(x.jobs))
	for _, j := range x.jobs {
		ids = append(ids, j.ID)
	}
	rows, err := x.Tx.HcmPerSegment.Query().Where(s.TenantID(x.q.TenantID), s.EmploymentIDIn(ids...), s.Kind("PRIMARY"), s.ReplacedByIsNil()).ForShare().All(x.ctx)
	if err != nil {
		return err
	}
	matrix, err := perstore.LoadFieldVersions(x.ctx, x.Tx.Client(), x.q.TenantID, []string{x.q.Company})
	if err != nil {
		return err
	}
	return x.readableHistory(rows, matrix)
}

// readableHistory 必须逐份覆盖曾任职的实际门店，不能借调入资格反查旧店。
func (x *staffSource) readableHistory(rows []*ent.HcmPerSegment, matrix perstore.FieldVersions) error {
	seen := map[int64]bool{}
	for _, row := range rows {
		if !x.canRead(row, matrix) {
			return ErrForbidden
		}
		seen[row.EmploymentID] = true
	}
	x.q.CanRead = len(seen) == len(x.jobs)
	return nil
}

// canRead 无独立授权不得读取历史任职。受理后复核原经办人现时资格。
func (x *staffSource) canRead(row *ent.HcmPerSegment, matrix perstore.FieldVersions) bool {
	handler, active := x.currentHandler()
	if !active {
		return false
	}
	m := x.team.Members[handler.MemberID]
	v, ok := matrix.Resolve(x.q.Company, row.OrgID)
	if m == nil || !ok || row.OriginBookID != x.row.BookID {
		return false
	}
	return x.rosterAccess(m, row, v)
}

// rosterAccess 以历史段当时的业务日和本次经办的单一授权限定原号范围。
func (x *staffSource) rosterAccess(m *scopeproof.Colleague, row *ent.HcmPerSegment, v perstore.FieldVersion) bool {
	q := policy.Request{Tenant: x.q.TenantID, Book: x.row.BookID, Member: int64(m.MembershipID), At: x.Now, Date: row.ValidFrom.Format(time.DateOnly), Actor: m.Person}
	items := personnelItems(x.team.Catalog)
	read := personnelRead{q: q, cat: x.team.Catalog}
	for _, r := range m.Rows {
		if r.Kind != "STORE" || r.Key != fmt.Sprint(row.OrgID) || r.Group != "" && r.Group != row.PayGroup {
			continue
		}
		a, granted := read.rosterPermit(r, items[r.ItemID], "EXITED")
		if granted && rosterReader(a.Action) && a.limitFields(x.q.Company, v).allowed(q) {
			return true
		}
	}
	return false
}

// uses 每份原工作有唯一连续主号。尚未核对的空档或别号不能作为公司主号。
func (x *staffSource) uses() error {
	q := x.q
	rows, err := x.Tx.HcmPerStaffUse.Query().Where(u.TenantID(q.TenantID), u.CompanyKey(q.Company), u.PersonIDIn(x.people...), u.Role("WORK"), u.ReplacedByIsNil()).ForShare().All(x.ctx)
	if err != nil {
		return err
	}
	uses := map[int64]*ent.HcmPerStaffUse{}
	for _, row := range rows {
		if row.EmploymentID == nil || uses[*row.EmploymentID] != nil {
			return ErrConflict
		}
		uses[*row.EmploymentID] = row
	}
	return x.attachUses(uses)
}

// attachUses 不推测缺失履历，不按编号大小选择返聘号。
func (x *staffSource) attachUses(uses map[int64]*ent.HcmPerStaffUse) error {
	if len(uses) != len(x.jobs) {
		return ErrConflict
	}
	for _, j := range x.jobs {
		if err := x.addWork(j, uses[j.ID]); err != nil {
			return err
		}
	}
	return nil
}

// addWork 核对实际期间及离职依据，不按当前主店反推旧归属。
func (x *staffSource) addWork(j *ent.HcmPerEmployment, r *ent.HcmPerStaffUse) error {
	if r == nil || r.ValidUntil == nil || j.ValidUntil == nil || !r.ValidFrom.Equal(j.ValidFrom) || !r.ValidUntil.Equal(*j.ValidUntil) || j.ExitRef == nil || *j.ExitRef == "" {
		return ErrConflict
	}
	owner := x.owners[r.OwnerID]
	if owner == nil {
		return ErrConflict
	}
	q := x.q
	w := perstore.StaffWork{TenantID: q.TenantID, Company: q.Company, Root: q.Root, OriginalSubject: owner.SubjectKey, Number: owner.StaffNo, Confirmed: true, Period: rosterSpan(r.ValidFrom, r.ValidUntil)}
	q.History = append(q.History, w)
	return nil
}
