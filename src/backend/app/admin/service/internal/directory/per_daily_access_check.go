// 员工详情的失权检查到逐行核权为止，跳过姓名、照片、原文及查看留痕。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	job "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	person "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"slices"
)

// checkDetail 仅原查看人可检查已打开的行，定位失效时也须收起页面。
func (x *rosterSession) checkDetail(s SelfAccess, in *api.DailyRosterRequest) (*api.DailyRosterReply, error) {
	target, ok := openedDetail.lookup(x.detailKey(in))
	if !ok {
		return nil, roles.ErrForbidden
	}
	x.focus = &target
	r, err := x.startDay(s, per.DailyQuery{Day: target.day}, data.SecretRepo{})
	if err != nil {
		return nil, err
	}
	if target.binding != r.binding {
		return nil, roles.ErrForbidden
	}
	// 复用门店、账套、资料矩阵和姓名可见性判断，不重建分页或解密。
	for _, load := range []func() error{r.prepareDaily, r.focusedRows, r.projectAccess} {
		if err = load(); err != nil {
			return nil, err
		}
	}
	return r.accessReply(in)
}

// accessReply 原任职段已被替换时，只要此人仍在可见范围就通知重读。
func (r *dailyRead) accessReply(in *api.DailyRosterRequest) (*api.DailyRosterReply, error) {
	var first string
	for id, a := range r.rows {
		if first == "" || id < first {
			first = id
		}
		if rosterSeal("daily-line", in.Snapshot, id) == in.Key {
			return &api.DailyRosterReply{AccessVersion: r.detailVersion(a)}, nil
		}
	}
	// 只给原人员当前范围的版本，不能凭旧行键读取另一份工作的详情。
	if first != "" && r.focus.revision == 0 {
		return &api.DailyRosterReply{AccessVersion: r.detailVersion(r.rows[first])}, nil
	}
	return nil, roles.ErrForbidden
}

// focusedRows 只按本企业的保留人员、已合并档案回查该人的任职，不复用旧门店。
func (r *dailyRead) focusedRows() error {
	t := r.focus
	if t.revision != 0 {
		return r.dailyEntries()
	}
	tenant := r.access.q.Tenant
	ids, err := r.Tx.HcmPerPerson.Query().Where(person.TenantID(tenant), person.Or(person.ID(t.person), person.CanonicalID(t.person))).IDs(r.ctx)
	if err != nil {
		return err
	}
	t.jobs, err = r.Tx.HcmPerEmployment.Query().Where(job.TenantID(tenant), job.PersonIDIn(ids...)).IDs(r.ctx)
	if err != nil {
		return err
	}
	// 在职和已离职需要沿用原行各自的日期口径。
	view := "ACTIVE"
	if t.state == "EXIT" {
		view = "EXITED"
	}
	return r.jobsAt(per.DailyQuery{}, view)
}

// projectAccess 无候选不读取任何公司的资料矩阵。
func (r *dailyRead) projectAccess() error {
	if len(r.candidates) == 0 {
		return roles.ErrForbidden
	}
	return r.projectDaily()
}

// detailVersion 只比较授权来源、任职归属与两级资料版，资料内容不参与。
func (r *dailyRead) detailVersion(selected DailyAssignment) string {
	var marks []string
	for key, a := range r.rows {
		if a.Work.Root != selected.Work.Root || a.Request.State != selected.Request.State {
			continue
		}
		v, _ := r.versions.Resolve(a.Company, a.Org)
		marks = append(marks, orgDigest(key, a.Org, a.Request.Group, a.Request.Action, a.Request.State, v.Company, v.Store))
	}
	// 旧岗位历史还受原门店的资料权限控制。
	for k := range r.stores {
		org, _ := per.RecordID(k)
		if v, ok := r.versions.Resolve(selected.Company, org); ok {
			marks = append(marks, orgDigest(k, v.Company, v.Store))
		}
	}
	slices.Sort(marks)
	return rosterSeal("daily-access", dailyIdentity(selected.Work), r.detailAuthority(), marks)
}

// detailAuthority 还要覆盖按钮和原件所需的附加职责，排序消除授权载入顺序影响。
func (r *dailyRead) detailAuthority() string {
	var rights []string
	for _, p := range r.access.proof.Rows {
		if !r.access.proof.Denied(r.access.cat, p.ItemID, p.ObjectID) {
			rights = append(rights, orgDigest(p))
		}
	}
	slices.Sort(rights)
	var books []string
	for _, link := range r.links {
		books = append(books, orgDigest(link))
	}
	slices.Sort(books)
	return orgDigest(r.basis.Principal, r.access.q.Actor, r.basis.Scope, r.basis.Today, r.Actor.Epoch, r.Actor.Choice.Revision(), r.access.cat.Version, rights, books, r.org)
}
