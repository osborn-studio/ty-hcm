// 代录换件使用原单同一经办的真实密文、用途及原件号。
package data

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"testing"
)

// proxyStore36 企业和用途按原办理单生成临时合成密钥。
func proxyStore36(t *testing.T, ctx context.Context, c *ent.Client) SecretRepo {
	t.Helper()
	d := c.HcmPerDocket.Query().OnlyX(ctx)
	keys := keys19("PHONE", "ASSET")
	for i := range keys {
		k := &keys[i].Keys
		k.Tenant = d.TenantID
		k.SealCheck, k.MatchCheck = k.Checks()
	}
	ring, err := NewSecretKeys(keys)
	require.NoError(t, err)
	// 手工核验夹具已有居民身份证类型，单件照片可声明双面同件。
	var form FormContent
	require.NoError(t, json.Unmarshal(d.Form, &form))
	form.Originals.Document = "ID"
	raw, err := json.Marshal(form)
	require.NoError(t, err)
	// 代录换图既要经办获权，也要发单时明确允许本单填写证件照片。
	var allowed []string
	require.NoError(t, json.Unmarshal(d.AllowedFields, &allowed))
	fields, err := entryWritable(append(allowed, "identity.photo"))
	require.NoError(t, err)
	c.HcmPerDocket.UpdateOne(d).SetForm(raw).SetAllowedFields(fields).ExecX(ctx)
	return SecretRepo{DB: c, Keys: ring}
}

// proxyUpload36 为本次命令建立正式用途，首次提交同时补齐独立密封的电话。
func (s SecretRepo) proxyUpload36(t *testing.T, ctx context.Context, q *EntryReviewCommand) {
	t.Helper()
	tx, err := s.DB.Tx(ctx)
	require.NoError(t, err)
	defer cleanup.Finish(tx.Rollback)
	d := tx.HcmPerDocket.Query().OnlyX(ctx)
	edition := s.proxyPhone36(t, ctx, tx, q)
	use := entryUse(d, q.Command, "identity.photo/ID_BOTH/1")
	a := attachment{&ent.HcmPerUpload{FirstAt: q.At}, use}
	raw := image20(t)
	p := UploadPlan{Tenant: q.Tenant, Category: "ID_BOTH", Sequence: 1, Edition: edition, Size: int64(len(raw)), Extension: "png"}
	file, err := a.store(ctx, tx, p, sourceBody{s, raw})
	require.NoError(t, err)
	q.Values["identity.photo"] = file.ID
	require.NoError(t, tx.Commit())
}

// TestPER0036ProxyOriginal 实际换图后证件原件和全部照片比对都不能再指向旧件。
func TestPER0036ProxyOriginal(t *testing.T) {
	ctx, c, _ := formFixture(t)
	s := reviewedProxy(t, ctx, c)
	q := reviewCommand(ctx, c)
	q.Action = "PROXY_SAVE"
	s.proxyUpload36(t, ctx, &q)
	require.NoError(t, reviewTx(ctx, c, q))
	d := c.HcmPerDocket.Query().OnlyX(ctx)
	f, err := decodeForm(d)
	require.NoError(t, err)
	require.Equal(t, d.RevisionID, f.Content.Revision)
	require.Len(t, f.Content.Originals.Files, 1)
	// 换图时四项均须跟随真实原件。
	pic := f.Content.Originals.Files[0]
	require.Equal(t, q.Values["identity.photo"], pic.ID)
	require.Equal(t, int64(2), pic.Edition)
	for _, k := range []per.PhotoField{per.IDName, per.IDNumber, per.IDType, per.IDExpiry} {
		require.Equal(t, pic.ID, f.Content.Comparisons[k].Asset)
	}
}

// proxyPhone36 由当前操作人登记本次命令，初交需要附上已密封电话。
func (s SecretRepo) proxyPhone36(t *testing.T, ctx context.Context, tx *ent.Tx, q *EntryReviewCommand) int64 {
	t.Helper()
	d := tx.HcmPerDocket.Query().OnlyX(ctx)
	q.Command = tx.HcmCommand.Create().SetTenantID(q.Tenant).SetBookID(q.Book).SetActorKey(q.Actor).SetActionCode(q.Action).
		SetObjectKey("entry").SetRequestKey(rand.Text()).SetRequestDigest(q.Digest).SetTraceID(rand.Text()).SetOutcome("ACCEPTED").SetResultRef("accepted").SaveX(ctx).ID
	q.Values = map[string]int64{}
	edition := int64(2)
	// 合件和联系信息独立编号，不能直接把材料号当作密文。
	if q.Action == "PROXY_SUBMIT" {
		edition = 1
		ref, err := s.Write(ctx, tx, SecretWrite{Use: entryUse(d, q.Command, "phone"), Item: "PHONE", Plain: []byte("13800000000")})
		require.NoError(t, err)
		q.Values["phone"] = ref.ID
	}
	return edition
}
