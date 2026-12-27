// 换卡与同名核对共用原单参与历史和企业内核准别名。
package directory

import (
	"context"
	"maps"
	"slices"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// CardParties 仅限已持锁的本次核对事务复用，不随任务交付给客户端。
type CardParties struct {
	ticket   *approvalTicket // 实际原单和历任经办
	excluded []string        // 含本人、提交和代理的回避集合
}

// LockedCardParties 从原单和核对行取人。缺原单、接手记录或身份时不能缩小回避集合。
func LockedCardParties(ctx context.Context, tx *ent.Tx, o data.EntryOperator, r *ent.HcmPerReview) (CardParties, error) {
	if tx == nil || r == nil || r.Kind != "CARD" || r.TenantID != int64(o.Actor.TenantID) || r.BookID != o.Actor.BookID {
		return CardParties{}, roles.ErrConflict
	}
	x := &workSession{ctx: ctx, Editor: roles.Editor{Tx: tx, Actor: o.Actor}}
	t, err := x.reviewParties(r.RevisionID)
	if err != nil {
		return CardParties{}, err
	}
	h, ok := t.currentHandler()
	d := t.owners.docket
	// 只认当前换卡原单，不能从另一张单借身份。
	if !ok || d.Kind != "CARD" || t.row.FormKey != "card" || d.SubjectKey == "" || valueOf(t.row.SubjectKey) != d.SubjectKey {
		return CardParties{}, roles.ErrConflict
	}
	all := append(slices.Collect(maps.Keys(t.owners.people)), h.PersonKey, r.ActorKey)
	if r.PrincipalKey != nil {
		all = append(all, *r.PrincipalKey)
	}
	return CardParties{ticket: t, excluded: all}, nil
}

// Subject 已核对的员工身份，供同一事务校验整卡资料。
func (p CardParties) Subject() string {
	return p.ticket.owners.docket.SubjectKey
}

// Eligible 入池筛选、核对决定和失权重评只用这一套回避规则。
func (p CardParties) Eligible(g per.ProfileGrant, works []int64) bool {
	t := p.ticket
	if t == nil || !g.Covers("checkCard", works) || !g.SameAuthority(g) {
		return false
	}
	// 同名核对使用的经办及接手回避覆盖整条原单。
	if t.owners.excluded(g.Actor, t.aliases) || g.Principal != "" && t.owners.excluded(g.Principal, t.aliases) {
		return false
	}
	// 再比较委托双方的完整别名链和原申请实际提交人。
	return g.Independent(t.aliases, p.excluded)
}
