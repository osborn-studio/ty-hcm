// 两份既有证件分别经 0019 的真实密封和匹配标记处理，合拆不再持久化当面输入。
package localdb

import (
	"encoding/json"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/service"
	"testing"
)

// TestPER0029SealedMarkers 双方均缺原件仍须逐一核实标记，不得把一方命中当作两方命中。
func TestPER0029SealedMarkers(t *testing.T) {
	f := guardedEntry(t)
	q := f.resolutionDraft(t)
	s := f.store25(t, q.Operator.Actor)
	q = q.WithMarkers(s, "CN_ID")
	f.markRecord29(t, s, q.Check.From)
	f.compare29(t, q, "SYNTHETIC29", "SUPPLEMENT")
	f.markRecord29(t, s, q.Check.To)
	f.compare29(t, q, "SYNTHETIC29", "READY")
	f.compare29(t, q, "SYNTHETIC30", "SUPPLEMENT")
	// 换证件类型不能借同一个号码的旧标记。
	f.compare29(t, q.WithMarkers(s, "PASSPORT"), "SYNTHETIC29", "SUPPLEMENT")
	verifyEntryGuard(t, f.db)
}

// markRecord29 以当前档案的正式资料版登记已核号码，测试不复制原照片。
func (f entryGuard) markRecord29(t *testing.T, s data.SecretRepo, file directory.ResolutionFile) {
	t.Helper()
	a := f.draft.Registration
	rev := f.revision(t, file.Jobs[0].Company, "identity")
	cmd := f.command("profile", "operator")
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		u := data.SecretUse{Tenant: int64(a.Tenant), Book: a.Book, Person: file.ID, Subject: file.Key, Company: file.Jobs[0].Company, Command: cmd, Scope: "profile/change"}
		// 迁入已有的两份重复档案，不能通过现行更正入口重新申请同一号码。
		raw := []byte("SYNTHETIC29")
		defer clear(raw)
		ref, err := s.Write(f.ctx, tx, data.SecretWrite{Use: u, Item: "ID", Kind: "CN_ID", Plain: raw})
		if err != nil {
			return err
		}
		// 采用正式资料时按真实在职工作登记一份独立用途。
		uses := []data.ProfileUse{{Work: file.Jobs[0].ID, Book: a.Book, Company: u.Company}}
		_, err = data.AdoptProfile(f.ctx, tx, data.ProfileAdoption{Person: file.ID, Tenant: u.Tenant, At: a.At, Field: "ID", Secret: ref.ID, Revision: &rev, Command: cmd, Uses: uses})
		return err
	}))
}

// compare29 比对不新建任何密文，成功与拒绝都清空输入。
func (f entryGuard) compare29(t *testing.T, q directory.ResolutionApplication, raw, want string) {
	t.Helper()
	count := f.db.Client.HcmPerSecret.Query().CountX(f.ctx)
	q.Raw = []byte(raw)
	plan := f.readPlan29(t, q)
	require.Equal(t, want, plan.State)
	require.Equal(t, make([]byte, len(raw)), q.Raw)
	require.Equal(t, count, f.db.Client.HcmPerSecret.Query().CountX(f.ctx))
}

// TestPER0023SealedOffer 实际开户、核准安排和代录原因同事务密封，各自独立留存。
func TestPER0023SealedOffer(t *testing.T) {
	f := guardedEntry(t)
	f.draft.Mode = "PROXY"
	a := f.draft.Registration
	s := f.store25(t, f.actor())
	terms := service.IssuedTerms{Proxy: service.ProxyReason{Kind: "OTHER", Detail: "合成代录原因"}}
	terms.Offer.Company, terms.Offer.Store, terms.Offer.Start, terms.Offer.Amount = a.Company, f.draft.Store, f.draft.Start, "10888.39"
	seal := terms.Seal(s, f.draft)
	require.NoError(t, f.write(func(tx *ent.Tx) error { _, err := data.IssueEntry(f.ctx, tx, f.draft, seal); return err }))
	d := f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx)
	require.NotContains(t, string(d.Form), terms.Offer.Amount)
	require.NotContains(t, string(d.Form), terms.Proxy.Detail)
	require.Equal(t, 2, f.db.Client.HcmPerRetention.Query().CountX(f.ctx))
	require.Equal(t, 2, f.db.Client.HcmPerSecret.Query().CountX(f.ctx))
	verifyEntryGuard(t, f.db)
}

// TestPER0027WholeCard 本人填报银行卡时核对员只能见同一份整卡资料，不接受拆写。
func TestPER0027WholeCard(t *testing.T) {
	f := guardedEntry(t)
	f.draft.Writable = append(f.draft.Writable, "bank.name", "bank.number", "bank.photo")
	_, err := f.issue()
	require.NoError(t, err)
	m := f.materials25(t)
	values := map[string]string{"bank.number": "00000000001234"}
	run := func(tx *ent.Tx) error { return m.Save(f.ctx, tx, values) }
	require.Error(t, f.write(run))
	values["bank.name"] = "合成银行"
	values["name"] = "合成甲"
	require.NoError(t, f.write(run))
	// 正式录入的整卡和本人姓名分开，卡面姓名仅供核对。
	m.Write.Target.Version++
	m.Command = f.selfMaterialCommand25("entry-photo", m.Write)
	plan, raw := f.upload25(t, m, "BANK_CARD")
	_, err = m.Attach(f.ctx, plan, "BANK_CARD")
	require.NoError(t, err)
	f.cardMaterial27(t, m, raw)
	verifyEntryGuard(t, f.db)
}

// cardMaterial27 固定整卡字段同一密文，持卡人识别另读本人的核准姓名。
func (f entryGuard) cardMaterial27(t *testing.T, m data.EntryMaterials, raw []byte) {
	t.Helper()
	d := f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx)
	var v data.FormContent
	require.NoError(t, json.Unmarshal(d.Form, &v))
	require.NotContains(t, string(d.Form), "00000000001234")
	require.Equal(t, v.Fields["bank.number"].Ref, v.Fields["bank.name"].Ref)
	require.Positive(t, v.Fields["bank.name"].Ref)
	require.Equal(t, v.Comparisons[per.CardNumber].Value, v.Comparisons[per.CardBank].Value)
	require.Empty(t, v.Originals.Files)
	m.Write.Target.Version = d.Version
	j, err := data.CurrentPhoto(d, per.CardHolder, "", "synthetic")
	require.NoError(t, err)
	f.compare25(t, m.Recognition("synthetic"), j, raw)
}
