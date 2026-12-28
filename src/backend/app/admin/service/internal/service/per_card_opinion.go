// 核对意见与经办换卡理由分开密封，只允许按本代结论回看。
package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// sealOpinion 普通人工核对不额外要求说明，提供了意见则必须合法且密封成功。
func (c *cardChecks) sealOpinion(row *ent.HcmPerReview, raw string) error {
	if raw == "" {
		return nil
	}
	text, ok := per.ProfileText(strings.TrimSpace(raw), 500)
	if !ok {
		return roles.ErrInvalid
	}
	ctx, tx := c.session.Context(), c.session.Tx()
	doc, err := tx.HcmPerDocket.Query().Where(d.TenantID(row.TenantID), d.BookID(row.BookID), d.RevisionID(row.RevisionID), d.PersonID(c.target.Person), d.Kind("CARD")).Only(ctx)
	if err != nil {
		return roles.ErrConflict
	}
	// 只使用本次核对命令和原单主体，不能借用经办人的申请理由。
	use := data.SecretUse{Tenant: row.TenantID, Book: row.BookID, Case: doc.CaseID, Command: c.command, Person: c.target.Person, Subject: doc.SubjectKey, Company: doc.CompanyKey, Scope: data.CardOpinionScope}
	return c.writeOpinion(use, text)
}

// writeOpinion 将规范化意见写入当前企业的受控资料库，完成后清空临时字节。
func (c *cardChecks) writeOpinion(use data.SecretUse, text string) error {
	body := []byte(text)
	defer clear(body)
	c.store.Session = c.session.Operator().Actor
	ref, err := c.store.Write(c.session.Context(), c.session.Tx(), data.SecretWrite{Use: use, Item: "REASON", Plain: body})
	if err != nil {
		return err
	}
	c.reason = &ref.ID
	return nil
}

// returnProof 退回不签发看过原件的证明，独立存退回命令、来源和意见引用。
func (c cardReturn) returnProof(s *directory.ProfileSession, row *ent.HcmPerReview, command int64) (data.CardClose, error) {
	checks := cardChecks{session: s, store: c.store, target: directory.ProfileTarget{Person: c.person}, command: command}
	if err := checks.sealOpinion(row, c.request.GetReason()); err != nil {
		return data.CardClose{}, err
	}
	key := (&cardConfirm{session: s, row: row, pool: c.pool}).reviewKey()
	raw, err := json.Marshal(map[string]any{"review": row.ID, "generation": row.Generation, "revision": row.RevisionID, "pool": c.pool.ID, "verdict": "RETURNED", "reasonRef": checks.reason})
	if err != nil {
		return data.CardClose{}, err
	}
	proof, err := checks.evidence(s.Context(), s.Tx(), key, raw)
	if err != nil {
		return data.CardClose{}, err
	}
	return data.CardClose{ID: row.ID, Expected: row.Version, Generation: row.Generation, At: s.Now(), Command: command, Reason: *checks.reason, Proof: proof, Pool: c.pool}, nil
}

// cardDecision 只点查一代结论，不能从列表批量取出说明。
func (s *Platform) cardDecision(ctx context.Context, a directory.SelfAccess, in *api.CardReviewQuery, person int64) (*api.CardReviewListReply, error) {
	id, err := cardTarget(in.GetReviewId())
	if err != nil || in.GetGeneration() <= 0 || s.Materials == nil {
		return nil, roles.ErrInvalid
	}
	out := &api.CardReviewListReply{}
	err = a.Profile(ctx, directory.ProfileTarget{Person: person}, false, func(session *directory.ProfileSession) error {
		o := session.Operator()
		row, e := session.Tx().HcmPerReview.Query().Where(r.TenantID(int64(o.Actor.TenantID)), r.BookID(o.Actor.BookID), r.Kind("CARD"), r.ObjectKey(fmt.Sprintf("card:%d", person)),
			r.ID(id), r.Generation(in.GetGeneration()), r.StateIn("RETURNED", "PASSED")).Only(session.Context())
		if e != nil {
			return roles.ErrForbidden
		}
		// 读取前复验当前人员范围与字段，历史参与本身不授予读权。
		out.Decision, e = cardOpinion(session, row, person, s.Materials(row.TenantID))
		return e
	})
	return out, err
}

// cardOpinion 当前仍有整卡查看权的原经办或实际核对人可以回看。
func cardOpinion(s *directory.ProfileSession, row *ent.HcmPerReview, person int64, store data.SecretRepo) (*api.CardReviewDecision, error) {
	parties, err := s.CardPartiesFor(person, row)
	if err != nil {
		return nil, roles.ErrForbidden
	}
	o := s.Operator()
	if row.ActorKey == o.Person && row.MemberID == int64(o.Actor.MembershipID) && row.BindingID == o.Binding {
		if !cardMakerRead(s, person, parties.Subject()) {
			return nil, roles.ErrForbidden
		}
	} else if !cardCheckerRead(s, person, row) {
		return nil, roles.ErrForbidden
	}
	// 普通通过可能没有意见，返回结论即可。
	out := &api.CardReviewDecision{ReviewId: fmt.Sprint(row.ID), Generation: row.Generation, State: row.State}
	if row.ReasonRef != nil {
		store.Session = o.Actor
		q := data.CardOpinionRead{Person: person, Binding: o.Binding, Review: row}
		out.Reason, err = store.CardOpinion(s.Context(), s.Tx(), q)
	}
	return out, err
}

// cardMakerRead 按当前全部工作核一份完整授权，并排除员工本人及代理。
func cardMakerRead(s *directory.ProfileSession, person int64, subject string) bool {
	works, err := s.Works(person, s.Now())
	if err != nil {
		return false
	}
	grants, err := s.Grants("requestCard", subject, works, profileFields("CARD"))
	if err != nil {
		return false
	}
	// 回看沿用在职人员换卡回避规则，不能跨来源拼接工作范围。
	aliases, err := s.Aliases()
	if err != nil {
		return false
	}
	ids := profileWorkIDs(works)
	for _, g := range grants {
		if g.Covers("requestCard", ids) && g.Independent(aliases, []string{subject}) {
			return true
		}
	}
	return false
}

// cardCheckerRead 原核对人的来源和委托双方仍须有效，其他候选不能借阅。
func cardCheckerRead(s *directory.ProfileSession, person int64, row *ent.HcmPerReview) bool {
	p, err := s.CurrentCardSource(person, row)
	return err == nil && row.SourceKey != nil && p.SourceKey == *row.SourceKey && row.CheckActorKey != nil && *row.CheckActorKey == p.ActorKey &&
		row.CheckBindingID != nil && *row.CheckBindingID == p.BindingID && row.CheckMemberID != nil && *row.CheckMemberID == p.MemberID
}
