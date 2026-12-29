// 返聘以获权的已离职工作定位本人，姓名与登录只用于核对，不能代替原档授权。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	seg "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	bind "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"time"
)

// rehireMatch 仅在本次事务核实的本人原档和账号选择。
type rehireMatch struct {
	subject string
	from    string
	owner   *data.EntryOwner
	state   string
}

// checkRehire 缺少任一必要证据时不区分人员、账号和门店。
func (e *entrySession) checkRehire(q *api.EntryLoginQuery) (*api.EntryLoginResult, error) {
	taken := &api.EntryLoginResult{State: "TAKEN"}
	e.company = q.Company
	matrix, err := e.arrangementMatrix()
	if err != nil || !pageFieldAllowed(matrix, "login", true) || !pageFieldAllowed(matrix, "name", false) {
		return taken, nil
	}
	match, err := e.rehireMatch(q.RehireEmploymentNo, q.Name, q.Login)
	if err != nil {
		return taken, nil
	}
	// 登录预查不分配本次登记号。
	mode := "REUSE"
	if match.owner == nil {
		mode = "CREATE"
	}
	return &api.EntryLoginResult{State: match.state, Binding: &mode, EligibleFrom: &match.from}, nil
}

// exitedJob 只接受本企业、本账套已确认离职的末段原店。
func (e *entrySession) exitedJob(key string) (*ent.HcmPerEmployment, error) {
	q := e.access.q
	job, err := e.Tx.HcmPerEmployment.Query().Where(j.TenantID(q.Tenant), j.OriginBookID(q.Book), j.EmploymentNo(key), j.ExitRefNotNil(), j.ValidUntilNotNil()).Only(e.ctx)
	if err != nil {
		return nil, roles.ErrConflict
	}
	last, err := e.Tx.HcmPerSegment.Query().Where(seg.TenantID(job.TenantID), seg.EmploymentID(job.ID), seg.Kind("PRIMARY"), seg.ReplacedByIsNil(), seg.ValidUntil(*job.ValidUntil)).Only(e.ctx)
	if err != nil {
		return nil, roles.ErrConflict
	}
	// 复用历史资料复制的名册、原门店和字段权限。
	fields, err := e.access.rehireAccess(e.ctx, job, last)
	if err != nil || fields == nil || !pageFieldAllowed(fields, "name", false) {
		return nil, roles.ErrConflict
	}
	return job, nil
}

// rehireMatch 已核准归并链只能选择保留本人，不允许以别人的登录名发单。
func (e *entrySession) rehireMatch(key, name, login string) (*rehireMatch, error) {
	job, err := e.exitedJob(key)
	if err != nil {
		return nil, err
	}
	p, err := e.Tx.HcmPerPerson.Get(e.ctx, job.PersonID)
	if err != nil || p.TenantID != job.TenantID || p.DisplayName != name {
		return nil, roles.ErrConflict
	}
	res, err := e.resolveSubject(p.PersonKey)
	if err != nil || !res.existing {
		return nil, roles.ErrConflict
	}
	// 仅当保留人及全部别名从未绑过账号才可开户。
	match := &rehireMatch{subject: res.root, from: job.ValidUntil.Format(time.DateOnly)}
	return match, e.rehireAccount(match, login, res)
}

// rehireAccount 失效或有歧义的绑定仍须另外核清，不能强制重开。
func (e *entrySession) rehireAccount(m *rehireMatch, login string, res subjectResolution) error {
	used, err := e.rehireBound(res)
	if err != nil {
		return err
	}
	return e.rehireLogin(m, login, res, used)
}

// rehireBound 曾经有过绑定的档案不能以新账号覆盖。
func (e *entrySession) rehireBound(res subjectResolution) (bool, error) {
	keys := []string{res.root}
	for key := range res.aliases {
		if perstore.PolicyPerson(key, res.aliases) == res.root {
			keys = append(keys, key)
		}
	}
	return e.Tx.HcmPersonBinding.Query().Where(bind.PersonKeyIn(keys...)).Exist(e.ctx)
}

// rehireLogin 只读本次核对的登录状态。
func (e *entrySession) rehireLogin(m *rehireMatch, login string, res subjectResolution, used bool) error {
	u, err := e.Tx.User.Query().Where(user.UsernameEQ(login), user.DeletedAtIsNil()).Select(user.FieldID, user.FieldStatus).Only(e.ctx)
	if !used && ent.IsNotFound(err) {
		m.state = "NONE"
		return nil
	}
	// 复用时必须是当前唯一有效绑定和企业主成员。
	if err != nil || !used {
		return roles.ErrConflict
	}
	m.owner, err = e.issueOwner(res.root, res.root, res.aliases)
	if err != nil || m.owner.User != u.ID {
		return roles.ErrConflict
	}
	// 停用账号是否恢复仍由正式开户事务决定。
	m.state = "EXISTING"
	if u.Status == nil || *u.Status != user.StatusNormal && *u.Status != user.StatusPending {
		m.state = "DISABLED"
	}
	return nil
}

// directRegistration 草稿和直接发单都在事务内重新核对所选原档。
func (e *entrySession) directRegistration(in *api.PersonnelIssueRequest) (data.EntryRegistration, error) {
	g, err := e.issueRegistrationEntry(in, 0)
	if err != nil || in.RehireEmploymentNo == "" {
		return g, err
	}
	match, err := e.rehireMatch(in.RehireEmploymentNo, in.Name, in.Login)
	if err != nil {
		return g, roles.ErrConflict
	}
	// 现有核验登记不能改绑，只有本次新分配的登记才可落到已核档案。
	if g.Subject != match.subject && g.Subject != EntrySubject(int64(g.Tenant), g.Key) {
		return g, roles.ErrConflict
	}
	g.Subject, g.Owner = match.subject, match.owner
	if g.Owner != nil {
		g.Login, g.Name = "", ""
	}
	return g, nil
}
