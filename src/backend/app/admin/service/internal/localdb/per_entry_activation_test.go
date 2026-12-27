// 完整目录内用不同命令争用同一当面激活票，核对旧入口收回及新入口绑定。
package localdb

import (
	"crypto/rand"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"golang.org/x/crypto/bcrypt"
)

// ticket 经办人当面发一次票，随机口令只在内存生成，绝不输出。
func (f entryGuard) ticket(t *testing.T) data.ActivationUse {
	t.Helper()
	access := f.db.Client.HcmPerEntryAccess.Query().OnlyX(f.ctx)
	a := f.draft.Registration
	v := data.Activation{Tenant: a.Tenant, User: uint32(access.UserID), Operator: f.hr.UserID, Command: f.command("issueTicket", "operator"),
		Epoch: access.Epoch, Subject: a.Subject, At: a.At, Expires: a.At.Add(time.Hour), Proof: "face"}
	var ticket data.ActivationTicket
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		var err error
		ticket, err = data.IssueActivation(f.ctx, tx, v)
		return err
	}))
	// 只有本人可消费。
	v.Operator = v.User
	hash, err := bcrypt.GenerateFromPassword([]byte(rand.Text()), bcrypt.MinCost)
	require.NoError(t, err)
	return data.ActivationUse{Verified: v, Ticket: ticket, PasswordHash: string(hash)}
}

// issuedGuard 发单完成后才允许办理后续事务。
func issuedGuard(t *testing.T) entryGuard {
	t.Helper()
	f := guardedEntry(t)
	_, err := f.issue()
	require.NoError(t, err)
	return f
}

// TestPER0024GuardedActivation 必须只有一次消费、一个有效入口和一次升代。
func TestPER0024GuardedActivation(t *testing.T) {
	f := issuedGuard(t)
	use := f.ticket(t)
	loser := f.compete(t, func(tx *ent.Tx, id int64) error {
		attempt := use
		attempt.Verified.Command = id
		return data.ConsumeActivation(f.ctx, tx, attempt)
	}, "registration")
	require.True(t, ent.IsNotFound(loser))
	// 两条记录分别为签发和唯一成功消费。
	rows := f.db.Client.HcmPerEntryAccess.Query().Order(ent.Asc("id")).AllX(f.ctx)
	require.Len(t, rows, 2)
	require.Equal(t, "INVALID", rows[0].State)
	require.Equal(t, "WRITABLE", rows[1].State)
	require.NotNil(t, rows[1].BindingID)
	require.Equal(t, int64(2), rows[1].Epoch)
	require.Equal(t, 2, f.db.Client.HcmPerActivation.Query().CountX(f.ctx))
	verifyEntryGuard(t, f.db)
}
