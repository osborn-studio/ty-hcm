// 原单冲突沿用工作台当前可见范围，不能从办理账套借权。
package directory

import (
	"fmt"
	"time"

	v "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// MatterConflict 只保留工作台允许展示的单号和日期。
type MatterConflict struct {
	caseID int64  // 原单不可见时为零。
	day    string // 原单业务日。
}

// Error 事务和日志只记录通用错误。
func (c MatterConflict) Error() string { return ErrConflict.Error() }

// Unwrap 保持原有冲突分类。
func (c MatterConflict) Unwrap() error { return ErrConflict }

// Message 只有原单和业务日都已核实才提示定位信息。
func (c MatterConflict) Message() string {
	if c.caseID == 0 {
		return "请联系有权限的 HR 办理"
	}
	return fmt.Sprintf("与单据 %d（%s）冲突，请先核对原单后再办理。", c.caseID, c.day)
}

// blockedBy 以锁内命中的修订定位原单，不接受请求中的单号和日期。
func (x *workSession) blockedBy(revision int64) error {
	row, err := x.Tx.HcmRevision.Query().Where(v.TenantID(int64(x.Actor.TenantID)), v.ID(revision)).Select(v.FieldID, v.FieldBookID, v.FieldCaseID).Only(x.ctx)
	if err != nil {
		return MatterConflict{}
	}
	other := x.conflictDesk(row.BookID)
	if other == nil {
		return MatterConflict{}
	}
	return other.visibleConflict(row.CaseID, revision)
}

// visibleConflict 按当前版核对本人、待办和已办资格，旧版或不可见均不透露任何明细。
func (x *workSession) visibleConflict(id, revision int64) error {
	rows, err := x.approvalTickets(id)
	if err != nil || len(rows) != 1 || rows[0].row.ID != revision {
		return MatterConflict{}
	}
	item := rows[0].approvalItem()
	if item == nil {
		return MatterConflict{}
	}
	if _, err = time.Parse(time.DateOnly, item.EffectiveOn); err != nil {
		return MatterConflict{}
	}
	return MatterConflict{caseID: item.CaseId, day: item.EffectiveOn}
}

// conflictDesk 在同一事务独立重验目标账套，不改变登录选择或复用本账的委托。
func (x *workSession) conflictDesk(book int64) *workSession {
	a := x.Actor
	if book == a.BookID {
		return x
	}
	k := scopeproof.Key{TenantID: a.TenantID, BookID: book, MembershipID: a.MembershipID, UserID: a.UserID, Epoch: a.Epoch, At: x.Now}
	team, err := scopeproof.TeamAt(x.ctx, x.Tx.Client(), k)
	if err != nil {
		return nil
	}
	me := team.Members[a.MembershipID]
	if me == nil || x.me == nil || workActor(me) != workActor(x.me) || me.UserID != a.UserID {
		return nil
	}
	return x.otherDesk(team, me, book)
}

// otherDesk 只读原单工作台，不继承主账的审批规则、组织树或代办资格。
func (x *workSession) otherDesk(team scopeproof.Team, me *scopeproof.Colleague, book int64) *workSession {
	other := &workSession{ctx: x.ctx, Editor: x.Editor, team: team, me: me}
	other.Actor.BookID = book
	if other.loadTree() != nil || other.loadRules() != nil || other.sources() != nil {
		return nil
	}
	return other
}
