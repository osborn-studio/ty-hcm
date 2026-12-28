// 核验只退回号码时，按本单当前已密封的配对值校验，不能扩大可改字段。
package localdb

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"testing"
)

// TestPER0025SingleReturn 逐次仅退回一个号码，额外夹带未退回项一律不收。
func TestPER0025SingleReturn(t *testing.T) {
	for _, key := range []string{"identity.number", "bank.number"} {
		t.Run(key, func(t *testing.T) {
			f, m, values := fillingPair25(t)
			f.returnKeys25(t, m.Store, []string{key})
			// 只点名一个字段，即便另一个是原值，也不能由请求重新指定。
			m.Write.Target = f.review().Target
			m.Command = f.selfMaterialCommand25("correction", m.Write)
			f.correctOne25(t, m, key, values)
			verifyEntryGuard(t, f.db)
		})
	}
}

// fillingPair25 两个整组都经真实密封入口保存，随后本人交件。
func fillingPair25(t *testing.T) (entryGuard, data.EntryMaterials, map[string]string) {
	t.Helper()
	f := guardedEntry(t)
	f.draft.Writable = append(f.draft.Writable, "bank.name", "bank.number", "bank.photo")
	_, err := f.issue()
	require.NoError(t, err)
	m := f.materials25(t)
	values := map[string]string{"name": "合成申请人", "identity.kind": "CN_ID", "identity.number": "11010519491231002X",
		"bank.name": "合成开户行", "bank.number": "0012345678901234"}
	s := m.Write.Session
	m.Write.Submit = true
	m.Write.Truth = f.proof(m.Write.Target.Revision, data.ReviewClaim{Member: int64(s.Member), Binding: s.Binding, Actor: "registration"})
	require.NoError(t, f.write(func(tx *ent.Tx) error { return m.Save(f.ctx, tx, values) }))
	return f, m, values
}

// returnKeys25 核验字段各有真实证明和退回原因。填写资格由业务依赖映射产生。
func (f entryGuard) returnKeys25(t *testing.T, store data.SecretRepo, keys []string) {
	t.Helper()
	q := f.review()
	k := data.ReviewClaim{Member: q.Member, Binding: q.Binding, Actor: q.Actor}
	for _, key := range keys {
		item := data.EntryItemDecision{Key: key, Generation: 1, Reason: f.seal25(t, store, q, "REASON"), Proof: f.proof(q.Target.Revision, k)}
		q.Items = append(q.Items, item)
	}
	require.NoError(t, f.write(func(tx *ent.Tx) error { return data.RecordEntryReview(f.ctx, tx, q) }))
}

// correctOne25 不使用退回之前的本人声明，补交后通过新标记和整卡引用核对实际结果。
func (f entryGuard) correctOne25(t *testing.T, m data.EntryMaterials, key string, values map[string]string) {
	t.Helper()
	other := map[string]string{"bank.number": "bank.name", "identity.number": "identity.kind"}[key]
	next := map[string]string{"bank.number": "0012345678900000", "identity.number": "110105194912310011"}[key]
	before := f.reload25(t, m.Write)
	require.Equal(t, []string{key}, before.Allowed)
	s := m.Write.Session
	m.Write.Truth = f.proof(m.Write.Target.Revision, data.ReviewClaim{Member: int64(s.Member), Binding: s.Binding, Actor: "registration"})
	save := func(v map[string]string) error {
		return f.write(func(tx *ent.Tx) error { return m.Save(f.ctx, tx, v) })
	}
	require.Error(t, save(map[string]string{key: next, other: values[other]}))
	// 真实补交只传退回项，成功后不得留下对旧版本的查重或识别引用。
	require.NoError(t, save(map[string]string{key: next}))
	after := f.reload25(t, m.Write)
	require.Equal(t, "VERIFY", after.Stage)
	require.NotEqual(t, before.Content.Fields[key].Ref, after.Content.Fields[key].Ref)
	values[key] = next
	f.marker25(t, m, values)
	require.Equal(t, after.Content.Fields["bank.name"].Ref, after.Content.Fields["bank.number"].Ref)
	require.Equal(t, after.Content.Fields["bank.number"].Ref, after.Content.Comparisons[per.CardNumber].Value.ID)
}
