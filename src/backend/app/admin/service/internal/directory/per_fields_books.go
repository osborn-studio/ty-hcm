// 公司资料变更按实际业务账套评估各自在办。登录人、受理号及写入范围始终取原会话。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgclock"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// bookProof 仅替换本批核验上下文，重用同一事务和企业锁，所有账套合并到同一份预览。
func (x fieldQueue) bookProof(book int64, rows []*ent.HcmPerDocket) (string, error) {
	plan, session := *x.fieldPlan, *x.fieldSession
	if err := session.impactBook(book); err != nil {
		return "", err
	}
	plan.fieldSession = &session
	x.fieldPlan, x.rows = &plan, rows
	// 现有审批读取器按业务账套批量取真实原件、原经办与任务来源。
	if err := x.loadTickets(); err != nil {
		return "", err
	}
	proofs := make([]string, 0, len(rows))
	for _, row := range rows {
		proofs = append(proofs, x.count(row))
	}
	return orgDigest(book, x.day, x.team.Catalog, x.team.Members, proofs), nil
}

// impactBook 负责人已在登录账套核验。其他账套只按本企业真实主账回查整个团队，不改变选账或代办操作。
func (s *fieldSession) impactBook(book int64) error {
	if book == s.Actor.BookID {
		return nil
	}
	a := s.Actor
	k := scopeproof.Key{TenantID: a.TenantID, BookID: book, UserID: a.UserID, MembershipID: a.MembershipID, Epoch: a.Epoch, At: s.Now}
	team, err := scopeproof.TeamAt(s.ctx, s.Tx.Client(), k)
	if err != nil {
		return err
	}
	// 只用相同企业内本账套的核准目录和当地业务日。真实原单校验仍由原审批读取器完成。
	day, err := orgclock.Day(s.Now, team.Book.TimeZone)
	if err != nil {
		return err
	}
	x := &workSession{ctx: s.ctx, Editor: s.Editor, team: team, me: team.Members[a.MembershipID], approvalViews: s.approvalViews}
	x.Actor.BookID = book
	s.workSession, s.day = x, day
	return s.indexPeople()
}
