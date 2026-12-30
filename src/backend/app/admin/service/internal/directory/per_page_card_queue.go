// 换卡核对只向本代的有效来源交付待核定位，不把卡号带到工作台。
package directory

import (
	"encoding/json"
	"entgo.io/ent/dialect/sql"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	v "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/per"
	"google.golang.org/protobuf/proto"
	"maps"
	"slices"
	"time"
)

// deskCard 一行是本人待核的一份独立授权来源。
type deskCard struct {
	Review     int64     // 核对号
	Generation int32     // 核对代次
	Source     string    // 入池依据
	Digest     string    // 来源摘要
	Principal  *string   // 核对人委托
	Maker      string    // 经办人
	Agent      *string   // 提交委托
	Basis      string    // 申请摘要
	Object     string    // 申请人定位
	Submitted  time.Time // 提交时刻
	Revision   int64     // 原修订
	Docket     int64     // 原单
	Payload    []byte    // 冻结的范围与授权
}

// deskSubmission 只解本次工作范围和提交人依据。
type deskSubmission struct {
	Basis     string           // 当次依据
	Works     []int64          // 冻结工作
	Subject   string           // 员工
	Submitter per.ProfileGrant // 原提交人
}

// joinCardReview 限制企业、账套、人员、原单和当代状态。
func joinCardReview(q *sql.Selector) {
	review, rev := sql.Table(r.Table), sql.Table(v.Table)
	q.Join(review).On(q.C(p.FieldReviewID), review.C(r.FieldID)).On(q.C(p.FieldGeneration), review.C(r.FieldGeneration))
	q.On(q.C(p.FieldTenantID), review.C(r.FieldTenantID)).On(q.C(p.FieldBookID), review.C(r.FieldBookID))
	q.Where(sql.And(sql.EQ(review.C(r.FieldKind), "CARD"), sql.EQ(review.C(r.FieldState), "PENDING")))
	// 修订和待核行只在同一选账内配对。
	q.Join(rev).On(review.C(r.FieldRevisionID), rev.C(v.FieldID)).On(q.C(p.FieldTenantID), rev.C(v.FieldTenantID)).On(q.C(p.FieldBookID), rev.C(v.FieldBookID))
	q.Where(sql.EQ(rev.C(v.FieldFormKey), "card"))
	q.Select(q.C(p.FieldGeneration), rev.C(v.FieldPayload))
	q.AppendSelectAs(q.C(p.FieldSourceKey), "source").AppendSelectAs(q.C(p.FieldBasisDigest), "digest").AppendSelectAs(q.C(p.FieldPrincipalKey), "principal")
	q.AppendSelectAs(review.C(r.FieldID), "review").AppendSelectAs(review.C(r.FieldActorKey), "maker").AppendSelectAs(review.C(r.FieldPrincipalKey), "agent")
	q.AppendSelectAs(review.C(r.FieldBasisDigest), "basis").AppendSelectAs(review.C(r.FieldObjectKey), "object").AppendSelectAs(review.C(r.FieldCreatedAt), "submitted")
	q.AppendSelectAs(rev.C(v.FieldID), "revision").AppendSelectAs(rev.C(v.FieldCaseID), "docket")
}

// cardTasks 从本人所有开放来源取人，重叠来源在复权后按核对号去重。
func (x *workSession) cardTasks(out *api.WorkDesk, q *api.DeskQuery, all []*approvalTicket) error {
	if x.me == nil || q.Matter != "" && q.Matter != "银行卡核对" {
		return nil
	}
	var tasks []deskCard
	err := x.Tx.HcmPerTaskPool.Query().Where(p.TenantID(int64(x.Actor.TenantID)), p.BookID(x.Actor.BookID), p.MemberID(int64(x.me.MembershipID)), p.BindingID(x.me.BindingID), p.ActorKey(x.me.Person), p.ReviewIDNotNil(), p.ClosedAtIsNil()).Modify(joinCardReview).Scan(x.ctx, &tasks)
	if err != nil || len(tasks) == 0 {
		return err
	}
	// 复用本次工作台的原单经办链和回避关系。
	batch := &cardBatch{ProfileSession: &ProfileSession{x: x}}
	if err = batch.prepareCards(tasks, all); err != nil {
		return err
	}
	batch.addVisible(tasks, out, q)
	return nil
}

// addVisible 同一核对人可能同时有直授和代理，按同一核对号计一次。
func (batch *cardBatch) addVisible(tasks []deskCard, out *api.WorkDesk, q *api.DeskQuery) {
	seen := map[int64]bool{}
	for _, row := range tasks {
		if seen[row.Review] || !batch.visible(row) {
			continue
		}
		seen[row.Review] = true
		batch.addCard(row, out, q)
	}
}

// cardBatch 在同一次选账内复用当前工作和经办历史。
type cardBatch struct {
	names           map[int64]string        // 当前人员根上的员工姓名
	subjects        map[int64]string        // 当前根身份
	*ProfileSession                         // 实时核验
	aliases         map[string]string       // 别名
	jobs            map[int64][]ProfileWork // 当前有效工作
}

// prepareCards 加载全部待核员工的在职工作，不按行重查。
func (b *cardBatch) prepareCards(rows []deskCard, all []*approvalTicket) error {
	var err error
	if len(all) > 0 {
		b.aliases = all[0].aliases
	} else if b.aliases, err = b.x.approvalAliases(); err != nil {
		return err
	}
	if err = b.x.approvalDelegates(); err != nil {
		return err
	}
	var ids []int64
	// 无当前经办记录时不从请求或历史载荷猜人。
	for _, row := range rows {
		if owner := b.x.deskOwners[row.Docket]; owner != nil && owner.docket.Kind == "CARD" {
			ids = append(ids, valueOf(owner.docket.PersonID))
		}
	}
	b.jobs, err = b.cardJobs(ids)
	return err
}

// visible 代次、原人、原工作和双方授权任一变化都不返回。
func (b *cardBatch) visible(row deskCard) bool {
	o := b.x.deskOwners[row.Docket]
	if o == nil || o.docket.Kind != "CARD" || o.docket.RevisionID != row.Revision || o.docket.BasisDigest != row.Basis {
		return false
	}
	id := valueOf(o.docket.PersonID)
	var s deskSubmission
	if row.Object != fmt.Sprintf("card:%d", id) || json.Unmarshal(row.Payload, &s) != nil || s.Subject != b.subjects[id] || s.Subject != o.docket.SubjectKey || s.Basis != row.Basis {
		return false
	}
	works := b.jobs[id]
	// 一份完整来源必须覆盖同一组在职工作。
	if !b.currentMaker(s, row, works) {
		return false
	}
	return b.checkParties(o, row, works)
}

// checkParties 与单笔核对一样只追加实际存在的代理人。
func (b *cardBatch) checkParties(o *caseOwners, row deskCard, works []ProfileWork) bool {
	t := &approvalTicket{ticket: &ticket{workSession: b.x, row: &ent.HcmRevision{ID: row.Revision}}, owners: o, aliases: b.aliases}
	h, ok := t.currentHandler()
	if !ok {
		return false
	}
	parties := CardParties{ticket: t, excluded: append(slices.Collect(maps.Keys(o.people)), h.PersonKey, row.Maker)}
	if row.Agent != nil {
		parties.excluded = append(parties.excluded, *row.Agent)
	}
	return b.independent(row, parties, works)
}

// currentMaker 核对时不得继承已撤回的提交授权。
func (b *cardBatch) currentMaker(s deskSubmission, row deskCard, works []ProfileWork) bool {
	if len(works) == 0 || len(works) != len(s.Works) || s.Submitter.Actor != row.Maker {
		return false
	}
	for i, w := range works {
		if w.Use.Work != s.Works[i] {
			return false
		}
	}
	// 保持提交时原始授权和工作次序。
	scope := GrantScope{Action: "requestCard", Subject: s.Subject, Works: works, Fields: map[string]string{"bank.name": "read", "bank.number": "read", "bank.photo": "original"}}
	grants, err := b.MemberGrants(s.Submitter.Member, scope)
	for _, g := range grants {
		if g.Covers(scope.Action, s.Works) {
			return err == nil && s.Submitter.SameAuthority(g)
		}
	}
	return false
}

// independent 与正式核对共用来源摘要和自然人回避。
func (b *cardBatch) independent(row deskCard, a CardParties, works []ProfileWork) bool {
	m := b.x.me
	pool := &ent.HcmPerTaskPool{ReviewID: &row.Review, Generation: row.Generation, MemberID: int64(m.MembershipID), BindingID: m.BindingID, ActorKey: m.Person, PrincipalKey: row.Principal, SourceKey: row.Source, BasisDigest: row.Digest}
	grants, err := b.CheckCardGrants(row.Maker, a.Subject(), works)
	if err != nil {
		return false
	}
	_, err = a.chooseCardSource([]*ent.HcmPerTaskPool{pool}, grants, works)
	return err == nil
}

// addCard 列表只返回本次核对的必要定位，取件时仍须重查所有依据。
func (b *cardBatch) addCard(row deskCard, out *api.WorkDesk, q *api.DeskQuery) {
	d := b.x.deskOwners[row.Docket].docket
	i := &api.WorkItem{PersonId: proto.String(fmt.Sprint(*d.PersonID)), Kind: "CARD", ResultRef: fmt.Sprint(row.Review), Generation: row.Generation, Title: "银行卡核对", State: "PENDING", Business: "PER", Pending: true, Actions: []string{"CHECK_CARD"}}
	// visible 已逐份工作核准同一来源的姓名读权，筛选只用将要展示的值。
	if name := b.names[*d.PersonID]; name != "" {
		i.EmployeeName = proto.String(name)
	}
	i.RequiredAction = proto.String("核对银行卡")
	i.SubmittedAt = proto.String(row.Submitted.UTC().Format(time.RFC3339))
	if deskFilter(q, i, fmt.Sprint(d.OrgID), i.Title) {
		addWork(out, q.Tab, i)
	}
}
