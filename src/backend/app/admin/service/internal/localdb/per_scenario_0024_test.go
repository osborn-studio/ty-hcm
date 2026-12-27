// P78、P99 的代录发起、重发激活、首次登录、取消与换绑均操作同一原单。
package localdb

import (
	"crypto/rand"
	"encoding/base64"
	"github.com/stretchr/testify/require"
	platformcrypto "github.com/tx7do/go-utils/crypto"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	cred "go-wind-admin/app/admin/service/internal/data/ent/usercredential"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/service"
	"golang.org/x/crypto/bcrypt"
	"testing"
	"time"
)

// TestPER0024ProxyLogin 代录也须给本人开通且只能通过最新票激活。
func TestPER0024ProxyLogin(t *testing.T) {
	f := proxyIssue24(t)
	pass := rand.Text()
	old, now := f.ticket(t), f.ticket(t)
	require.Greater(t, now.Ticket.Number, old.Ticket.Number)
	use := func(k data.ActivationUse) error {
		k.Verified.Command = f.command("activate", k.Verified.Subject)
		return f.write(func(tx *ent.Tx) error { return data.ConsumeActivation(f.ctx, tx, k) })
	}
	require.Error(t, use(old))
	hash, err := bcrypt.GenerateFromPassword([]byte(pass), bcrypt.MinCost)
	require.NoError(t, err)
	// 旧票即使未被用过也失效，新票只能绑定一次。
	now.PasswordHash = string(hash)
	require.NoError(t, use(now))
	require.Error(t, use(now))
	f.history24(t, old.Ticket.Number, now.Ticket.Number)
	manager, session := f.login24(t, pass)
	f.cancelSession24(t, manager, session)
	verifyEntryGuard(t, f.db)
}

// proxyIssue24 经真实密封创建代录单，开户不能包含可用于登录的密码。
func proxyIssue24(t *testing.T) entryGuard {
	t.Helper()
	f := guardedEntry(t)
	f.draft.Mode = "PROXY"
	a := f.draft.Registration
	terms := service.IssuedTerms{Proxy: service.ProxyReason{Kind: "OTHER", Detail: "合成代录原因"}}
	terms.Offer.Company, terms.Offer.Store, terms.Offer.Start, terms.Offer.Amount = a.Company, f.draft.Store, f.draft.Start, "10888.39"
	seal := terms.Seal(f.store25(t, f.actor()), f.draft)
	require.NoError(t, f.write(func(tx *ent.Tx) error { _, err := data.IssueEntry(f.ctx, tx, f.draft, seal); return err }))
	// 对比同一原单的待激活入口和未设密状态。
	entry := f.db.Client.HcmPerEntryAccess.Query().OnlyX(f.ctx)
	require.Equal(t, "PENDING", entry.State)
	require.True(t, entry.Dedicated)
	require.Equal(t, "PROXY", f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx).FillMode)
	require.Nil(t, f.db.Client.UserCredential.Query().Where(cred.UserID(uint32(entry.UserID))).OnlyX(f.ctx).Credential)
	return f
}

// login24 每次生成独立合成的登录密钥，经平台协议和正式凭据取得会话。
func (f entryGuard) login24(t *testing.T, pass string) (*identity.Manager, string) {
	t.Helper()
	key, err := platformcrypto.GenerateAESKey(32)
	require.NoError(t, err)
	m := identity.New(f.db.Client, string(key))
	raw, err := platformcrypto.AesEncrypt([]byte(pass), []byte(key), []byte(key[:16]))
	require.NoError(t, err)
	tok, err := m.Login(f.ctx, f.draft.Registration.Login, base64.StdEncoding.EncodeToString(raw))
	require.NoError(t, err)
	_, err = m.Resolve(f.ctx, tok.Access)
	require.ErrorIs(t, err, identity.ErrUnauthenticated)
	return m, tok.Access
}

// cancelSession24 先读本人单，再由经办取消，最后结束绑定。沿用同一链接重读。
func (f entryGuard) cancelSession24(t *testing.T, m *identity.Manager, token string) {
	t.Helper()
	ctx := f.ctx
	d := f.db.Client.HcmPerDocket.Query().OnlyX(ctx)
	s, err := m.EntrySession(ctx, token, d.CaseID, "DETAIL")
	require.NoError(t, err)
	op := data.EntryOperator{Actor: f.actor(), Binding: d.OwnerBindingID, Person: "operator", At: time.Now().UTC()}
	op.Actor.Epoch = 1
	k := data.EntryExpiry{Tenant: s.Tenant, User: s.User, Epoch: s.Epoch, Access: s.Access, Version: s.Version, At: op.At, Command: f.command("cancel", "operator")}
	require.NoError(t, f.write(func(tx *ent.Tx) error { return op.Cancel(ctx, tx, d.RevisionID, k) }))
	// 取消后只认状态，换绑后连状态也不能沿用。
	f.statusOnly24(t, m, token, d.CaseID)
	f.db.Client.HcmPersonBinding.UpdateOneID(s.Binding).SetEndedAt(time.Now().UTC()).ExecX(ctx)
	_, err = m.EntrySession(ctx, token, d.CaseID, "STATUS")
	require.Error(t, err)
}

// statusOnly24 禁止沿用取消前的写入、下载和读取凭证。
func (f entryGuard) statusOnly24(t *testing.T, m *identity.Manager, token string, id int64) {
	t.Helper()
	only, err := m.EntryList(f.ctx, token)
	require.NoError(t, err)
	require.Len(t, only, 1)
	require.True(t, only[0].StatusOnly)
	require.Equal(t, id, only[0].Scope.Case)
	require.Equal(t, "CANCELLED", only[0].Scope.State)
	// 单号存在但已取消，不得再查正文或取件。
	for _, action := range []string{"SAVE", "SUBMIT", "SUPPLEMENT", "CONFIRM", "UPLOAD", "DETAIL", "DOWNLOAD"} {
		_, err = m.EntrySession(f.ctx, token, id, action)
		require.ErrorIs(t, err, identity.ErrEntryHidden, action)
	}
}

// history24 重发之前旧票明确撤销，两期各自有且只有一组记录。
func (f entryGuard) history24(t *testing.T, old, current int64) {
	t.Helper()
	rows := f.db.Client.HcmPerActivation.Query().Order(ent.Asc("id")).AllX(f.ctx)
	require.Len(t, rows, 4)
	for i, kind := range []string{"ISSUED", "REVOKED", "ISSUED", "USED"} {
		require.Equal(t, kind, rows[i].Kind)
		require.Equal(t, []int64{old, old, current, current}[i], rows[i].IssueNo)
	}
}
