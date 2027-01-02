// 取回令牌。令牌在这一刻才生成，只返回这一次，库里从头到尾只有摘要。
package agenttoken

import (
	"context"
	"crypto/rand"
	"errors"
	"log"

	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/agentaccess"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// collected 取回的结果。
type collected struct {
	token string             // 令牌原文，只在这次返回里出现
	row   *ent.HcmAgentToken // 刚写入的记录
	book  string             // 账套名称
}

// collect 查一次结果。还没点时第二个返回值为假。
func (s *Service) collect(ctx context.Context, deviceCode string) (collected, bool, error) {
	c, ready, err := s.logins.take(deviceCode)
	if err != nil || !ready {
		return collected{}, false, err
	}
	out, got := s.issue(viewer.NewSystemViewerContext(ctx), c)
	// 先定下登记的结局，再返回。
	return out, true, s.conclude(deviceCode, got)
}

// conclude 写成了才算取过；核对没有通过时记下原因；确定没有写成时允许再取一次。
func (s *Service) conclude(deviceCode string, got roles.WorkAttempt) error {
	var refused *agentaccess.Fault
	switch {
	case got.Err == nil:
		s.logins.finish(deviceCode, nil)
		return nil
	case got.RolledBack && errors.As(got.Err, &refused):
		s.logins.finish(deviceCode, refused)
		return refused
	case got.RolledBack || !got.CommitUnknown:
		s.logins.release(deviceCode)
	default:
		// 说不清有没有写成时不能再发一个，本人可以在网页上看到并撤销。
		s.logins.finish(deviceCode, nil)
	}
	log.Printf("AGENT_ISSUE_FAILED type=%T commit-unknown=%t", got.Err, got.CommitUnknown)
	return got.Err
}

// issue 锁住账号后重新核对本人、范围和个数，再写令牌和业务记录。
func (s *Service) issue(ctx context.Context, c login) (collected, roles.WorkAttempt) {
	out := collected{token: secret(tokenMark)}
	got := roles.AttemptTransaction(ctx, s.db, func(tx *ent.Tx) error {
		// 同一账号的两次取回在这里排队，五个的上限不会被同时突破。
		if err := lockAccount(ctx, tx, c.grant.key.UserID); err != nil {
			return err
		}
		if err := s.recheck(ctx, tx.Client(), c.grant); err != nil {
			return refuse(err)
		}
		return s.save(ctx, tx, c, &out)
	})
	if got.Err != nil {
		return collected{}, got
	}
	return out, got
}

// save 令牌摘要和业务记录同一事务写入。
func (s *Service) save(ctx context.Context, tx *ent.Tx, c login, out *collected) (err error) {
	if out.row, err = s.insert(ctx, tx, c, out.token); err != nil {
		return err
	}
	if out.book, err = bookName(ctx, tx.Client(), out.row); err != nil {
		return err
	}
	k := c.grant.key
	return write(ctx, tx, entry{tenant: out.row.TenantID, book: out.row.BookID, action: ActionIssue, request: rand.Text(),
		who: Actor{UserID: k.UserID, MemberID: k.MemberID, Epoch: k.Epoch}, detail: issued(out.row)})
}

// recheck 允许以后可能变过的都重新核对一遍。
func (s *Service) recheck(ctx context.Context, db *ent.Client, g grant) error {
	h, err := s.auth.AgentHolder(ctx, db, g.key)
	if err != nil {
		return err
	}
	if err = formal(ctx, db, h); err != nil {
		return err
	}
	if err = permit(ctx, db, h, g); err != nil {
		return err
	}
	return room(ctx, db, g.key, s.Now())
}

// refuse 核对没有通过时换成给本人看的原因，故障原样返回。
func refuse(err error) error {
	switch {
	case errors.Is(err, identity.ErrUnauthenticated):
		return errAccount
	case errors.Is(err, ErrScopes), errors.Is(err, ErrEntryOnly):
		return errScopes
	case errors.Is(err, ErrLimit):
		return errTaken
	}
	return err
}

// lockAccount 排他锁住账号代次行，与停用、换绑和另一次取回互斥。
func lockAccount(ctx context.Context, tx *ent.Tx, userID uint32) error {
	return tx.HcmAccountEpoch.Query().Where(hcmaccountepoch.ID(int64(userID))).Modify(func(q *sql.Selector) {
		// 本地单连接 SQLite 无需行锁。
		if q.Dialect() == dialect.Postgres {
			q.ForUpdate()
		}
	}).Select(hcmaccountepoch.FieldID).Scan(ctx, new([]int64))
}
