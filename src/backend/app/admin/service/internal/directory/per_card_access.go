// 换卡核对按人员排他定位，并在同一事务内重算原单、参与人和有效来源。
package directory

import (
	"encoding/json"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// PendingCard 同一企业同一人员只允许一张在办换卡单，多行时不任选。
func (s *ProfileSession) PendingCard(person int64) (*ent.HcmPerReview, error) {
	o := s.Operator()
	row, err := s.Tx().HcmPerReview.Query().Where(r.TenantID(int64(o.Actor.TenantID)), r.BookID(o.Actor.BookID),
		r.Kind("CARD"), r.ObjectKey(fmt.Sprintf("card:%d", person)), r.StateIn("PENDING", "BLOCKED")).Only(s.Context())
	// 其他账套和已办结都只给空列表。
	if ent.IsNotFound(err) {
		return nil, nil
	}
	return row, err
}

// CardPartiesFor 待核、办理稿、修订、人员和依据必须属于同一笔申请。
func (s *ProfileSession) CardPartiesFor(person int64, row *ent.HcmPerReview) (CardParties, error) {
	parties, err := LockedCardParties(s.Context(), s.Tx(), s.Operator(), row)
	if err != nil {
		return CardParties{}, err
	}
	doc := parties.ticket.owners.docket
	// 企业、账套和人员不能从请求或旧来源推断。
	employee, err := s.Person(person)
	if err != nil && !ent.IsNotFound(err) {
		return CardParties{}, err
	}
	if err != nil || employee.TenantID != row.TenantID || employee.PersonKey != doc.SubjectKey {
		return CardParties{}, roles.ErrForbidden
	}
	return parties.verifyCardDocket(person, row)
}

// verifyCardDocket 关联待核行、原单和冻结修订。
func (parties CardParties) verifyCardDocket(person int64, row *ent.HcmPerReview) (CardParties, error) {
	doc, rev := parties.ticket.owners.docket, parties.ticket.row
	if doc.PersonID == nil || *doc.PersonID != person ||
		doc.TenantID != row.TenantID || doc.BookID != row.BookID || doc.RevisionID != row.RevisionID || doc.CaseID != rev.CaseID ||
		row.ObjectKey != fmt.Sprintf("card:%d", person) || doc.BasisDigest != row.BasisDigest {
		return CardParties{}, roles.ErrForbidden
	}
	// 冻结载荷和待核依据必须一致。
	var body struct {
		Basis string `json:"basis"`
	} // 修订摘要
	if json.Unmarshal(rev.Payload, &body) != nil || body.Basis == "" || body.Basis != row.BasisDigest {
		return CardParties{}, roles.ErrForbidden
	}
	return parties, nil
}

// CurrentCardSource 按当前成员及绑定一次取齐来源，只选覆盖全部工作的独立授权。
func (s *ProfileSession) CurrentCardSource(person int64, row *ent.HcmPerReview) (*ent.HcmPerTaskPool, error) {
	parties, err := s.CardPartiesFor(person, row)
	if err != nil {
		return nil, err
	}
	works, err := s.Works(person, s.Now())
	if err != nil {
		return nil, err
	}
	// 同一核对授权须完整覆盖现有工作和原照。
	grants, err := s.CheckCardGrants(row.ActorKey, parties.Subject(), works)
	if err != nil {
		return nil, err
	}
	pools, err := s.cardPoolRows(row)
	if err != nil {
		return nil, err
	}
	return parties.chooseCardSource(pools, grants, works)
}

// cardPoolRows 按代次、经办资格及回执阶段批量查询候选。
func (s *ProfileSession) cardPoolRows(row *ent.HcmPerReview) ([]*ent.HcmPerTaskPool, error) {
	// 稳定保留同一来源，避免将多份局部许可拼接。
	o := s.Operator()
	query := s.Tx().HcmPerTaskPool.Query().Where(p.TenantID(row.TenantID), p.BookID(row.BookID), p.ReviewID(row.ID),
		p.Generation(row.Generation), p.MemberID(int64(o.Actor.MembershipID)), p.BindingID(o.Binding), p.ActorKey(o.Person))
	// 结案回看与同键退回重放只核已关闭的历史来源。
	if row.State == "RETURNED" || row.State == "PASSED" {
		query.Where(p.ClosedAtNotNil())
	} else {
		query.Where(p.ClosedAtIsNil())
	}
	return query.Order(ent.Asc(p.FieldID)).All(s.Context())
}

// chooseCardSource 来源同时匹配委托关系、代次及入池时工作摘要。
func (a CardParties) chooseCardSource(pools []*ent.HcmPerTaskPool, grants []per.ProfileGrant, works []ProfileWork) (*ent.HcmPerTaskPool, error) {
	ids := make([]int64, 0, len(works))
	for _, work := range works {
		ids = append(ids, work.Use.Work)
	}
	// 查询已经限制实际成员、绑定及自然人。
	for _, pool := range pools {
		if pool.BasisDigest != orgDigest(pool.ReviewID, pool.Generation, ids, pool.SourceKey) {
			continue
		}
		for _, g := range grants {
			if g.Member == pool.MemberID && g.Binding == pool.BindingID && g.Actor == pool.ActorKey && g.Principal == valueOf(pool.PrincipalKey) &&
				g.Authority == pool.SourceKey && a.Eligible(g, ids) {
				return pool, nil
			}
		}
	}
	return nil, roles.ErrForbidden
}
