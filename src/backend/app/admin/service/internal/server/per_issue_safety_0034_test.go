// 发单只能在锁内重算计划，并按登记核准的规范摘要和归并链确认本人。
package server_test

import (
	"context"
	"crypto/rand"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperregistration"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/service"
)

// issueProto23 构造直接发起的正式请求对象。
func issueProto23(x *formal0037, key, login, name, company, position string) *api.PersonnelIssueRequest {
	p := x.terms0037()
	p.Company, p.Position = company, position
	return &api.PersonnelIssueRequest{Registration: key, Login: login, Name: name, Mode: "SELF",
		Terms: &api.PersonnelIssueTerms{Company: p.Company, Store: "4001", Position: p.Position, Start: p.Start,
			Employment: p.Employment, NoProbation: p.NoProbation, Supervisor: p.Supervisor, Seat: p.Seat,
			ExemptReason: p.ExemptReason, PayGroup: p.PayGroup, Amount: p.Amount},
		RequestId: rand.Text(), Confirmed: true}
}

// TestPER0034IssueLockedPlan 调用方锁外计划即使过期也不能替代锁内重算和密封依据。
func TestPER0034IssueLockedPlan(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	key := seedRegistration23(t, x)
	in := issueProto23(x, key, x.person.Login, x.person.Name, "co1", "post1")
	stale := &directory.EntryIssuePlan{Login: "stale-login", Digest: "stale",
		Issue: data.EntryIssue{Registration: data.EntryRegistration{Key: "stale-key", Login: "stale-login", Name: "旧姓名", Subject: "stale"}, Store: 4001, Start: x.day, Mode: "SELF"}}
	var sealed directory.EntryIssuePlan
	seal := func(ctx context.Context, tx *ent.Tx, id int64, plan directory.EntryIssuePlan) (data.EntryRefs, error) {
		sealed = plan
		terms := service.IssuedTerms{Offer: plan.Offer, Proxy: service.ProxyReason{Kind: plan.Proxy.Kind, Detail: plan.Proxy.Detail}}
		return terms.Seal(x.store, plan.Issue)(ctx, tx, id)
	}
	id, err := x.maker.RegisterEntry(x.ctx, directory.EntryRegistrationCommand{Request: in, Issue: stale.Issue, Plan: stale, IssueSeal: seal})
	ensure(t, err)
	require.NotZero(t, id)
	require.Equal(t, key, sealed.Issue.Registration.Key)
	require.Equal(t, x.person.Login, sealed.Issue.Registration.Login)
	require.Equal(t, x.person.Name, sealed.Issue.Registration.Name)
	require.Equal(t, "co1", sealed.Offer.Company)
	require.Equal(t, 1, x.db.Client.User.Query().Where(user.Username(x.person.Login)).CountX(x.ctx))
	require.Zero(t, x.db.Client.User.Query().Where(user.Username("stale-login")).CountX(x.ctx))
}

// TestPER0034IssueDigestBinding 已核登记的登录名和姓名必须与请求一致，否则整笔拒绝。
func TestPER0034IssueDigestBinding(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	key := seedRegistration23(t, x)
	beforeUsers := x.db.Client.User.Query().CountX(x.ctx)
	beforeDockets := x.db.Client.HcmPerDocket.Query().CountX(x.ctx)
	// 更换登录名或姓名都不能复用原登记账号选择。
	for _, body := range []object{
		func() object {
			q := issueBody23(key, "another-login", x.person.Name, x.day)
			q["terms"].(object)["supervisor"] = x.supervisor
			return q
		}(),
		func() object {
			q := issueBody23(key, x.person.Login, "改过的姓名", x.day)
			q["terms"].(object)["supervisor"] = x.supervisor
			return q
		}(),
	} {
		got := x.reader.call(t, issuePath, body, 409)
		require.Equal(t, "PER_CONFLICT", got["reason"])
	}
	require.Equal(t, beforeUsers, x.db.Client.User.Query().CountX(x.ctx))
	require.Equal(t, beforeDockets, x.db.Client.HcmPerDocket.Query().CountX(x.ctx))
	require.Zero(t, x.db.Client.HcmCommand.Query().Where(hcmcommand.ActionCode("PER_ENTRY_ISSUE")).CountX(x.ctx))
	require.Equal(t, "VERIFIED", x.db.Client.HcmPerRegistration.Query().Where(hcmperregistration.RegKey(key)).OnlyX(x.ctx).State)
	// 原核准账号选择仍可正常发单。
	good := issueBody23(key, x.person.Login, x.person.Name, x.day)
	good["terms"].(object)["supervisor"] = x.supervisor
	x.reader.call(t, issuePath, good, 200)
}

// TestPER0034ManualSourceMarker 无外部来源的手工发单采用受控标记和同一规范摘要。
func TestPER0034ManualSourceMarker(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	key := "reg-" + rand.Text()
	q := issueBody23(key, x.person.Login, x.person.Name, x.day)
	q["terms"].(object)["supervisor"] = x.supervisor
	got := x.reader.call(t, issuePath, q, 200)
	require.Equal(t, "FILL", got["state"])
	row := x.db.Client.HcmPerRegistration.Query().Where(hcmperregistration.RegKey(key)).OnlyX(x.ctx)
	require.NotNil(t, row.VerifiedRef)
	require.True(t, strings.HasPrefix(*row.VerifiedRef, "manual:"), *row.VerifiedRef)
	d := directory.NewEntryRegistrationDigests(directory.EntryRegistrationDigestInput{
		Tenant: 1, Book: x.book.ID, Company: "co1", Store: "4001", Key: key, Login: x.person.Login, Name: x.person.Name,
	})
	require.Equal(t, d.Body, *row.BodyDigest)
	require.Equal(t, d.Scope, row.ScopeDigest)
}

// TestPER0034MergedIssueOwner 已合并旧档的已核登记按保留人复用原账号，并拒绝无唯一绑定旧档新开户。
func TestPER0034MergedIssueOwner(t *testing.T) {
	x := startFormal0037(t)
	first := x.employ0037(t, formalApplicant0037{})
	db, ctx := x.db.Client, x.ctx
	root := db.HcmPerPerson.GetX(ctx, first.PersonID)
	rootLogin, rootName := x.person.Login, x.person.Name
	binding := db.HcmPersonBinding.Query().Where(hcmpersonbinding.PersonKey(root.PersonKey), hcmpersonbinding.EndedAtIsNil()).OnlyX(ctx)
	// 第二家公司提供独立有效上级。
	x.secondCompany0037(t)
	old := db.HcmPerPerson.Create().SetTenantID(1).SetOriginBookID(root.OriginBookID).SetRevisionID(root.RevisionID).
		SetPersonKey("merged-old-23").SetPersonNo("P0098").SetDisplayName("旧档合成人员").SetState("MERGED").
		SetCanonicalID(root.ID).SetProofRef("merged").SaveX(ctx)
	key := "reg-" + rand.Text()
	seedVerifiedSubject23(t, x, key, "co2", old.PersonKey, rootLogin, rootName)
	users := db.User.Query().CountX(ctx)
	got := x.reader.call(t, issuePath, issueBodyForCompany23(x, key, rootLogin, rootName, "co2", "post2"), 200)
	require.Equal(t, "FILL", got["state"])
	caseID := int64Must23(t, got["caseId"])
	access := db.HcmPerEntryAccess.Query().Where(hcmperentryaccess.CaseID(caseID)).OnlyX(ctx)
	require.Equal(t, int64(binding.UserID), access.UserID)
	require.Equal(t, users, db.User.Query().CountX(ctx))
	require.Equal(t, root.PersonKey, db.HcmPerRegistration.Query().Where(hcmperregistration.RegKey(key)).OnlyX(ctx).SubjectKey)
	docket := db.HcmPerDocket.Query().Where(hcmperdocket.CaseID(caseID)).OnlyX(ctx)
	require.NotNil(t, docket.PersonID)
	require.Equal(t, root.ID, *docket.PersonID)
	// 保留人缺少唯一有效绑定时不得改为新开账号。
	target := db.HcmPerPerson.Create().SetTenantID(1).SetOriginBookID(root.OriginBookID).SetRevisionID(root.RevisionID).
		SetPersonKey("bindingless-root-23").SetPersonNo("P0097").SetDisplayName("无绑定保留人").SetState("ACTIVE").
		SetProofRef("active").SaveX(ctx)
	broken := db.HcmPerPerson.Create().SetTenantID(1).SetOriginBookID(root.OriginBookID).SetRevisionID(root.RevisionID).
		SetPersonKey("broken-old-23").SetPersonNo("P0096").SetDisplayName("断链合成人员").SetState("MERGED").
		SetCanonicalID(target.ID).SetProofRef("merged").SaveX(ctx)
	brokenKey := "reg-" + rand.Text()
	seedVerifiedSubject23(t, x, brokenKey, "co2", broken.PersonKey, "broken-login", "断链新人")
	beforeUsers := db.User.Query().CountX(ctx)
	beforeDockets := db.HcmPerDocket.Query().CountX(ctx)
	rejected := x.reader.call(t, issuePath, issueBodyForCompany23(x, brokenKey, "broken-login", "断链新人", "co2", "post2"), 409)
	require.Equal(t, "PER_CONFLICT", rejected["reason"])
	require.Equal(t, beforeUsers, db.User.Query().CountX(ctx))
	require.Equal(t, beforeDockets, db.HcmPerDocket.Query().CountX(ctx))
	require.Equal(t, "VERIFIED", db.HcmPerRegistration.Query().Where(hcmperregistration.RegKey(brokenKey)).OnlyX(ctx).State)
}

// seedVerifiedSubject23 预置指定主体键的已核登记，摘要按请求账号生成。
func seedVerifiedSubject23(t *testing.T, x *formal0037, key, company, subject, login, name string) {
	t.Helper()
	d := directory.NewEntryRegistrationDigests(directory.EntryRegistrationDigestInput{
		Tenant: 1, Book: x.book.ID, Company: company, Store: "4001", Key: key, Login: login, Name: name,
	})
	x.db.Client.HcmPerRegistration.Create().SetTenantID(1).SetIssueBookID(x.book.ID).
		SetIssuerMember(int64(x.maker.User.MembershipID)).SetCompanyKey(company).SetRegKey(key).
		SetSubjectKey(subject).SetState("VERIFIED").SetVerifiedRef("verified").
		SetBodyDigest(d.Body).SetScopeDigest(d.Scope).SaveX(x.ctx)
}

// issueBodyForCompany23 按指定公司岗位生成直接发起请求。
func issueBodyForCompany23(x *formal0037, registration, login, name, company, position string) object {
	return object{"registration": registration, "login": login, "name": name, "mode": "SELF",
		"terms": object{"company": company, "store": "4001", "position": position, "start": x.day, "employment": "FULL_TIME",
			"noProbation": true, "supervisor": x.supervisor, "payGroup": "pay2", "amount": "6300", "seat": "COUNT"},
		"requestId": rand.Text(), "confirmed": true}
}

// int64Must23 从回执编号文本读取整型。
func int64Must23(t *testing.T, v any) int64 {
	t.Helper()
	s, ok := v.(string)
	if !ok || s == "" {
		t.Fatal("缺少编号")
	}
	n := int64(0)
	for _, ch := range s {
		if ch < '0' || ch > '9' {
			t.Fatal("非十进制编号", s)
		}
		n = n*10 + int64(ch-'0')
	}
	return n
}
