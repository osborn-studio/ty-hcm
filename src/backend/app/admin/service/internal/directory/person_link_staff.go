// 能选、能核对的员工都来自本人此刻的花名册。没有档案的人才看部署端核准名单。
package directory

import (
	"cmp"
	"errors"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/accounts"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"go-wind-admin/app/admin/service/internal/roles"
)

// linkStaff 一名此刻在职、本人看得到的员工，或名单里还没有建档的人。
type linkStaff struct {
	id       int64   // 保留档案编号，名单来源为零
	key      string  // 人员标识，不返回页面
	evidence string  // 名单来源的核准引用，不返回页面
	name     *string // 空值表示本人看不到姓名原文
	staffNo  string  // 工号
	store    string  // 门店，先是编号，显示前换成名称
	position string  // 岗位，先是编号，显示前换成名称
}

// linkPeople 本人此刻能看到的全部员工。
type linkPeople struct {
	denied bool                  // 没有花名册查看范围
	files  map[int64]*linkStaff  // 花名册，按保留档案编号
	list   map[string]*linkStaff // 名单，按人员标识摘要
}

// roster 复用花名册的授权、合并和在职判断，不另写一套范围。
func (x *linkSession) roster() (map[int64]*linkStaff, error) {
	s := SelfAccess{Store: x.Access, User: x.Login}
	w := &workSession{ctx: x.ctx, subject: x.Login, Editor: roles.Editor{Tx: x.Tx, Actor: s.personnelActor(), AccountSnapshot: x.AccountSnapshot}}
	r := &rosterSession{workSession: w, rows: map[string]*rosterLine{}, stores: map[string]bool{}}
	err := r.load(s, &api.PersonnelRosterQuery{Day: x.today.Format(time.DateOnly)})
	// 花名册范围是单独授予的，系统管理员也可能没有。
	if errors.Is(err, roles.ErrForbidden) {
		return nil, LinkRoster
	}
	if err != nil {
		return nil, err
	}
	return linkFiles(r.rows), nil
}

// linkFiles 一人有多段任职时只列一次，优先显示看得到姓名的当前主岗。
func linkFiles(rows map[string]*rosterLine) map[int64]*linkStaff {
	best := map[int64]*rosterLine{}
	for _, r := range rows {
		if r.person == nil {
			continue
		}
		if old := best[r.person.ID]; old == nil || linkOrder(r, old) < 0 {
			best[r.person.ID] = r
		}
	}
	// 姓名、门店和岗位已按授权遮盖。
	out := make(map[int64]*linkStaff, len(best))
	for id, r := range best {
		v := r.output
		out[id] = &linkStaff{id: id, key: r.person.PersonKey, name: v.Name, staffNo: v.StaffNo, store: v.Store, position: v.Position}
	}
	return out
}

// linkOrder 多段任职的固定先后，同一份数据每次选出同一段。
func linkOrder(a, b *rosterLine) int {
	return cmp.Or(cmp.Compare(linkRank(a), linkRank(b)), cmp.Compare(a.employment, b.employment), cmp.Compare(a.item.Key, b.item.Key))
}

// linkRank 依次看姓名可看、当前主岗和本账套主核算，数字小的优先。
func linkRank(r *rosterLine) int {
	n := 0
	if r.output.Name == nil {
		n += 4
	}
	if r.currentOrg == 0 {
		n += 2
	}
	if !r.primary {
		n++
	}
	return n
}

// listed 名单里只留还没有档案的人。已经建档的，不论状态都要从花名册选。
func (x *linkSession) listed() (map[string]*linkStaff, error) {
	people, err := accounts.VerifiedPeople(x.Actor)
	if err != nil || len(people) == 0 {
		return nil, err
	}
	filed, err := x.filed(people)
	if err != nil {
		return nil, err
	}
	// 名单没有工号、门店和岗位，页面只能按姓名认人。
	out := map[string]*linkStaff{}
	for _, p := range people {
		if !filed[p.PersonKey] {
			out[grantbasis.Digest(p.PersonKey)] = &linkStaff{key: p.PersonKey, evidence: p.EvidenceRef, name: &p.Name}
		}
	}
	return out, nil
}

// filed 名单里哪些人已经有档案，包括已经并入别人的旧档。
func (x *linkSession) filed(people []accounts.Person) (map[string]bool, error) {
	keys := make([]string, len(people))
	for i, p := range people {
		keys[i] = p.PersonKey
	}
	rows, err := x.Tx.HcmPerPerson.Query().Where(hcmperperson.TenantID(int64(x.Actor.TenantID)), hcmperperson.PersonKeyIn(keys...)).
		Select(hcmperperson.FieldPersonKey).Strings(x.ctx)
	out := make(map[string]bool, len(rows))
	for _, key := range rows {
		out[key] = true
	}
	return out, err
}

// source 按提交人选择的来源取员工，花名册来源必须有查看范围。
func (x *linkSession) source(kind string) ([]*linkStaff, error) {
	var out []*linkStaff
	if kind == linkList {
		rows, err := x.listed()
		for _, s := range rows {
			out = append(out, s)
		}
		return out, err
	}
	// 花名册已按本人范围和姓名权限处理过。
	rows, err := x.roster()
	for _, s := range rows {
		out = append(out, s)
	}
	return out, err
}

// people 核对时两种来源都可能用到。没有花名册范围的管理员仍能看申请和退回。
func (x *linkSession) people() (linkPeople, error) {
	var p linkPeople
	var err error
	if p.files, err = x.roster(); errors.Is(err, LinkRoster) {
		p.denied, err = true, nil
	}
	if err != nil {
		return p, err
	}
	p.list, err = x.listed()
	return p, err
}

// find 取申请对应的员工，看不到、已离职、已并入别的档案或名单里的人已经建档时都为空。
func (p linkPeople) find(d linkDetail) *linkStaff {
	if d.Source == linkList {
		return p.list[d.Key]
	}
	return p.files[d.Person]
}

// mentioned 清单里出现的员工，同一人只取一次，名称和关联只为他们查。
func (p linkPeople) mentioned(list []linkApply) []*linkStaff {
	var out []*linkStaff
	seen := map[*linkStaff]bool{}
	for _, a := range list {
		if s := p.find(a.detail); s != nil && !seen[s] {
			seen[s], out = true, append(out, s)
		}
	}
	return out
}

// named 按人员标识找原来对应的员工，只用来显示换人前的姓名。
func (p linkPeople) named(group []string) string {
	for _, key := range group {
		if s := p.list[grantbasis.Digest(key)]; s != nil {
			return *s.name
		}
		for _, s := range p.files {
			if s.key == key && s.name != nil {
				return *s.name
			}
		}
	}
	return ""
}

// label 门店和岗位编号换成中文名称。本人看不到的项保持为空，不用提示文字冒充。
func (x *linkSession) label(rows []*linkStaff) error {
	// 空页不查名称。
	if len(rows) == 0 {
		return nil
	}
	batch := data.NameBatch{Tenant: x.Actor.TenantID, Book: x.Actor.BookID, Day: x.today}
	for _, s := range rows {
		batch.Rows = append(batch.Rows, data.NameKeys{Store: s.store, Position: s.position})
	}
	names, err := data.LoadPersonnelNames(x.ctx, x.Tx.Client(), batch)
	for i := 0; i < len(names) && err == nil; i++ {
		rows[i].rename(names[i].Store, names[i].Position)
	}
	return err
}

// rename 只替换本人看得到的项。
func (s *linkStaff) rename(store, position string) {
	if s.store != "" {
		s.store = store
	}
	if s.position != "" {
		s.position = position
	}
}
