// 名册首屏、后续页、详情和写入均在最新的企业锁与当前身份下核验。
package directory

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"slices"
	// 复用人事授权与实际持久事实。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperchange"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"google.golang.org/protobuf/proto"
)

// rosterSession 只在本次操作有效，身份和选账均由平台提供。
type rosterSession struct {
	focus        *detailLocator        // 仅检查已打开的员工，普通名册不限制
	binding      int64                 // 当前自然人绑定代次，受理域只使用本次复核结果。
	visibleLoans map[string]bool       // 只在全部筛选和授权通过后核验父段
	shares       []orgfacts.Assignment // 正式任职的获权交集
	withholdFTE  bool                  // 不公开缺少任一字段权的汇总
	// 当前账套和请求身份
	*workSession                           // 当前身份、企业、账套和事务
	access       personnelRead             // 受控授权来源
	permits      []rosterPermit            // 不可拼接的完整授权
	query        *api.PersonnelRosterQuery // 严格校验后的条件
	span         orgfacts.Period           // 有限观察期
	stores       map[string]bool           // 已获权门店
	// 下列内容不返回给外部。
	org      per.OrgPlan            // 当期组织历史
	links    []per.BookLink         // 核算范围
	identity string                 // 本次登录、绑定及授权代次
	sources  []string               // 依赖摘要
	rows     map[string]*rosterLine // 只保留可见行
	snapshot string                 // 页序凭据
}

// rosterLine 行键不含任何可逆业务号。
type rosterLine struct {
	employment int64                    // 实际工作主键，不从显示工号反查
	item       per.RosterItem           // 统计粒度和排序
	output     *api.PersonnelRosterItem // 已脱敏结果
	person     *ent.HcmPerPerson        // 原人员归属，仅用于核权
	permit     rosterPermit             // 单独覆盖本行查询的原授权，不能取合并结果。
	view       rosterProjection         // 本行同一期间内获准展示的各份职责。
	group      string                   // 独立工资组
	company    string                   // 真实雇主，投影隐藏公司后仍可核对原权限。
	primary    bool                     // 观察日的本账套主核算
	currentOrg uint32                   // 业务今日仍然有效的主职门店，其余为零
	day        string                   // 观察首日
}

// rosterSecret 进程重启须重新取首页。
var rosterSecret = []byte(rand.Text())

// rosterSeal 为行键和分页凭据使用不同用途标记。
func rosterSeal(kind string, values ...any) string {
	h := hmac.New(sha256.New, rosterSecret)
	_, _ = h.Write([]byte(kind + orgDigest(values)))
	return fmt.Sprintf("%x", h.Sum(nil))
}

// Roster 只允许在原快照内打开可见记录。
func (s SelfAccess) Roster(ctx context.Context, q *api.PersonnelRosterQuery, t *api.PersonnelRosterTarget) (*api.PersonnelRosterReply, error) {
	return rosterWork(ctx, s, false, func(x *rosterSession) (*api.PersonnelRosterReply, error) {
		if err := x.load(s, q); err != nil {
			return nil, err
		}
		if t != nil {
			return x.detail(t)
		}
		return x.page("")
	})
}

// rosterWork 企业共享读和排他写均须重验选账并安全提交。
func rosterWork[T any](ctx context.Context, s SelfAccess, write bool, run func(*rosterSession) (*T, error)) (*T, error) {
	mode := personnelReadOnly
	if write {
		mode = personnelWrite
	}
	return rosterTransaction(ctx, s, mode, run)
}

// rosterTransaction 每次办理都按当前快照重建可见行和门店。
func rosterTransaction[T any](ctx context.Context, s SelfAccess, mode personnelMode, run func(*rosterSession) (*T, error)) (*T, error) {
	return personnelWork(ctx, s, mode, func(w *workSession) (*T, error) {
		return run(&rosterSession{workSession: w, rows: map[string]*rosterLine{}, stores: map[string]bool{}})
	})
}

// load 重新加载获权事实后才能判断快照是否可用。
func (x *rosterSession) load(s SelfAccess, q *api.PersonnelRosterQuery) error {
	span, err := rosterPeriod(q)
	if err != nil {
		return roles.ErrInvalid
	}
	x.query, x.span = q, span
	if x.access, err = s.personnelSnapshot(x.ctx, x.Tx.Client(), x.Now); err != nil {
		return err
	}
	if x.permits, err = x.access.rosterPermits(q); err != nil {
		return err
	}
	// 按固定顺序对所有依赖做版本核对。
	for _, step := range []func() error{x.organization, x.books, x.fieldPolicies, x.principal, x.facts, x.applications, x.seal} {
		if err = step(); err != nil {
			return err
		}
	}
	return nil
}

// principal 当前绑定被替换，即使自然人相同也须重新查询。
func (x *rosterSession) principal() error {
	a, r := x.Actor, x.access
	id, err := x.Tx.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(a.UserID)), hcmpersonbinding.PersonKey(r.q.Actor),
		hcmpersonbinding.BoundAtLTE(x.Now), hcmpersonbinding.EndedAtIsNil()).OnlyID(x.ctx)
	if err != nil {
		return err
	}
	var proofs []string
	for _, p := range x.permits {
		proofs = append(proofs, orgDigest(p))
		if rosterReader(p.Action) {
			x.stores[p.Row.Key] = true
		}
	}
	// 数据库返回顺序不能改变快照。
	slices.Sort(proofs)
	x.binding = id
	x.identity = rosterSeal("actor", a.TenantID, a.BookID, a.MembershipID, a.UserID, a.Epoch, a.Choice.Revision(), id, r.q.Actor, r.q.Date, x.Guard, r.cat.Version, proofs)
	return nil
}

// seal 事实水位按企业推进，签名固定筛选、观察期、粒度与分页大小。
func (x *rosterSession) seal() error {
	id, err := x.Tx.HcmPerChange.Query().Where(hcmperchange.TenantID(x.access.q.Tenant)).Order(ent.Desc(hcmperchange.FieldID)).FirstID(x.ctx)
	if err != nil && !ent.IsNotFound(err) {
		return err
	}
	q := proto.Clone(x.query).(*api.PersonnelRosterQuery)
	q.Page, q.Snapshot = 0, ""
	slices.Sort(x.sources)
	x.snapshot = rosterSeal("page", x.identity, q, id, x.sources)
	return nil
}

// current 不签发缺乏首页依据的后续页。
func (x *rosterSession) current(required bool) error {
	old := x.query.Snapshot
	if old == "" && !required && x.query.Page <= 1 {
		return nil
	}
	if !hmac.Equal([]byte(old), []byte(x.snapshot)) {
		return roles.ErrConflict
	}
	return nil
}

// detail 只在已获权的结果中按同一人员展开各关系。
func (x *rosterSession) detail(t *api.PersonnelRosterTarget) (*api.PersonnelRosterReply, error) {
	if err := x.current(true); err != nil {
		return nil, err
	}
	row, err := x.target(t.Key)
	if err != nil {
		return nil, err
	}
	// 只有已核当前快照的可见详情才能追加卡尾投影。
	if err := x.projectCard(row); err != nil {
		return nil, err
	}
	return x.page(t.Key)
}

// target 未携带合法行凭据的请求仍拒绝。有效格式下只看获权集合，不另查对象是否存在。
func (x *rosterSession) target(key string) (*rosterLine, error) {
	if len(key) != hex.EncodedLen(sha256.Size) {
		return nil, roles.ErrForbidden
	}
	if _, err := hex.DecodeString(key); err != nil {
		return nil, roles.ErrForbidden
	}
	line := x.rows[key]
	if line == nil {
		return nil, roles.ErrNotFound
	}
	return line, nil
}

// page 只能对获权行去重和计数。
func (x *rosterSession) page(key string) (*api.PersonnelRosterReply, error) {
	if err := x.current(false); err != nil {
		return nil, err
	}
	q := x.query
	plan := per.RosterQuery{Stores: x.stores, Page: int(q.Page), Size: int(q.Size), Desc: q.Descending, Grain: q.Grain}
	if key != "" {
		plan.Grain, plan.Page, plan.Size = "SEGMENT", 1, 100
	}
	// 仅使用当次查询已获权的记录。
	p, err := plan.Select(x.items(key))
	if err != nil {
		return nil, err
	}
	if plan.Size == 0 {
		plan.Size = 20
	}
	return x.pageDetails(x.reply(p, plan), key)
}

// pageDetails 只对最终入页的工作核准备注，避免翻页前解封无关人员的资料。
func (x *rosterSession) pageDetails(page *api.PersonnelRosterReply, key string) (*api.PersonnelRosterReply, error) {
	out, err := x.rosterTotals(page, key)
	if err != nil {
		return nil, err
	}
	if err = x.pageNotes(out.Items); err != nil {
		return nil, err
	}
	return out, nil
}

// reply 统计和分页来自相同事务及相同投影。
func (x *rosterSession) reply(p per.RosterPage, q per.RosterQuery) *api.PersonnelRosterReply {
	out := &api.PersonnelRosterReply{Snapshot: x.snapshot, Page: int32(max(1, q.Page)), Size: int32(q.Size),
		Total: int32(p.Total), People: int32(p.People), Employments: int32(p.Employments), Segments: int32(p.Segments)}
	for _, k := range p.Keys {
		out.Items = append(out.Items, x.rows[k].output)
	}
	return out
}

// items 详情只展开命中人员的获权行。
func (x *rosterSession) items(key string) []per.RosterItem {
	rows := make([]per.RosterItem, 0, len(x.rows))
	for k, r := range x.rows {
		if key == "" || k == key || r.item.Person != "" && r.item.Person == x.rows[key].item.Person {
			rows = append(rows, r.item)
		}
	}
	return rows
}
