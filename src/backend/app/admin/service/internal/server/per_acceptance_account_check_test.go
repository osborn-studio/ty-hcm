// C39 与 P03 的回读核对：人事业务表、实际名册、平台成员关系与本人能力投影。
package server_test

import (
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	// 成员表只读回当前有效关系，人事业务行按固定条件各取一条。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiporgunit"
	"go-wind-admin/app/admin/service/internal/data/ent/membershipposition"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/pkg/entgo/viewer"
)

// c39Want 描述一步编辑后账号应具有的组织、主兼岗、主岗与角色。
type c39Want struct {
	orgs    []uint32 // 成员组织
	posts   []uint32 // 主岗与兼岗
	primary uint32   // 主岗
	roles   []uint32 // 有效角色
	entry   bool     // 预设角色的入职事项分配是否仍然有效
}

// c39Facts 以文本汇总人事业务行的关键字段和各表行数，便于前后比对。
type c39Facts struct {
	person     string // 永久人员档案
	employment string // 雇佣关系
	segment    string // 正式任职段
	seat       string // 名额占用
	term       string // 雇佣属性
	rows       string // 各人事表行数
}

// c39Rows 保存一次批量读回的人事业务行。
type c39Rows struct {
	person     *ent.HcmPerPerson     // 永久人员档案
	employment *ent.HcmPerEmployment // 雇佣关系
	segment    *ent.HcmPerSegment    // 正式任职段
	seat       *ent.HcmPerSeat       // 名额占用
	term       *ent.HcmPerTerm       // 雇佣属性
}

// c39Member 保存本人账号在平台成员表中的有效关系。
type c39Member struct {
	member  uint32   // 平台成员编号
	orgs    []uint32 // 成员组织
	posts   []uint32 // 成员岗位
	roles   []uint32 // 成员角色
	primary uint32   // 主岗
}

// c39Check 一步编辑后的统一核对：人事事实不变、成员关系两处一致、能力不自动扩大。
func c39Check(t *testing.T, e *c39Env, want c39Want) {
	t.Helper()
	c39Unchanged(t, e)
	// 用户页、平台成员表与角色成员页须为同一组关系。
	c39Links(t, e, want)
	c39Pair(t, e, want, e.preset, e.first, e.second)
	c39Branches(t, e, want.orgs)
	c39Power(t, e, want.entry)
}

// c39Unchanged 核对业务表、经办人与本人两份实际名册以及人员绑定均与基线一致。
func c39Unchanged(t *testing.T, e *c39Env) {
	t.Helper()
	if got := c39FactsOf(t, e.a); got != e.base.facts {
		t.Fatalf("账号编辑改动了人事业务表：\n编辑前 %+v\n编辑后 %+v", e.base.facts, got)
	}
	// 经办人凭名册资格、本人凭自身账号分别回读同一业务日。
	c39SameRoster(t, e, e.a.reader, e.base.reader)
	c39SameRoster(t, e, e.owner, e.base.mine)
	c39Bound(t, e)
}

// c39SameRoster 用指定会话回读名册，人事字段须与该会话编辑前的读数完全一致。
func c39SameRoster(t *testing.T, e *c39Env, who *fixture, base object) {
	t.Helper()
	if got := c39Roster(t, who, e.day); !reflect.DeepEqual(got, base) {
		t.Fatalf("账号 %v 的名册行被账号编辑改动：编辑前 %v，编辑后 %v", who.login["username"], base, got)
	}
}

// c39Roster 按入职业务日读取实际名册，返回不含行键的人事字段。
func c39Roster(t *testing.T, f *fixture, day any) object {
	t.Helper()
	page := rosterQuery(t, f, object{"day": day})
	row := oneRoster(t, page)
	// 人员数、雇佣数和任职段数只能来自正式生效事实。
	if fmt.Sprint(page["people"], page["employments"], page["segments"]) != "1 1 1" {
		t.Fatal("名册统计不再是 1 人、1 份雇佣、1 段任职", page["people"], page["employments"], page["segments"])
	}
	if row["personNo"] != "P0007" || row["store"] != "4001" || row["position"] != "post1" || row["payGroup"] != "pay1" {
		t.Fatal("名册行的门店、岗位或工资组异常", row["store"], row["position"], row["payGroup"])
	}
	return c39RosterFacts(row)
}

// c39RosterFacts 只保留名册行的人事字段；行键随企业版本变化，不参与比对。
func c39RosterFacts(row object) object {
	out := object{}
	// 字段与授权白名单同源，任何一项改写都会体现在这里。
	for _, key := range []string{"name", "personNo", "staffNo", "company", "employmentNo", "segmentNo", "store", "department", "position",
		"payGroup", "relation", "status", "kind", "first", "last", "note", "caseId", "revisionNo", "appliedAt", "version"} {
		out[key] = row[key]
	}
	return out
}

// c39Bound 核对人员与账号的绑定双向唯一，身份代次和本人会话不受目录编辑影响。
func c39Bound(t *testing.T, e *c39Env) {
	t.Helper()
	db, ctx := e.a.db.Client, viewer.NewSystemViewerContext(t.Context())
	uid := int64(e.id.(float64))
	// 按人员键找账号、按账号找人员键，都应落在同一条有效绑定上。
	byKey := db.HcmPersonBinding.Query().Where(hcmpersonbinding.PersonKey(e.key), hcmpersonbinding.EndedAtIsNil()).OnlyX(ctx)
	byUser := db.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(uid), hcmpersonbinding.EndedAtIsNil()).OnlyX(ctx)
	if byKey.UserID != uid || byUser.PersonKey != e.key || byKey.ID != byUser.ID || db.HcmAccountEpoch.GetX(ctx, uid).Version != e.base.epoch {
		t.Fatal("人员与账号的绑定或身份代次被目录编辑改动")
	}
	e.owner.call(t, "me", nil, 200)
}

// c39Links 核对用户页读数、平台成员表与预期三方一致。
func c39Links(t *testing.T, e *c39Env, want c39Want) {
	t.Helper()
	row, m := memberEntry(t, e.a.fixture, "users", e.id), c39MemberRows(t, e)
	c39Same(t, "成员组织", c39Sorted(want.orgs), c39IDs(row["orgUnitIds"]), m.orgs)
	c39Same(t, "主岗与兼岗", c39Sorted(want.posts), c39IDs(row["positionIds"]), m.posts)
	c39Same(t, "成员角色", c39Sorted(want.roles), c39IDs(row["roleIds"]), m.roles)
	// 主岗由成员表的显式标记决定，用户页回读的必须是同一个岗位。
	if c39ID(row["primaryPositionId"]) != want.primary || m.primary != want.primary {
		t.Fatalf("主岗不一致：用户页 %v，成员表 %d，预期 %d", row["primaryPositionId"], m.primary, want.primary)
	}
}

// c39Same 要求各处读数是同一组编号，任一处不同即报告全部读数。
func c39Same(t *testing.T, name string, sides ...[]uint32) {
	t.Helper()
	for _, side := range sides[1:] {
		if !slices.Equal(sides[0], side) {
			t.Fatalf("%s 关系不一致：预期 %v，用户页 %v，成员表 %v", name, sides[0], sides[1], sides[2])
		}
	}
}

// c39Sorted 返回升序副本，预期集合的书写顺序不影响比对。
func c39Sorted(ids []uint32) []uint32 {
	out := slices.Clone(ids)
	slices.Sort(out)
	return out
}

// c39IDs 把接口返回的编号数组转为升序集合，缺省字段视为空集。
func c39IDs(v any) []uint32 {
	values, _ := v.([]any)
	ids := make([]uint32, 0, len(values))
	for _, value := range values {
		ids = append(ids, c39ID(value))
	}
	slices.Sort(ids)
	return ids
}

// c39MemberRows 按成员编号各用一条批量查询读回组织、岗位和角色关系。
func c39MemberRows(t *testing.T, e *c39Env) c39Member {
	t.Helper()
	db, ctx := e.a.db.Client, viewer.NewSystemViewerContext(t.Context())
	m := c39Member{member: db.Membership.Query().Where(membership.UserID(c39ID(e.id))).OnlyIDX(ctx)}
	orgs := db.MembershipOrgUnit.Query().Where(membershiporgunit.MembershipID(m.member), membershiporgunit.DeletedAtIsNil(),
		membershiporgunit.StatusEQ(membershiporgunit.StatusActive)).AllX(ctx)
	// 岗位与角色同样各取一条批量查询，循环里不再访问数据库。
	posts := db.MembershipPosition.Query().Where(membershipposition.MembershipID(m.member), membershipposition.DeletedAtIsNil(),
		membershipposition.StatusEQ(membershipposition.StatusActive)).AllX(ctx)
	roles := db.MembershipRole.Query().Where(membershiprole.MembershipID(m.member), membershiprole.DeletedAtIsNil(),
		membershiprole.StatusEQ(membershiprole.StatusActive)).AllX(ctx)
	c39Collect(&m, orgs, posts, roles)
	m.orgs, m.posts, m.roles = c39Sorted(m.orgs), c39Sorted(m.posts), c39Sorted(m.roles)
	return m
}

// c39Collect 在内存中汇总已读回的关系，不再访问数据库。
func c39Collect(m *c39Member, orgs []*ent.MembershipOrgUnit, posts []*ent.MembershipPosition, roles []*ent.MembershipRole) {
	// 组织与角色只取编号。
	for _, row := range orgs {
		m.orgs = append(m.orgs, *row.OrgUnitID)
	}
	for _, row := range roles {
		m.roles = append(m.roles, *row.RoleID)
	}
	// 岗位另记主岗标记。
	for _, row := range posts {
		m.posts = append(m.posts, *row.PositionID)
		if row.IsPrimary != nil && *row.IsPrimary {
			m.primary = *row.PositionID
		}
	}
}

// c39Pair 从角色成员页反向核对：角色成员列表与用户页的角色集合同增同减。
func c39Pair(t *testing.T, e *c39Env, want c39Want, roles ...uint32) {
	t.Helper()
	for _, role := range roles {
		user, item := object{"id": e.id}, object{"id": float64(role)}
		if memberPair(t, e.a.fixture, item, user) != slices.Contains(want.roles, role) {
			t.Fatalf("角色 %d 的成员列表与用户页角色集合不一致", role)
		}
	}
}

// c39Branches 从组织页反查：账号挂在哪个品牌分支，该分支的用户列表才有本人。
func c39Branches(t *testing.T, e *c39Env, orgs []uint32) {
	t.Helper()
	wantA := slices.Contains(orgs, e.brandA) || slices.Contains(orgs, e.store)
	if c39InOrg(t, e.a.fixture, e.brandA, e.id) != wantA || c39InOrg(t, e.a.fixture, e.brandB, e.id) != slices.Contains(orgs, e.brandB) {
		t.Fatal("组织分支的用户列表与账号的成员组织不一致")
	}
}

// c39InOrg 经用户列表的组织筛选反查指定账号是否挂在该组织分支。
func c39InOrg(t *testing.T, f *fixture, org uint32, id any) bool {
	t.Helper()
	items, _ := f.call(t, fmt.Sprintf("users?all=true&orgUnitId=%d", org), nil, 200)["items"].([]any)
	for _, row := range items {
		if row.(object)["id"] == id {
			return true
		}
	}
	return false
}

// c39Power 核对本人能力投影：组织与岗位变化不扩权，只有显式撤销的分配才会消失。
func c39Power(t *testing.T, e *c39Env, entry bool) {
	t.Helper()
	want := e.base.power
	if !entry {
		want = want[1:]
	}
	if got := c39Projection(t, e.owner); !slices.Equal(got, want) {
		t.Fatalf("本人能力投影变化：预期 %v，实际 %v", want, got)
	}
}

// c39Projection 读取本人能力投影，逐项转为含动作、对象与期限的文本。
func c39Projection(t *testing.T, f *fixture) []string {
	t.Helper()
	items, _ := f.call(t, perCapabilitiesPath, nil, 200)["items"].([]any)
	out := make([]string, 0, len(items))
	for _, item := range items {
		row := item.(object)
		out = append(out, fmt.Sprintf("%v@%v %v", row["action"], row["objectId"], row["until"]))
	}
	return out
}

// c39Load 各表用一条查询读回唯一的人员、雇佣、任职段、名额与雇佣属性。
func c39Load(t *testing.T, a *approvalEnv) c39Rows {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	return c39Rows{person: db.HcmPerPerson.Query().OnlyX(ctx), employment: db.HcmPerEmployment.Query().OnlyX(ctx),
		seat: db.HcmPerSeat.Query().OnlyX(ctx), term: db.HcmPerTerm.Query().OnlyX(ctx), segment: db.HcmPerSegment.Query().OnlyX(ctx)}
}

// c39FactsOf 读回人事业务表，核对入职固定取值后汇总为可比对的事实。
func c39FactsOf(t *testing.T, a *approvalEnv) c39Facts {
	t.Helper()
	r := c39Load(t, a)
	c39Expect(t, r)
	return c39Digest(t, a, r)
}

// c39Expect 核对正式任职仍指向门店及其岗位，名额已实占且工资组未变。
func c39Expect(t *testing.T, r c39Rows) {
	t.Helper()
	p, e, s := r.person, r.employment, r.segment
	if p.PersonNo != "P0007" || e.PersonID != p.ID || s.EmploymentID != e.ID || s.Kind != "PRIMARY" {
		t.Fatal("人员、雇佣与主职的关联不一致")
	}
	// 任职段只能保留入职核准值，不跟随账号所属组织或岗位。
	if s.OrgID != 4001 || s.PositionKey != "post1" || s.WorksiteKey != "S1" || s.QuotaKey != "quota1" || s.PayGroup != "pay1" {
		t.Fatalf("任职段被改写：组织 %d，岗位 %s，名额 %s，工资组 %s", s.OrgID, s.PositionKey, s.QuotaKey, s.PayGroup)
	}
	if seat := r.seat; seat.State != "USED" || seat.SegmentID == nil || *seat.SegmentID != s.ID || seat.QuotaKey != "quota1" {
		t.Fatal("名额占用与任职段不对应")
	}
}

// c39Digest 把各业务行的关键字段汇总为文本，任何一处改写都会体现。
func c39Digest(t *testing.T, a *approvalEnv, r c39Rows) c39Facts {
	t.Helper()
	p, e, s, seat, term := r.person, r.employment, r.segment, r.seat, r.term
	// 任职段逐项列出组织、岗位、名额与工资组，并带上各行的版本号。
	f := c39Facts{
		person:     fmt.Sprint(p.ID, p.PersonNo, p.PersonKey, p.DisplayName, p.State, c39Value(p.Note), p.ProofRef, p.Version),
		employment: fmt.Sprint(e.ID, e.EmploymentNo, e.PersonID, e.EmployerKey, e.RelationKind, e.RelationProof, c39Moment(e.ValidFrom), c39Stamp(e.ValidUntil), e.LastEventID, e.Version),
		segment:    fmt.Sprint(s.ID, s.SegmentNo, s.EmploymentID, s.Kind, s.OrgID, s.PositionKey, s.WorksiteKey, s.QuotaKey, s.OccupancyKey, s.PayGroup, s.PayorKey, s.Fte, s.Currency, c39Moment(s.ValidFrom), c39Stamp(s.ValidUntil), s.RevisionID, c39Value(s.ReplacedBy), s.Version),
		seat:       fmt.Sprint(seat.ID, seat.SegmentNo, seat.QuotaKey, seat.UnitKey, seat.OccupancyKey, seat.ShareKey, seat.Amount, seat.State, c39Value(seat.SegmentID), c39Value(seat.ReleaseRef), seat.Version),
		term:       fmt.Sprint(term.ID, term.EmploymentID, term.Axis, term.ValueKey, term.ProofRef, c39Moment(term.ValidFrom), c39Value(term.ReplacedBy)),
	}
	f.rows = c39Counts(t, a)
	return f
}

// c39Value 展开可空字段，只比较指向的值而不比较指针地址。
func c39Value[T any](v *T) any {
	if v == nil {
		return nil
	}
	return *v
}

// c39Stamp 按统一时区输出可空时刻，缺省值为空串。
func c39Stamp(v *time.Time) string {
	if v == nil {
		return ""
	}
	return c39Moment(*v)
}

// c39Moment 把时刻统一成带纳秒的 UTC 文本，时区或地址差异不参与比对。
func c39Moment(v time.Time) string { return v.UTC().Format(time.RFC3339Nano) }

// c39Counts 依次统计各人事表行数：人员、雇佣、任职段、名额、属性、依据、工号、变更与生效结果。
func c39Counts(t *testing.T, a *approvalEnv) string {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	return fmt.Sprint(db.HcmPerPerson.Query().CountX(ctx), db.HcmPerEmployment.Query().CountX(ctx), db.HcmPerSegment.Query().CountX(ctx),
		db.HcmPerSeat.Query().CountX(ctx), db.HcmPerTerm.Query().CountX(ctx), db.HcmPerBasis.Query().CountX(ctx), db.HcmPerIdentifier.Query().CountX(ctx),
		db.HcmPerChange.Query().CountX(ctx), db.HcmPerEffect.Query().CountX(ctx))
}
