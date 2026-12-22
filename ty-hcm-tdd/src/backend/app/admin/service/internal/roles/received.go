// 兼容迁移前的角色确认，未受理指令不会被提交。
package roles

import (
	"context"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// Received 以当前授权、原身份、稳定请求号和摘要回读角色受理版本。
func (s *Store) Received(ctx context.Context, a Actor, c Change) (Row, bool, error) {
	if c.validate() != nil || a.validateEntry(c) != nil {
		return Row{}, false, nil
	}
	op := operation{store: s, actor: a, input: c, principal: fmt.Sprintf("%d/%d/%d", a.UserID, a.MembershipID, a.Epoch)}
	var found bool
	// 只在核验完账号版本、企业及可管理账套后回读。
	read := func(ctx context.Context, tx *ent.Tx, _ AccountSnapshot) error {
		var err error
		found, err = op.replay(ctx, tx)
		return err
	}
	err := s.WithAccounts(ctx, a, AccountOperation{Run: read})
	return op.impact.Row, found, err
}
