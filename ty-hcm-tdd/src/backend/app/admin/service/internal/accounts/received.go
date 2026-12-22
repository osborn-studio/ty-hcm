// 兼容旧开户回执。该入口没有首次受理、重新预览或重新写入分支。
package accounts

import (
	"context"
	"go-wind-admin/app/admin/service/internal/roles"
)

// Received 仅在当前身份重新核验后按原票据和请求编号取回受理结果。
func (s *Store) Received(ctx context.Context, a roles.Actor, c Confirm) (Receipt, bool, error) {
	if c.Action != "CREATE" || c.ID != 0 || !requestOK(c.RequestKey) || !textOK(c.Ticket, 128) {
		return Receipt{}, false, nil
	}
	var out Receipt
	var found bool
	err := s.within(ctx, a, roles.AccountOperation{}, func(x session) error {
		var readErr error
		out, found, readErr = x.replay(c)
		return readErr
	})
	return out, found, err
}
