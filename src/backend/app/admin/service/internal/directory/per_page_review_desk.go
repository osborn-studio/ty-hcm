// 四类独立核对按原修订和当前代分组，同一账套一次读取未决项与核对池。
package directory

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"entgo.io/ent/dialect/sql"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"

	v "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"google.golang.org/protobuf/proto"
)

// reviewSet 同组共用经办回避、原修订和处置范围。
type reviewSet struct {
	*approvalTicket
	staff    *oldStaffSession      // 原号字段版与批量授权
	kind     string                // 核对类别
	rows     []*ent.HcmPerReview   // 本代未决行
	works    []ProfileWork         // 员工当前主职
	pools    []*ent.HcmPerTaskPool // 本代核对来源
	excluded []string              // 候选、提出人和代理
	stores   []int64               // 原单和相关门店
	opening  openingFrozen         // 名单核准时的范围
}

// reviewKind 仅开放独立核对事项。
func reviewKind(kind string) bool {
	return slices.Contains([]string{"NAME", "CARD", "OLD_STAFF", "OPENING"}, kind)
}

// reviewDesk 未授权时不查组，其他页签也按同一口径计算受阻数。
func (x *workSession) reviewDesk(s *oldStaffSession, out *api.WorkDesk, q *api.DeskQuery) error {
	if !out.GetCanResolveBlocked() || len(x.deskOwners) == 0 {
		return nil
	}
	if s.aliases == nil {
		if err := s.loadContext(); err != nil {
			return err
		}
	}
	sets, err := x.reviewSets(s, x.deskOwners, 0)
	if err != nil {
		return err
	}
	// 不在逐单循环里读取原件或查询数据库。
	for _, g := range sets {
		if g.authorized() && g.blocked() {
			g.addReview(out, q)
		}
	}
	return nil
}

// reviewJoins 当前修订、本人和同名人都按同一租户读取。
func (x *workSession) reviewJoins(q *sql.Selector) {
	rev, person := sql.Table(v.Table), sql.Table(p.Table)
	q.Join(rev).On(q.C(r.FieldRevisionID), rev.C(v.FieldID)).On(q.C(r.FieldTenantID), rev.C(v.FieldTenantID)).On(q.C(r.FieldBookID), rev.C(v.FieldBookID))
	q.LeftJoin(person).On(q.C(r.FieldCandidateID), person.C(p.FieldID)).On(q.C(r.FieldTenantID), person.C(p.FieldTenantID))
	q.AppendSelectAs(rev.C(v.FieldRevisionNo), "review_no").AppendSelectAs(person.C(p.FieldPersonKey), "candidate_key")
	x.joinCandidateStores(q)
	joinReviewPool(q)
}

// reviewSets 受阻同名按匹配代过滤，单次查询覆盖全部人员。
func (x *workSession) reviewSets(s *oldStaffSession, owners map[int64]*caseOwners, prior int64) ([]*reviewSet, error) {
	byID := map[int64]*caseOwners{}
	var ids []int64
	for _, o := range owners {
		id := o.docket.RevisionID
		byID[id], ids = o, append(ids, id)
	}
	// 回查已处理原号只装配原核对行。
	condition := r.StateIn("BLOCKED", "PENDING")
	if prior > 0 {
		condition = r.ID(prior)
	}
	rows, err := x.Tx.HcmPerReview.Query().Where(r.TenantID(int64(x.Actor.TenantID)), r.BookID(x.Actor.BookID),
		r.RevisionIDIn(ids...), r.KindIn("NAME", "REVIEW", "CARD", "OLD_STAFF"), condition).Order(r.ByID()).Modify(x.reviewJoins).All(x.ctx)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	// 先按修订及用途分组，再一次收齐开放来源。
	groups := x.groupReviews(s, byID, rows, prior > 0)
	return groups, x.reviewJobs(groups)
}

// groupReviews 同一候选的多份工作不能产生重复行。
func (x *workSession) groupReviews(s *oldStaffSession, owners map[int64]*caseOwners, rows []*ent.HcmPerReview, history bool) []*reviewSet {
	byKind := map[string]*reviewSet{}
	lookup := map[int64]*reviewSet{}
	var groups []*reviewSet
	for _, r := range rows {
		o := owners[r.RevisionID]
		if o == nil || !history && r.Kind == "NAME" && valueOf(r.MatchEpoch) != o.docket.MatchEpoch {
			continue
		}
		key := fmt.Sprint(r.RevisionID, r.Kind)
		if byKind[key] == nil {
			byKind[key] = x.newReviewSet(s, o, r)
			groups = append(groups, byKind[key])
		}
		// 多份工作均进入覆盖检查。
		byKind[key].include(r, lookup[r.ID] == nil)
		lookup[r.ID] = byKind[key]
	}
	return groups
}

// newReviewSet 仅构造授权输入，明确区分原稿版本和核对代次。
func (x *workSession) newReviewSet(s *oldStaffSession, o *caseOwners, r *ent.HcmPerReview) *reviewSet {
	d := o.docket
	n, _ := r.Value("review_no")
	no, _ := n.(int64)
	rev := &ent.HcmRevision{ID: d.RevisionID, TenantID: d.TenantID, BookID: d.BookID, RevisionNo: int32(no)}
	t := &approvalTicket{ticket: &ticket{workSession: x, row: rev, record: &ent.HcmCase{ID: d.CaseID}}, owners: o, aliases: s.aliases}
	t.setDispatchBody(d, r.ActorKey)
	if t.body.Data.ArrivalDate == nil {
		t.body.Data.ArrivalDate = &s.day
	}
	g := &reviewSet{approvalTicket: t, staff: s, kind: r.Kind, stores: []int64{d.OrgID}}
	// 原件内的多店名单须逐店核权。
	if d.Kind == "REVIEW" && json.Unmarshal(d.Form, &g.opening) == nil {
		g.stores = append(g.stores, g.opening.Stores...)
		g.excluded = append(g.excluded, g.opening.Actor, g.opening.Subject)
	}
	if r.Kind == "REVIEW" {
		g.kind = "OPENING"
	}
	return g
}

// include 员工与委托提出人均不能处置本人事项。
func (g *reviewSet) include(r *ent.HcmPerReview, first bool) {
	g.addReviewPool(r)
	if first {
		g.rows = append(g.rows, r)
		key, _ := r.Value("candidate_key")
		person, _ := key.(string)
		for _, v := range []string{r.ActorKey, valueOf(r.PrincipalKey), person} {
			if v != "" {
				g.excluded = append(g.excluded, v)
			}
		}
	}
	// 每位候选的所有在职店都进入核权。
	for _, name := range []string{"candidate_primary", "candidate_store", "candidate_other"} {
		v, _ := r.Value(name)
		if id, ok := v.(int64); ok && id > 0 && !slices.Contains(g.stores, id) {
			g.stores = append(g.stores, id)
		}
	}
}

// addReview 不返回手机号、卡号、原册内容及其他候选人资料。
func (g *reviewSet) addReview(out *api.WorkDesk, q *api.DeskQuery) {
	d, r := g.owners.docket, g.rows[0]
	title := map[string]string{"NAME": "同名核对", "CARD": "银行卡核对", "OLD_STAFF": "核实原工号", "OPENING": "启用名单核对"}[g.kind]
	i := &api.WorkItem{Kind: g.kind, CaseId: d.CaseID, Revision: g.row.RevisionNo, RevisionId: fmt.Sprint(d.RevisionID), Version: d.Version, Generation: r.Generation,
		Business: "PER", Title: title, State: "BLOCKED", Actions: []string{"REVIEW_CANDIDATES"}, DocumentKind: &d.Kind, BlockedStep: &title, ResultRef: fmt.Sprint(r.ID)}
	i.SubmittedAt = proto.String(r.CreatedAt.UTC().Format(time.RFC3339))
	i.BlockedSince = proto.String(r.UpdatedAt.UTC().Format(time.RFC3339))
	i.BlockedKind, i.Reason = proto.String(g.kind+"_REVIEW"), "原核对人已无法继续，请重新核对人员资格"
	// 缺照片时仍需合格人员复核，处置人无权直接查阅照片。
	if g.kind == "NAME" {
		i.BlockedKind = proto.String("NAME_RECHECK")
	}
	if g.missingPhoto() {
		i.BlockedKind, i.Reason = proto.String("NAME_PHOTO_MISSING"), "同名重核缺少照片，需补充核验依据"
	}
	i.BlockedReason, i.NextStep = &i.Reason, proto.String("查看当前合格核对人")
	if deskFilter(q, i, fmt.Sprint(d.OrgID), title) {
		addWorkStatus(out, q.Tab, i, true)
	}
}

// missingPhoto 只说明确实没有照片的同名候选。
func (g *reviewSet) missingPhoto() bool {
	return g.kind == "NAME" && slices.ContainsFunc(g.rows, func(r *ent.HcmPerReview) bool {
		return valueOf(r.PhotoState) == "NEVER" || valueOf(r.PhotoState) == "PURGED"
	})
}
