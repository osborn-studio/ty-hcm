// 本人只用专用会话读取原单，补交掩码、只读版本及真实性逐项核对。
package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// selfFixture 只提供锁内读取、已核附件和密封提交的测试替身。
type selfFixture struct {
	facts  EntryFacts  // 原单依赖
	files  EntryPhotos // 已核原件用途
	saved  []EntryEdit // 通过校验的命令
	action string      // 传给本人专用入口的动作
}

// EntrySession 仅接受本人的原单和当前会话。
func (f *selfFixture) EntrySession(_ context.Context, token string, id int64, action string) (identity.EntryScope, error) {
	f.action = action
	if token != "fixture" || id != 4 {
		return identity.EntryScope{}, identity.ErrEntryHidden
	}
	return identity.EntryScope{Case: id, Tenant: 2, Book: 3, Access: 5, Binding: 6, Epoch: 7, Version: 8, User: 9, Member: 10}, nil
}

// LoadSelf 模拟当前锁内核准的原单。
func (f *selfFixture) LoadSelf(context.Context, *ent.Tx, identity.EntryScope, string) (EntryFacts, error) {
	return f.facts, nil
}

// CheckFiles 模拟 0020 按原单用途核对的附件。
func (f *selfFixture) CheckFiles(context.Context, *ent.Tx, identity.EntryScope, map[string]string) (EntryPhotos, error) {
	return f.files, nil
}

// RecordSelf 仅接收校验完成的资料。
func (f *selfFixture) RecordSelf(_ context.Context, _ *ent.Tx, _ identity.EntryScope, in EntryEdit) error {
	f.saved = append(f.saved, in)
	return nil
}

// sampleSelf 逾期的待填写单含一套完整合成资料。
func sampleSelf() (*selfFixture, SelfService, SelfInput) {
	v := map[string]string{"name": "合成", "phone": "0012", "identity.kind": "CN_ID", "identity.number": "990001200002290016",
		"bank.name": "样本行", "bank.number": "0000 1234 5678", "identity.photo": "two", "bank.photo": "card", "opinion": "内部意见"}
	target := data.FormTarget{Case: 4, Revision: 5, Version: 2, Epoch: 1}
	form := data.EntryForm{Target: target, Stage: "FILL", Mode: "SELF", Writable: true, Allowed: []string{"name", "phone", "identity.photo", "bank.number", "bank.photo"}}
	// 后台字段即使在服务端可用，也不得进入输出。
	offer := per.EntryOffer{EntryTerms: per.EntryTerms{Company: "甲", Start: "2000-02-29", PayGroup: "月薪组", Amount: "900.00", Seat: "COUNT"}, Unit: "元/月"}
	f := &selfFixture{facts: EntryFacts{Form: form, Plan: perstore.EntryPlan{Stage: "FILL"}, Values: v, Region: "86", Offer: offer, PreviousStart: "2000-02-28"},
		files: EntryPhotos{Front: 1, Back: 2, Card: 3}}
	return f, SelfService{Session: f, Port: f, Rules: &profileFixture{}}, SelfInput{Token: "fixture", Target: target, Action: "SUBMIT", Request: "submit", Truth: true}
}

// TestPER0035Self 逾期保留填写资格，敏感后台项和只读内容不得通过掩码修改。
func TestPER0035Self(t *testing.T) {
	f, s, q := sampleSelf()
	view, err := s.Read(t.Context(), &ent.Tx{}, q.Token, q.Target.Case)
	require.NoError(t, err)
	require.Equal(t, "FILL", view.Stage)
	require.Equal(t, "900.00", view.Offer.Amount)
	require.Equal(t, "2000-02-28", view.Offer.PreviousStart)
	raw, err := json.Marshal(view)
	require.NoError(t, err)
	// 内部控制字段和查重材料均不可见。
	for _, bad := range []string{"PayGroup", "月薪组", "COUNT", "opinion", "内部意见", "Seat", "candidate", "match"} {
		require.NotContains(t, string(raw), bad)
		q.Mask, q.Values = []string{bad}, map[string]string{bad: "changed"}
		require.Error(t, s.Change(t.Context(), &ent.Tx{}, q))
	}
	require.Empty(t, f.saved)
	_, err = s.Read(t.Context(), &ent.Tx{}, "other", q.Target.Case)
	require.ErrorIs(t, err, identity.ErrEntryHidden)
}

// TestPER0035Submit 提交不得越过真实性勾选，银行卡号保留前零。
func TestPER0035Submit(t *testing.T) {
	f, s, q := sampleSelf()
	q.Truth = false
	require.Error(t, s.Change(t.Context(), &ent.Tx{}, q))
	q.Truth = true
	require.NoError(t, s.Change(t.Context(), &ent.Tx{}, q))
	require.Equal(t, "SUBMIT", f.action)
	require.Equal(t, "000012345678", f.saved[0].Values["bank.number"])
	require.Equal(t, "+860012", f.saved[0].Values["phone"])
	// 原单版本、代次和步骤任何一项不同，即使同人也不能写。
	q.Target.Epoch++
	require.Error(t, s.Change(t.Context(), &ent.Tx{}, q))
	q.Target.Epoch--
	f.facts.Form.Mode = "PROXY"
	require.Error(t, s.Change(t.Context(), &ent.Tx{}, q))
	f.facts.Form.Mode, f.facts.Form.Stage = "SELF", "VERIFY"
	require.Error(t, s.Change(t.Context(), &ent.Tx{}, q))
	require.Len(t, f.saved, 1)
}

// TestPER0035Attachments 两面分传、同件勾选、其他证件资料页及卡照分别验证。
func TestPER0035Attachments(t *testing.T) {
	f, s, q := sampleSelf()
	for _, files := range []EntryPhotos{{Front: 1, Back: 1, Card: 2}, {Front: 1, Card: 2}, {Front: 1, Back: 2}, {Card: 1}, {Page: 1, Card: 2}} {
		f.files = files
		require.Error(t, s.Change(t.Context(), &ent.Tx{}, q))
	}
	f.files = EntryPhotos{Front: 1, Both: true, Card: 2}
	require.NoError(t, s.Change(t.Context(), &ent.Tx{}, q))
	// 其他证件不用身份证两面，但必须提供资料页。
	f.facts.Values["identity.kind"], f.facts.Values["identity.number"] = "OTHER", "00123"
	require.Error(t, s.Change(t.Context(), &ent.Tx{}, q))
	f.files = EntryPhotos{Page: 1, Card: 2}
	require.NoError(t, s.Change(t.Context(), &ent.Tx{}, q))
	require.Len(t, f.saved, 2)
}

// TestPER0035Invalid 证件类型、长度、日期校验码及银行约束逐项阻断。
func TestPER0035Invalid(t *testing.T) {
	for key, values := range map[string][]string{
		"name": {"", strings.Repeat("字", 121)}, "phone": {"", "abc", "0012\n"}, "identity.kind": {"X", ""},
		"identity.number": {"", strings.Repeat("1", 65), "990001200002290010", "990001200102290013"},
		"bank.name":       {"", strings.Repeat("字", 61)}, "bank.number": {"", "00001234567", "0000x1234567", strings.Repeat("0", 20)},
		"identity.photo": {""}, "bank.photo": {""},
	} {
		for _, v := range values {
			f, s, q := sampleSelf()
			f.facts.Values[key] = v
			require.Error(t, s.Change(t.Context(), &ent.Tx{}, q), key)
			require.Empty(t, f.saved)
		}
	}
}
