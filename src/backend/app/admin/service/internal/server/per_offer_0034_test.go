// 手工发起以本次原单、岗位和已核准上级为依据，安排和金额只给同一事务的资料仓储。
package server_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// keyRows0034 每一用途单独生成合成密钥，企业匹配键保持一致，登记行留给调用方处理。
func keyRows0034(t *testing.T, items ...string) []data.SecretKey {
	t.Helper()
	k := per.EnvelopeKeys{Tenant: 1, Version: 1}
	rand.Read(k.MatchKey[:])
	rows := make([]data.SecretKey, 0, len(items))
	for _, item := range items {
		rand.Read(k.SealKey[:])
		k.SealCheck, k.MatchCheck = k.Checks()
		rows = append(rows, data.SecretKey{Item: item, Keys: k})
	}
	return rows
}

// keys0034 只返回密钥簿，登记行用完即清理。
func keys0034(t *testing.T, items ...string) *data.SecretKeys {
	t.Helper()
	rows := keyRows0034(t, items...)
	defer clear(rows)
	keys, err := data.NewSecretKeys(rows)
	ensure(t, err)
	return keys
}

// offer0034 真实岗位与上级来自上一份已生效任职。
func offer0034(t *testing.T, a *approvalEnv, first time.Time) (issueInput14, data.ManualOffer) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	priorRosterSample(t, a, first)
	catalog0032(t, db, 4001, first)
	a.reader.call(t, draftPath+"create", draftCreate(), 200)
	row := db.HcmRevision.Query().Order(ent.Desc(hcmrevision.FieldID)).FirstX(ctx)
	f := issueInput(t, a, row)
	// 只有锁内核过的任职才可以用作有效上级。
	p := data.IssuePosition{Tenant: 1, Book: a.book.ID, Store: 4001, Subject: f.subject, Post: db.HcmPerPostVersion.Query().OnlyIDX(ctx), Segments: db.HcmPerSegment.Query().IDsX(ctx)}
	v := per.IssueTerms{PayGroup: "pay1", Currency: "CNY", Unit: "元/月", NoTrial: true, Capacity: "COUNT"}
	v.Arrangement = per.EntryArrangement{Company: "co1", Store: "4001", Position: "post1", Relation: "FULL_TIME", Start: first.Format(time.DateOnly), Supervisor: db.HcmPerPerson.Query().OnlyX(ctx).PersonKey, PayAmount: "97163.09"}
	return f, data.ManualOffer{Position: p, Terms: v}
}

// issueOffer0034 与登记、在办、经办及原单共用同一次受理。
func (f issueInput14) issueOffer0034(ctx context.Context, v data.ManualOffer) error {
	return roles.AttemptTransaction(ctx, f.db, func(tx *ent.Tx) error {
		if _, err := roles.LockPersonnel(ctx, tx, f.actor, roles.AccountOperation{}); err != nil {
			return err
		}
		_, err := v.Issue(ctx, tx, f.record14(ctx, tx))
		return err
	}).Err
}

// TestPER0034SealedOffer 缺金额用途时整笔回滚，成功时保留登记引用及独立用途。
func TestPER0034SealedOffer(t *testing.T) {
	a := onboardSetup(t)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	first, err := time.Parse(time.DateOnly, time.Now().UTC().Format(time.DateOnly))
	ensure(t, err)
	f, v := offer0034(t, a, first)
	v.Store = data.SecretRepo{DB: db, Keys: keys0034(t, "PHONE")}
	if f.issueOffer0034(ctx, v) == nil || db.HcmPerDocket.Query().ExistX(ctx) || db.HcmPerRegistration.Query().ExistX(ctx) {
		t.Fatal("缺发起用途仍建原单或保留登记")
	}
	// 原请求重试必须能正常发起，不得受到失败事务的占位影响。
	v.Store.Keys = keys0034(t, "OFFER")
	ensure(t, f.issueOffer0034(ctx, v))
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	row := db.HcmPerSecret.Query().Where(hcmpersecret.Item("OFFER")).OnlyX(ctx)
	if d.EffectiveOn == nil || !d.EffectiveOn.Equal(first) || row.CaseID == nil || *row.CaseID != d.CaseID || row.CommandID == nil || row.Cipher == nil {
		t.Fatal("缺本次命令或安排日期")
	}
	if !db.HcmPerChange.Query().ExistX(ctx) {
		t.Fatal("安排变更未留下审计")
	}
	inspectOffer0034(t, d, row, v.Terms)
}

// inspectOffer0034 不允许把金额或后台字段复制到登记和冻结引用。
func inspectOffer0034(t *testing.T, d *ent.HcmPerDocket, row *ent.HcmPerSecret, v per.IssueTerms) {
	t.Helper()
	var ref struct {
		Offer        string // 受控安排
		Registration int64  // 首次登记
		Version      int64  // 登记依据
	}
	if json.Unmarshal(d.Form, &ref) != nil || ref.Offer != fmt.Sprint(row.ID) || ref.Registration <= 0 || ref.Version <= 0 {
		t.Fatal("发起安排覆盖登记或丢失引用")
	}
	if bytes.Contains(d.Form, []byte(v.PayGroup)) || bytes.Contains(d.Form, []byte(v.Arrangement.PayAmount)) || bytes.Contains(*row.Cipher, []byte(v.Arrangement.PayAmount)) {
		t.Fatal("发起安排泄露明文")
	}
}
