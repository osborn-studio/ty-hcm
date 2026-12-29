// 0061 与 0065 共用工作主号时间线。只按锁内获权工作批量回查，不取人员备注或其它公司的标识。
package directory

import (
	"context"
	"entgo.io/ent/dialect/sql"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	i "go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	o "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffowner"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
	"go-wind-admin/app/admin/service/internal/perroll"
	"go-wind-admin/app/admin/service/internal/roles"
)

// workNumbers 同工作共用唯一时间线，主号间不能有空档，别号不参与计数。
type workNumbers struct {
	job     *ent.HcmPerEmployment // 原雇佣
	root    *ent.HcmPerPerson     // 当前保留人
	main    []PayAxis             // 逐版工作主号
	books   map[int64]int64       // 各版主号对应的原始业务账套
	aliases []PayAxis             // 仅供本工作授权搜索
}

// workIndex 每次查询独立建立。让号主、旧人、认领标识和主号可以按原键相互核对。
type workIndex struct {
	ctx        context.Context                 // 当前锁内读取
	db         *ent.Client                     // 调用方事务
	tenant     int64                           // 可信会话企业
	people     map[int64]*ent.HcmPerPerson     // 涉及的原人与保留人
	owners     map[int64]*ent.HcmPerStaffOwner // 不可转让的首位领用人
	identities map[int64]*ent.HcmPerIdentifier // 旧标识
	jobs       map[int64]*workNumbers          // 真实工作
	uses       []*ent.HcmPerStaffUse           // 未被替代的历史
}

// loadWorkNumbers 当期人员、历史标识和使用期任一不完整时都不得带部分结果签发。
func loadWorkNumbers(ctx context.Context, db *ent.Client, tenant int64, ids []int64) (map[int64]*workNumbers, error) {
	if db == nil || tenant < 1 || len(ids) == 0 {
		return nil, roles.ErrConflict
	}
	x := workIndex{ctx: ctx, db: db, tenant: tenant, jobs: map[int64]*workNumbers{}, people: map[int64]*ent.HcmPerPerson{}}
	if err := x.work(ids); err != nil {
		return nil, err
	}
	for _, step := range []func() error{x.holders, x.identifiers, x.persons, x.assemble} {
		if err := step(); err != nil {
			return nil, err
		}
	}
	return x.jobs, nil
}

// work 只查已收齐前置范围的工作，不将公司主号混为工作主号。
func (x *workIndex) work(ids []int64) error {
	jobs, err := x.db.HcmPerEmployment.Query().Where(e.TenantID(x.tenant), e.IDIn(ids...)).All(x.ctx)
	if err != nil {
		return err
	}
	for _, j := range jobs {
		x.jobs[j.ID] = &workNumbers{job: j, books: map[int64]int64{}}
	}
	for _, id := range ids {
		if x.jobs[id] == nil {
			return roles.ErrConflict
		}
	}
	// 工作内按当地生效日期稳定读取，覆核顺序不依赖数据库默认排序。
	x.uses, err = x.db.HcmPerStaffUse.Query().Where(u.TenantID(x.tenant), u.EmploymentIDIn(ids...), u.RoleIn("WORK", "ALIAS"), u.ReplacedByIsNil()).
		Order(ent.Asc(u.FieldEmploymentID, u.FieldValidFrom, u.FieldID)).All(x.ctx)
	return err
}

// holders 保留首位号主及核实名册依据，不能用今天的受让方替代。
func (x *workIndex) holders() error {
	ids := make([]int64, 0, len(x.uses))
	for _, v := range x.uses {
		ids = append(ids, v.OwnerID)
	}
	rows, err := x.db.HcmPerStaffOwner.Query().Where(o.TenantID(x.tenant), o.IDIn(ids...)).All(x.ctx)
	if err != nil {
		return err
	}
	x.owners = map[int64]*ent.HcmPerStaffOwner{}
	for _, r := range rows {
		x.owners[r.ID] = r
	}
	return nil
}

// identifiers 原主登记了标识时才允许按该标识核对，禁止从其他公司的工号补空。
func (x *workIndex) identifiers() error {
	ids := []int64{}
	for _, v := range x.uses {
		if v.IdentifierID != nil {
			ids = append(ids, *v.IdentifierID)
		}
	}
	// 未关联标识的原主登记以永久号主为准，不能用空键扫描全表。
	x.identities = map[int64]*ent.HcmPerIdentifier{}
	if len(ids) == 0 {
		return nil
	}
	rows, err := x.db.HcmPerIdentifier.Query().Where(i.TenantID(x.tenant), i.Kind("STAFF"), i.IDIn(ids...), i.ReplacedByIsNil()).All(x.ctx)
	if err != nil {
		return err
	}
	for _, r := range rows {
		x.identities[r.ID] = r
	}
	return nil
}

// persons 仅加载获权工作、号主和标识相关的归根字段。
func (x *workIndex) persons() error {
	var ids []int64
	for _, w := range x.jobs {
		ids = append(ids, w.job.PersonID)
	}
	for _, v := range x.uses {
		ids = append(ids, v.PersonID)
	}
	for _, v := range x.identities {
		ids = append(ids, v.PersonID)
	}
	// 此处禁止顺带加载备注和个人资料。
	rows, err := x.db.HcmPerPerson.Query().Where(p.TenantID(x.tenant), p.Or(p.IDIn(ids...), x.canonicalNumbers(ids))).
		Select(p.FieldID, p.FieldVersion, p.FieldPersonKey, p.FieldDisplayName, p.FieldState, p.FieldCanonicalID, p.FieldOriginBookID).All(x.ctx)
	if err != nil {
		return err
	}
	for _, r := range rows {
		x.people[r.ID] = r
	}
	return nil
}

// numberArgs 只接本次实际查出的工作和号主，不扩展到其他人员。
func numberArgs(ids []int64) []any {
	out := make([]any, len(ids))
	for i, id := range ids {
		out[i] = id
	}
	return out
}

// canonicalNumbers 合并保留原工号所属人，在同一批人员查询中加载当前根。
func (x *workIndex) canonicalNumbers(ids []int64) func(*sql.Selector) {
	return func(q *sql.Selector) {
		orig := sql.Table(p.Table).As("number_origin")
		sub := sql.Select(orig.C(p.FieldCanonicalID)).From(orig).Where(sql.And(sql.EQ(orig.C(p.FieldTenantID), x.tenant), sql.In(orig.C(p.FieldID), numberArgs(ids)...), sql.EQ(orig.C(p.FieldState), "MERGED")))
		q.Where(sql.In(q.C(p.FieldID), sub))
	}
}

// assemble 每份工作即使查询日有号也须覆盖整个工作期，不能早断或晚补。
func (x *workIndex) assemble() error {
	for _, v := range x.uses {
		if v.EmploymentID == nil {
			return roles.ErrConflict
		}
		w := x.jobs[*v.EmploymentID]
		if w == nil || !x.attach(w, v) {
			return roles.ErrConflict
		}
	}
	// 主号有效截止必须和雇佣结束日一致。
	for _, w := range x.jobs {
		if len(w.main) == 0 || w.main[len(w.main)-1].Period.Until != rosterSpan(w.job.ValidFrom, w.job.ValidUntil).Until {
			return roles.ErrConflict
		}
	}
	return nil
}

// attach 同次采用的号主与工作任一归属不合都不能进入投影。
func (x *workIndex) attach(w *workNumbers, v *ent.HcmPerStaffUse) bool {
	root, former, o := x.numberRoot(w, v), x.people[w.job.PersonID], x.owners[v.OwnerID]
	if o == nil || !validNumberRoot(root) {
		return false
	}
	if !sameWorkRoot(former, root) || w.root != nil && w.root.ID != root.ID {
		return false
	}
	if v.CompanyKey != w.job.EmployerKey || o.CompanyKey != v.CompanyKey || o.StaffNo == "" || o.ProofKey == "" {
		return false
	}
	// 首位号主须为原人或已核实保留人，不能凭同号猜测。
	if o.SubjectKey != former.PersonKey && o.SubjectKey != root.PersonKey {
		return false
	}
	w.root = root
	digest, ok := x.identity(v, root, o)
	return ok && w.append(v, o, digest)
}

// numberRoot 仅允许工作原属档案沿已核实的合并关系找到保留人。
func (x *workIndex) numberRoot(w *workNumbers, v *ent.HcmPerStaffUse) *ent.HcmPerPerson {
	root := x.people[v.PersonID]
	if root != nil && root.State == "MERGED" && root.ID == w.job.PersonID && root.CanonicalID != nil {
		root = x.people[*root.CanonicalID]
	}
	return root
}

// validNumberRoot 有效映射直接落在当前保留人，不能将合并中间人当作最终主体。
func validNumberRoot(root *ent.HcmPerPerson) bool {
	return root != nil && root.State == "ACTIVE" && root.CanonicalID == nil && root.PersonKey != "" && root.DisplayName != ""
}

// sameWorkRoot 同步校验旧人与实际保留人的映射，未决或跨原账的合并不能猜测。
func sameWorkRoot(source, root *ent.HcmPerPerson) bool {
	return source != nil && (source.ID == root.ID || source.State == "MERGED" && source.CanonicalID != nil && *source.CanonicalID == root.ID && source.OriginBookID == root.OriginBookID)
}

// identity 实际标识可选，挂接时须同公司、同号、同根且覆盖使用期。
func (x *workIndex) identity(v *ent.HcmPerStaffUse, root *ent.HcmPerPerson, o *ent.HcmPerStaffOwner) (string, bool) {
	if v.IdentifierID == nil {
		return "", true
	}
	m := x.identities[*v.IdentifierID]
	if m == nil || m.Namespace != v.CompanyKey || m.ValueKey != o.StaffNo || m.ProofRef == "" || !sameWorkRoot(x.people[m.PersonID], root) {
		return "", false
	}
	if m.ValidFrom.After(v.ValidFrom) || m.ValidUntil != nil && (v.ValidUntil == nil || m.ValidUntil.Before(*v.ValidUntil)) {
		return "", false
	}
	return orgDigest(m.ID, m.Version, m.RevisionID, m.ProofRef), true
}

// append 工号摘要保留首位号主、工作、标识与核准修订版本。
func (w *workNumbers) append(v *ent.HcmPerStaffUse, o *ent.HcmPerStaffOwner, identity string) bool {
	span := rosterSpan(v.ValidFrom, v.ValidUntil)
	a := PayAxis{ID: v.ID, Name: "STAFF", Revision: v.RevisionID, Version: v.Version, Value: o.StaffNo, Period: perroll.Window{From: span.From, Until: span.Until}}
	a.Digest = orgDigest(v.ID, v.Version, v.RevisionID, v.OriginBookID, v.Role, v.CompanyKey, w.job.ID, w.job.Version, w.root.ID, w.root.Version, o.ID, o.RevisionID, o.ProofKey, identity, span)
	if span.Until != "" && span.Until <= span.From {
		return false
	}
	if v.Role == "ALIAS" {
		w.aliases = append(w.aliases, a)
		return true
	}
	// 主号应从工作开始无缝交接，首个失效日可立即换号。
	start := w.job.ValidFrom.Format(time.DateOnly)
	if n := len(w.main); n != 0 {
		start = w.main[n-1].Period.Until
	}
	if start != span.From {
		return false
	}
	w.books[a.ID] = v.OriginBookID
	w.main = append(w.main, a)
	return true
}

// at 只给当前获权工作提取查询日主号和此前实际用过的别号。
func (w *workNumbers) at(day string) (string, []string) {
	var main string
	history := []string{}
	for _, a := range w.main {
		if a.Period.From > day {
			break
		}
		if a.Period.Until == "" || day < a.Period.Until {
			main = a.Value
			break
		}
		history = append(history, a.Value)
	}
	// 别号另有核准可搜期间，不能把未来更正提前用于搜索。
	for _, a := range w.aliases {
		if a.Period.From <= day && (a.Period.Until == "" || day < a.Period.Until) {
			history = append(history, a.Value)
		}
	}
	slices.Sort(history)
	return main, slices.Compact(history)
}
