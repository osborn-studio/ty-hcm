// 代录更正需要同步原件、查重标记和逐项比对的受控定位。
package localdb

import (
	"encoding/json"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"testing"
)

// TestPER0025ProxyMaterials 本人原值已有查重和照片依据，代录改正原单后不能再使用旧比对值。
func TestPER0025ProxyMaterials(t *testing.T) {
	f := issuedGuard(t)
	m := f.materials25(t)
	d := f.sealedProxy25(t, m)
	m.Store.Session = f.actor()
	q := f.proxySubmitted25(t, m.Store)
	q.Action = "PROXY_SAVE"
	v := map[string]string{"name": "合成乙", "identity.kind": "CN_ID", "identity.number": "SYNTHETIC098765"}
	q.Values = map[string]int64{
		"name":            f.proxyValue25(t, m.Store, q, data.SecretWrite{Item: "NAME", Plain: []byte(v["name"])}),
		"identity.number": f.proxyValue25(t, m.Store, q, data.SecretWrite{Item: "ID", Kind: v["identity.kind"], Plain: []byte(v["identity.number"])}),
	}
	// 经办当前命令在同一原稿更正后必须可按新姓名和新号码查重。
	require.NoError(t, f.write(func(tx *ent.Tx) error { return data.RecordEntryReview(f.ctx, tx, q) }))
	f.marker25(t, m, v)
	f.compareProxy25(t, d, q)
	verifyEntryGuard(t, f.db)
}

// sealedProxy25 本人保存原稿并完成合件，代录更正须沿用当前原件。
func (f entryGuard) sealedProxy25(t *testing.T, m data.EntryMaterials) *ent.HcmPerDocket {
	t.Helper()
	v := map[string]string{"name": "合成甲", "identity.kind": "CN_ID", "identity.number": "SYNTHETIC012345"}
	require.NoError(t, f.write(func(tx *ent.Tx) error { return m.Save(f.ctx, tx, v) }))
	m.Write.Target.Version++
	m.Command = f.selfMaterialCommand25("proxy-before", m.Write)
	p, _ := f.upload25(t, m, "ID_BOTH")
	_, err := m.Attach(f.ctx, p, p.Category)
	require.NoError(t, err)
	return f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx)
}

// compareProxy25 比对项仍使用同一张照片，录入值和核验代次均为本次代录结果。
func (f entryGuard) compareProxy25(t *testing.T, d *ent.HcmPerDocket, q data.EntryReviewCommand) {
	t.Helper()
	current := f.db.Client.HcmPerDocket.GetX(f.ctx, d.ID)
	var before, after data.FormContent
	require.NoError(t, json.Unmarshal(d.Form, &before))
	require.NoError(t, json.Unmarshal(current.Form, &after))
	require.Equal(t, before.Originals, after.Originals)
	// 已录入的两项不能再沿用旧值或旧核验。
	for field, key := range map[per.PhotoField]string{per.IDName: "name", per.IDNumber: "identity.number"} {
		prior, now := before.Comparisons[field], after.Comparisons[field]
		require.Equal(t, q.Values[key], now.Value.ID)
		require.Equal(t, "PROXY", after.Fields[key].Source)
		require.Equal(t, prior.Asset, now.Asset)
		require.Greater(t, now.Generation, prior.Generation)
		_, err := data.CurrentPhoto(current, field, "", "synthetic")
		require.NoError(t, err)
	}
}

// TestPER0025ProxyScope 不能借用前次命令、异用途或他人密文，整组失败不改原稿。
func TestPER0025ProxyScope(t *testing.T) {
	f := issuedGuard(t)
	s := f.store25(t, f.actor())
	q := f.proxySubmitted25(t, s)
	q.Action = "PROXY_SAVE"
	phone := f.proxyValue25(t, s, q, data.SecretWrite{Item: "PHONE", Plain: []byte("13800000000")})
	other := f.review()
	old := f.proxyValue25(t, s, other, data.SecretWrite{Item: "NAME", Plain: []byte("旧命令")})
	q.Values = map[string]int64{"phone": phone, "name": old}
	run := func(tx *ent.Tx) error { return data.RecordEntryReview(f.ctx, tx, q) }
	require.Error(t, f.write(run))
	// 同一命令也不能把电话或无对应修订用途的密文挪作姓名。
	q.Values["name"] = phone
	require.Error(t, f.write(run))
	q.Values["name"] = f.seal25(t, s, q, "NAME")
	require.Error(t, f.write(run))
	q.Values["name"] = f.proxyValue25(t, s, q, data.SecretWrite{Item: "NAME", Plain: []byte("本次合成姓名")})
	q.Actor = "other"
	require.Error(t, f.write(run))
	require.Equal(t, q.Target, f.review().Target)
	q.Actor = "operator"
	require.NoError(t, f.write(run))
}
