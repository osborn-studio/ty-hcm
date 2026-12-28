// 锁内解封只回本单本版获权字段，跨单、跨版、跨企业和已失效依据一律拒绝。
package data

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	"go-wind-admin/app/admin/service/internal/per"
)

// unsealFixture 生成已锁原单、真实密封值与当版表单。
type unsealFixture struct {
	ctx   context.Context   // 合成上下文
	db    *ent.Client       // 合成库
	repo  SecretRepo        // 含计量与混件判定
	doc   *ent.HcmPerDocket // 已锁原单
	form  FormContent       // 当版表单
	due   time.Time         // 本次用途期限
	value map[string]string // 写入的原始值
}

// unsealCases 各字段的密封类别与原始值，证件和整卡按真实格式落库。
func unsealCases() map[string]SecretWrite {
	card, _ := json.Marshal(map[string]string{"name": "合成开户行", "number": "6222021234567890"})
	return map[string]SecretWrite{
		"name":            {Item: "NAME", Plain: []byte("合成员工")},
		"phone":           {Item: "PHONE", Plain: []byte("13800000000")},
		"identity.number": {Item: "ID", Kind: "CN_ID", Plain: []byte(per.DocumentNumber("CN_ID", "110101199001011234"))},
		"bank.name":       {Item: "CARD", Plain: card},
	}
}

// newUnsealFixture 逐项密封并回写当前引用，模拟本人保存后的当版单据。
func newUnsealFixture(t *testing.T) unsealFixture {
	t.Helper()
	ctx, c, _ := formFixture(t)
	d := c.HcmPerDocket.Query().OnlyX(ctx)
	repo := unsealStore(t, ctx, c)
	var form FormContent
	require.NoError(t, json.Unmarshal(d.Form, &form))
	form.Revision = d.RevisionID
	f := unsealFixture{ctx: ctx, db: c, repo: repo, doc: d, due: time.Now().UTC().Add(time.Hour),
		value: map[string]string{"name": "合成员工", "phone": "13800000000"}}
	if form.Fields == nil {
		form.Fields = map[string]FormValue{}
	}
	// 四个字段逐一密封，证件与整卡按真实格式落库。
	for _, key := range []string{"name", "phone", "identity.number", "bank.name"} {
		form.Fields[key] = f.seal(t, key, unsealCases()[key])
	}
	raw, err := json.Marshal(form)
	require.NoError(t, err)
	// 当版字段引用回写后重新取锁内原单。
	c.HcmPerDocket.UpdateOne(d).SetForm(raw).ExecX(ctx)
	f.doc, f.form = c.HcmPerDocket.GetX(ctx, d.ID), form
	return f
}

// unsealStore 按本单企业和资料类别生成临时合成密钥与计期判定。
func unsealStore(t *testing.T, ctx context.Context, c *ent.Client) SecretRepo {
	t.Helper()
	d := c.HcmPerDocket.Query().OnlyX(ctx)
	keys := keys19("NAME", "PHONE", "ID", "CARD", "PROFILE")
	for i := range keys {
		k := &keys[i].Keys
		k.Tenant = d.TenantID
		k.SealCheck, k.MatchCheck = k.Checks()
	}
	ring, err := NewSecretKeys(keys)
	require.NoError(t, err)
	return SecretRepo{DB: c, Keys: ring, Uses: UseGuard{Clock: clock56(PurgeKeep), Scopes: scope56}}
}

// seal 写入一份密封值并返回当版字段引用。
func (f unsealFixture) seal(t *testing.T, key string, w SecretWrite) FormValue {
	t.Helper()
	w.Use = entryUse(f.doc, 11, key)
	w.Use.Due = &f.due
	tx, err := f.db.Tx(f.ctx)
	require.NoError(t, err)
	ref, err := f.repo.Write(f.ctx, tx, w)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	return FormValue{Ref: ref.ID, Edition: 1, Source: "SELF"}
}

// query 组装一次本单解封，字段与授权由调用方给出。
func (f unsealFixture) query(fields, allowed []string) EntryUnsealQuery {
	return EntryUnsealQuery{Docket: f.doc, Form: EntryForm{Target: formTarget(f.doc), Content: f.form}, Fields: fields, Allowed: allowed}
}

// TestPER0036UnsealRead 正常读回四个字段，整卡按项拆分且不夹带另一项。
func TestPER0036UnsealRead(t *testing.T) {
	f := newUnsealFixture(t)
	keys := []string{"name", "phone", "identity.number", "bank.name"}
	out, err := EntryUnseal{f.repo}.Read(f.ctx, unsealTx(t, f.db), f.query(keys, keys))
	require.NoError(t, err)
	require.Equal(t, "合成员工", out["name"])
	require.Equal(t, "13800000000", out["phone"])
	require.Equal(t, per.DocumentNumber("CN_ID", "110101199001011234"), out["identity.number"])
	require.Equal(t, "合成开户行", out["bank.name"])
	require.Len(t, out, 4)
}

// TestPER0036UnsealAllowed 未获权的证件和卡号不返回，也不降级为遮盖值。
func TestPER0036UnsealAllowed(t *testing.T) {
	f := newUnsealFixture(t)
	out, err := EntryUnseal{f.repo}.Read(f.ctx, unsealTx(t, f.db), f.query([]string{"name", "identity.number", "bank.name"}, []string{"name"}))
	require.NoError(t, err)
	require.Equal(t, map[string]string{"name": "合成员工"}, out)
}

// TestPER0036UnsealStale 旧版引用和换了页面版本都不算本单依据。
func TestPER0036UnsealStale(t *testing.T) {
	f := newUnsealFixture(t)
	q := f.query([]string{"name"}, []string{"name"})
	for _, mutate := range []func(*EntryUnsealQuery){
		func(q *EntryUnsealQuery) { q.Form.Target.Version++ },
		func(q *EntryUnsealQuery) { q.Form.Target.Revision++ },
		func(q *EntryUnsealQuery) { q.Docket = nil },
	} {
		bad := q
		mutate(&bad)
		_, err := EntryUnseal{f.repo}.Read(f.ctx, unsealTx(t, f.db), bad)
		require.Error(t, err)
	}
	// 密文本身还指向旧修订的用途时同样拒绝。
	stale := f.db.HcmPerRetention.Query().Where(u.SecretID(f.form.Fields["name"].Ref)).OnlyX(f.ctx)
	f.db.HcmPerRetention.UpdateOneID(stale.ID).SetScopeKey("entry/999999/name").ExecX(f.ctx)
	_, err := EntryUnseal{f.repo}.Read(f.ctx, unsealTx(t, f.db), q)
	require.Error(t, err)
}

// TestPER0036UnsealForeign 别的企业和别的原单持有的密文都不能被本单引用。
func TestPER0036UnsealForeign(t *testing.T) {
	f := newUnsealFixture(t)
	keys := []string{"name"}
	for _, mutate := range []func(*ent.HcmPerSecretUpdateOne){
		func(b *ent.HcmPerSecretUpdateOne) { b.SetTenantID(f.doc.TenantID + 9) },
		func(b *ent.HcmPerSecretUpdateOne) { b.SetCaseID(f.doc.CaseID + 9) },
	} {
		g := newUnsealFixture(t)
		b := g.db.HcmPerSecret.UpdateOneID(g.form.Fields["name"].Ref)
		mutate(b)
		b.ExecX(g.ctx)
		_, err := EntryUnseal{g.repo}.Read(g.ctx, unsealTx(t, g.db), g.query(keys, keys))
		require.Error(t, err)
	}
	_ = f
}

// TestPER0036UnsealRevoked 已撤用和已清除的密文不再解封。
func TestPER0036UnsealRevoked(t *testing.T) {
	f := newUnsealFixture(t)
	id := f.form.Fields["name"].Ref
	f.db.HcmPerSecret.UpdateOneID(id).SetPurgedAt(time.Now().UTC()).ExecX(f.ctx)
	_, err := EntryUnseal{f.repo}.Read(f.ctx, unsealTx(t, f.db), f.query([]string{"name"}, []string{"name"}))
	require.Error(t, err)
	f.db.HcmPerSecret.UpdateOneID(id).ClearPurgedAt().SetEraseState("ERASED").ExecX(f.ctx)
	_, err = EntryUnseal{f.repo}.Read(f.ctx, unsealTx(t, f.db), f.query([]string{"name"}, []string{"name"}))
	require.Error(t, err)
}

// TestPER0036UnsealMissing 缺计期或混件判定时整体拒绝，不降级读取。
func TestPER0036UnsealMissing(t *testing.T) {
	f := newUnsealFixture(t)
	clockless, scopeless := f.repo, f.repo
	clockless.Uses.Clock, scopeless.Uses.Scopes = nil, nil
	for _, repo := range []SecretRepo{clockless, scopeless} {
		_, err := EntryUnseal{repo}.Read(f.ctx, unsealTx(t, f.db), f.query([]string{"name"}, []string{"name"}))
		require.Error(t, err)
	}
	// 完全无权的请求不报错也不返回任何值。
	out, err := EntryUnseal{f.repo}.Read(f.ctx, unsealTx(t, f.db), f.query([]string{"name"}, nil))
	require.NoError(t, err)
	require.Empty(t, out)
	_, err = EntryUnseal{f.repo}.Read(f.ctx, unsealTx(t, f.db), f.query(nil, nil))
	require.Error(t, err)
}

// unsealTx 打开一次只读解封事务，用毕回滚。
func unsealTx(t *testing.T, c *ent.Client) *ent.Tx {
	t.Helper()
	tx, err := c.Tx(context.Background())
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback() })
	return tx
}

// TestPER0036UnsealOldField 同单同修订旧密文仍在保留期内，也不能借旧表单引用读回。
func TestPER0036UnsealOldField(t *testing.T) {
	f := newUnsealFixture(t)
	q := f.query([]string{"name"}, []string{"name"})
	// 页面目标未换，仅把旧表单字段版冒充当前版。
	v := q.Form.Content.Fields["name"]
	v.Edition++
	q.Form.Content.Fields["name"] = v
	_, err := (EntryUnseal{f.repo}).Read(f.ctx, unsealTx(t, f.db), q)
	require.Error(t, err)
}
