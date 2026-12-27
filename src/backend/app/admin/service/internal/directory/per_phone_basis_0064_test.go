// 真实合成手机、现行资料版和逐工作用途。号码保留前零，测试期间不复用资料密钥。
package directory

import (
	"context"
	"crypto/rand"
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	retention "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/per/envelope"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/roles"
)

// clock64 此处仅使用合成未到期的两份在职用途。
type clock64 struct{}

// Classify 测试期限来源与资料库共用一个事务。
func (clock64) Classify(_ context.Context, _ *ent.Tx, uses []data.PurgeUse) (map[data.PurgeUse]data.PurgeDecision, error) {
	out := map[data.PurgeUse]data.PurgeDecision{}
	for _, u := range uses {
		out[u] = data.PurgeKeep
	}
	return out, nil
}

// scopes64 合成事项没有证卡混件。
func scopes64(_ context.Context, _ *ent.Tx, links []data.SecretLink) (map[data.SecretLink]per.PurgeScope, error) {
	out := map[data.SecretLink]per.PurgeScope{}
	for _, v := range links {
		out[v] = per.PurgeScope{Certificate: true}
	}
	return out, nil
}

// install64 只在受理前写入现值，后续不从测试原文或上次导出回填号码。
func install64(t *testing.T, db *ent.Client, f *exportTrial) {
	t.Helper()
	if f.grant.phones != nil {
		return
	}
	v := envelope.EnvelopeKeys{Tenant: 1, Version: 1}
	rand.Read(v.MatchKey[:])
	rand.Read(v.SealKey[:])
	v.SealCheck, v.MatchCheck = v.Checks()
	keys, err := data.NewSecretKeys([]data.SecretKey{{Item: "PHONE", Keys: v}})
	if err != nil {
		t.Fatal(err)
	}
	// 仅给这一个工作范围配置资料矩阵与独立文件动作。
	matrixRow13(db, 1, per.InitialFieldMatrix()).ExecX(t.Context())
	repo := data.SecretRepo{DB: db, Keys: keys, Uses: data.UseGuard{Clock: clock64{}, Scopes: scopes64}}
	f.identities64(t, repo)
}

// identities64 独立登记两个人的工作归属，防止用同一份来源自行证明归属。
func (f *exportTrial) identities64(t *testing.T, repo data.SecretRepo) {
	t.Helper()
	f.grant.phones = &dailyPhones{store: repo, source: map[string]dailyPhone{}}
	f.grant.Basis.phoneOwners = map[string]phoneOwner{}
	for _, w := range f.grant.Basis.Works {
		f.grant.phones.source[dailyIdentity(w)] = writePhone64(t, repo, w)
		f.grant.Basis.phoneOwners[dailyIdentity(w)] = phoneOwner{person: w.ID + 100, job: w.ID + 200, org: w.ID + 10, company: "company"}
		delete(w.Fields, "phone")
	}
}

// writePhone64 重用第 3 批正式密封入口，按同一工作创建真实资料和使用期。
func writePhone64(t *testing.T, repo data.SecretRepo, w per.DailyWork) dailyPhone {
	t.Helper()
	ctx := t.Context()
	work := w.ID + 200
	use := data.SecretUse{Tenant: 1, Book: 2, Command: w.ID, Person: w.ID + 100, Company: "company", Subject: w.Root, Scope: fmt.Sprintf("profile:%d:PHONE", work)}
	var row data.ExportPhoneRow
	err := roles.AttemptTransaction(ctx, repo.DB, func(tx *ent.Tx) error {
		body := []byte(w.Fields["phone"])
		defer clear(body)
		ref, e := repo.Write(ctx, tx, data.SecretWrite{Use: use, Item: "PHONE", Plain: body})
		if e != nil {
			return e
		}
		// 只保留本次已生效资料版与原密文定位。
		row = profile64(ctx, tx, ref, work)
		return nil
	}).Err
	if err != nil {
		t.Fatal(err)
	}
	return dailyPhone{row: row, access: phoneAccess64(w)}
}

// profile64 将访问用途准确绑定到同一资料和工作。
func profile64(ctx context.Context, tx *ent.Tx, ref data.SecretRef, work int64) data.ExportPhoneRow {
	person := work - 100
	p := tx.HcmPerProfile.Create().SetTenantID(1).SetFieldCode("PHONE").SetPersonID(person).SetEdition(1).SetActiveFrom(time.Now().Add(-time.Minute)).SetCommandID(work - 200).SetSecretID(ref.ID).SaveX(ctx)
	tx.HcmPerRetention.Update().Where(retention.SecretID(ref.ID)).SetEmploymentID(work).SetProfileID(p.ID).ExecX(ctx)
	return data.ExportPhoneRow{Person: person, Work: work, Company: "company", Profile: p.ID, Edition: p.Edition, Version: p.Version, Ref: ref}
}

// phoneAccess64 查看、生成和下载均由独立的当前门店授权提供。
func phoneAccess64(w per.DailyWork) DailyAssignment {
	q := policy.Request{Tenant: 1, Book: 2, Member: 1, Actor: "合成人甲", Date: "2026-12-26", Objects: []string{w.Fields["store"]}, State: "ACTIVE", Action: "storeView"}
	g := policy.Grant{Tenant: 1, Book: 2, Member: 1, From: time.Now().Add(-time.Hour), Until: time.Now().Add(time.Hour), First: q.Date, Last: q.Date, Enabled: true, Menu: "personnel", Ceiling: q.Objects, Objects: q.Objects}
	read, issue, download := g, g, g
	read.Action, read.State = "storeView", []string{"ACTIVE"}
	read.Fields = map[string][]string{"name": {"read"}, "phone": {"read"}, "staffNo": {"read"}}
	// 文件动作不能继承人员查看范围。
	issue.Action, issue.State, issue.Fields = "export", []string{"STATELESS"}, map[string][]string{"file": {"write"}}
	download.Action, download.State, download.Fields = "export_download", []string{"STATELESS"}, map[string][]string{"file": {"read"}}
	return DailyAssignment{Work: w, Org: w.ID + 10, Company: "company", Request: q, Grants: []policy.Grant{read, issue, download}}
}
