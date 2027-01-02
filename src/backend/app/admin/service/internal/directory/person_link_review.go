// 通过时按锁内数据把清单上的每一项重新核一遍，任何一项不符都不写。退回和撤回只结束申请。
package directory

import (
	"context"
	"errors"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/accounts"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// Approve 通过后关联立即生效，旧登录失效，原有授权按现有规则收回。
func (p PersonLinks) Approve(ctx context.Context, in *api.PersonLinkApproval) (*api.PersonLinkReceipt, error) {
	var out *api.PersonLinkReceipt
	// 目标账号和提交人都先锁住，核对期间不能停用、换绑或撤权。
	op := roles.AccountOperation{Write: true, Related: p.involved(in.GetId())}
	err := p.run(ctx, op, func(x *linkSession) error {
		// 版本号由清单给出，证明核对人看过现在的内容。
		if in.GetId() <= 0 || in.GetRevision() == "" || len(in.GetRevision()) > 128 {
			return LinkInvalid
		}
		// 已经办成的同一次通过直接返回原结果。
		a, err := x.decided(in.GetId(), linkApprove, grantbasis.Digest([]any{linkApprove, in.GetId()}))
		if err == nil && a.done == nil {
			err = x.approve(&a, in)
		}
		if err == nil {
			out = a.receipt()
		}
		return err
	})
	return out, err
}

// involved 锁账号前先取申请涉及的两个账号。申请不存在时不在这里报错，由锁内统一处理。
func (p PersonLinks) involved(id int64) func(context.Context, *ent.Tx) ([]uint32, error) {
	return func(ctx context.Context, tx *ent.Tx) ([]uint32, error) {
		ctx = viewer.NewSystemViewerContext(ctx)
		rows, err := offers(tx.Client(), p.UserEditor.Actor.TenantID).Where(hcmcommand.ID(id)).All(ctx)
		if err != nil || len(rows) == 0 {
			return nil, err
		}
		return linkAccounts(rows[0])
	}
}

// decided 读出申请并识别重复办理。同一人重复提交同一处理返回原结果，已被别人处理或处理方式不同时拒绝。
func (x *linkSession) decided(id int64, action, digest string) (linkApply, error) {
	a, err := x.open(id)
	if err != nil || a.done == nil {
		return a, err
	}
	if a.done.ActionCode != action || a.done.RequestDigest != digest || a.done.ActorKey != x.principal() {
		return a, LinkClosed
	}
	return a, nil
}

// approve 先按清单同一组判断核对，再用新授权待核的规则复验提交人，最后核对看到的内容和姓名。
func (x *linkSession) approve(a *linkApply, in *api.PersonLinkApproval) error {
	f, err := x.facts([]linkApply{*a})
	if err != nil {
		return err
	}
	if reason := f.refusal(*a); reason != "" {
		return reason
	}
	if err = x.confirm(a.cmd); err != nil {
		return err
	}
	// 核对人看到的必须是现在的内容。
	v := f.view(*a)
	if v.Revision != in.GetRevision() {
		return LinkChanged
	}
	// 姓名不一致时必须由核对人明确确认。
	if v.NameDiffers && !in.GetAcceptNameDifference() {
		return LinkName
	}
	return x.link(a, f.people.find(a.detail), v)
}

// confirm 提交人此刻仍须是另一位有资格的自然人，规则与新授权待核相同。
func (x *linkSession) confirm(offer *ent.HcmCommand) error {
	err := x.review.Confirm(offer)
	if errors.Is(err, roles.ErrForbidden) {
		return LinkSubmitter
	}
	return err
}

// link 关联、处理记录、申请办结和企业版本在同一事务内写入，任何一步失败都整体撤销。收回的数量就是核对人刚看到的数量。
func (x *linkSession) link(a *linkApply, s *linkStaff, v *api.PersonLink) error {
	err := x.bind(a, s)
	if err != nil {
		return err
	}
	out := linkResult{Application: a.cmd.ID, User: a.detail.User, NameDiffers: v.NameDiffers, Evidence: s.evidence,
		Assignments: v.Assignments, Delegations: v.Delegations}
	if err = x.settle(a, linkApprove, grantbasis.Digest([]any{linkApprove, a.cmd.ID}), out); err != nil {
		return err
	}
	return x.Tx.HcmTenantGuard.UpdateOneID(int64(x.Actor.TenantID)).AddVersion(1).Exec(x.ctx)
}

// bind 复用账号办理的同一个写入，只换成已核对的依据。合并过的人一律写保留档案的标识。
func (x *linkSession) bind(a *linkApply, s *linkStaff) error {
	d, ref := a.detail, a.object()
	e := x.Editor
	e.Digest = a.cmd.RequestDigest
	_, err := accounts.ApplyReviewed(x.ctx, e, accounts.Reviewed{
		Change: accounts.Change{ID: d.User, ExpectedVersion: d.Version, Action: d.Action, RequestKey: ref, Reason: d.Reason, PersonKey: s.key},
		Person: accounts.Person{TenantID: x.Actor.TenantID, PersonKey: s.key, Name: s.shown(), EvidenceRef: ref},
		Review: accounts.Review{Application: a.cmd.ID, Submitter: a.first.UserID, Reviewer: x.Actor.UserID, SubmittedAt: a.cmd.CreatedAt.UTC(), ReviewedAt: x.Now.UTC()},
	})
	// 锁内已经核对过，仍不一致时按账号有变化处理。
	switch {
	case errors.Is(err, accounts.ErrLastAdmin):
		return LinkLastAdmin
	case errors.Is(err, accounts.ErrConflict), errors.Is(err, accounts.ErrNotFound):
		return LinkAccount
	}
	return err
}

// settle 登记处理结果并把申请改为办结。申请已不是待核时整体撤销。
func (x *linkSession) settle(a *linkApply, action, digest string, out linkResult) error {
	cmd, err := x.record(linkRecord{action: action, object: a.object(), key: "decision", digest: digest, outcome: "COMPLETED", result: a.object(), detail: out})
	if err != nil {
		return err
	}
	a.done, a.result = cmd, out
	err = x.Tx.HcmCommand.UpdateOne(a.cmd).Where(hcmcommand.Outcome("ACCEPTED")).SetOutcome("COMPLETED").Exec(x.ctx)
	if ent.IsNotFound(err) {
		return LinkClosed
	}
	return err
}

// Return 退回不要求看得到这名员工，但必须写原因，也不能由提交人自己退回。
func (p PersonLinks) Return(ctx context.Context, in *api.PersonLinkReturn) (*api.PersonLinkReceipt, error) {
	reason, ok := linkText(in.GetReason(), 500)
	return p.close(ctx, linkClose{id: in.GetId(), action: linkReturn, reason: reason, valid: ok}, func(x *linkSession, a linkApply) error {
		if x.sameSubmitter(a) {
			return LinkSame
		}
		return nil
	})
}

// Withdraw 只有提交人的同一个账号可以撤回。
func (p PersonLinks) Withdraw(ctx context.Context, in *api.PersonLinkWithdrawal) (*api.PersonLinkReceipt, error) {
	return p.close(ctx, linkClose{id: in.GetId(), action: linkWithdraw, valid: true}, func(x *linkSession, a linkApply) error {
		if a.first.UserID != x.Actor.UserID {
			return LinkForbidden
		}
		return nil
	})
}

// linkClose 不通过的两种处理。
type linkClose struct {
	id     int64  // 申请号
	action string // 退回或撤回
	reason string // 退回原因
	valid  bool   // 填写内容是否符合要求
}

// close 只结束申请，不改账号、关联和授权，也不推进企业版本。
func (p PersonLinks) close(ctx context.Context, c linkClose, allow func(*linkSession, linkApply) error) (*api.PersonLinkReceipt, error) {
	var out *api.PersonLinkReceipt
	err := p.run(ctx, roles.AccountOperation{Write: true}, func(x *linkSession) error {
		if c.id <= 0 || !c.valid {
			return LinkInvalid
		}
		// 换了原因就不是同一次处理。
		digest := grantbasis.Digest([]any{c.action, c.id, c.reason})
		a, err := x.decided(c.id, c.action, digest)
		if err == nil && a.done == nil {
			// 退回和撤回各有资格要求，通过后才写处理结果。
			if err = allow(x, a); err == nil {
				err = x.settle(&a, c.action, digest, linkResult{Application: c.id, User: a.detail.User, Reason: c.reason})
			}
		}
		if err == nil {
			out = a.receipt()
		}
		return err
	})
	return out, err
}
