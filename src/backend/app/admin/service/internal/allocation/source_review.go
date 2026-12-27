// 原件缺证只接受同一账套两个独立管理员对完全相同内容的核实。
package allocation

import (
	"context"
	"fmt"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ProposeGrantSource 在原账套登记补证申请，尚不改变任何授权来源。
func (s *Store) ProposeGrantSource(ctx context.Context, a roles.Actor, in SourceRequest) (int64, error) {
	var id int64
	err := s.within(ctx, a, roles.AccountOperation{TargetID: in.User, Write: true}, func(x *operation) error {
		q := x.sourceProposal(in)
		old, err := q.prior()
		if err != nil {
			return err
		}
		if old != nil {
			id = old.ID
			return nil
		}
		// 待核原件必须属于实际已绑定的授予对象。
		if _, err = x.missingSource(in); err != nil {
			return err
		}
		cmd, err := q.accept(sourceHash(x.catalog.ManagerKey(a.UserID)))
		if err == nil {
			id = cmd.ID
		}
		return err
	})
	if err != nil {
		return 0, err
	}
	return id, nil
}

// sourceProposal 原批准申请不允许换版、换绑或修改其工作清单。
func (x *operation) sourceProposal(in SourceRequest) sourceCommand {
	return sourceCommand{x, "GRANT_SOURCE_OFFER", fmt.Sprintf("source:%s:%d", in.Kind, in.Row), in.Key, sourceHash(in)}
}

// ConfirmGrantSource 锁内重新核对原件与两个管理员，受理命令同时作为历史补件链接的命令。
func (s *Store) ConfirmGrantSource(ctx context.Context, a roles.Actor, in SourceRequest, offer int64) error {
	if offer <= 0 {
		return roles.ErrInvalid
	}
	return s.within(ctx, a, roles.AccountOperation{TargetID: in.User, Write: true}, func(x *operation) error {
		q := x.sourceProposal(in)
		if err := q.checkOffer(offer); err != nil {
			return err
		}
		q.action = "GRANT_SOURCE_CHECK"
		q.digest = sourceHash([]any{in, offer})
		if prior, err := q.prior(); err != nil || prior != nil {
			return err
		}
		return q.installSource(in, offer)
	})
}

// checkOffer 复核人不能是发起人、同一自然人的其他账号，或沿用已经失效的申请。
func (q sourceCommand) checkOffer(id int64) error {
	a := q.actor
	v, err := q.tx.HcmCommand.Query().Where(c.ID(id), c.TenantID(int64(a.TenantID)), c.BookID(a.BookID), c.ActionCode(q.action),
		c.ObjectKey(q.object), c.RequestKey(q.key), c.RequestDigest(q.digest), c.Outcome("COMPLETED")).Only(q.ctx)
	if err != nil {
		return roles.ErrConflict
	}
	first := roles.Actor{Admin: true, TenantID: a.TenantID, BookID: a.BookID}
	if _, err = fmt.Sscanf(v.ActorKey, "%d/%d/%d", &first.UserID, &first.MembershipID, &first.Epoch); err != nil {
		return roles.ErrForbidden
	}
	key := q.catalog.ManagerKey(first.UserID)
	// 同一人换号、原批准目录变更或撤权均需重新申请。
	if first.UserID == a.UserID || key == "" || sourceHash(key) != v.ResultRef {
		return roles.ErrForbidden
	}
	if err = q.distinct(key, q.catalog.ManagerKey(a.UserID)); err != nil {
		return err
	}
	if err = roles.ReviewManager(q.ctx, q.tx, first, q.now); err != nil {
		return err
	}
	prior := *q.operation
	prior.actor = first
	return prior.managerBinding(key)
}

// installSource 只允许从未有依据或仅有待核的授权追加真实依据。
func (q sourceCommand) installSource(in SourceRequest, id int64) error {
	g, err := q.missingSource(in)
	if err != nil {
		return err
	}
	cmd, err := q.accept(fmt.Sprintf("offer:%d", id))
	if err != nil {
		return err
	}
	// 待核历史不改写，修复记录不再复用其来源键。
	if err = q.endPending(g); err != nil {
		return err
	}
	g.Command = cmd.ID
	return grantbasis.Approved(q.ctx, q.tx, g, in.Evidence)
}

// distinct 已合并人员必须先使用保留的人员身份办理，禁止以旧关联分身复核。
func (x *operation) distinct(one, two string) error {
	if one == "" || two == "" || one == two {
		return roles.ErrForbidden
	}
	merged, err := x.tx.HcmPerPerson.Query().Where(p.TenantID(int64(x.actor.TenantID)), p.PersonKeyIn(one, two),
		p.Or(p.CanonicalIDNotNil(), p.StateNEQ("ACTIVE"))).Exist(x.ctx)
	if err != nil {
		return err
	}
	if merged {
		return roles.ErrForbidden
	}
	return nil
}
