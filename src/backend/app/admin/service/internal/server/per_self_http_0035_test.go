// 本人专用入口经真实登录、读取、暂存、上传、声明和代录确认走完整 HTTP 链路。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	khttp "github.com/go-kratos/kratos/v2/transport/http"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// selfOpen0035 从真实登记激活并登录本人专用入口。
func (x *formal0037) selfOpen0035(t *testing.T, d *ent.HcmPerDocket) (*intake0035, *fixture) {
	t.Helper()
	o := &originals21{approvalEnv: x.approvalEnv, store: x.store, d: d}
	o.store.Uses = data.UseGuard{Clock: o, Scopes: o.scopes}
	v := &intake0035{originals21: o, ctx: x.ctx}
	v.platform.Materials = func(int64) data.SecretRepo { return v.store }
	s := x.session0037(t, v)
	return v, x.selfLogin0037(t, v, s)
}

// selfRelogin0035 使用已启用的本人账号重新登录，不签发第二张启用票。
func (x *formal0037) selfRelogin0035(t *testing.T, v *intake0035) *fixture {
	t.Helper()
	a := v.db.Client.HcmPerEntryAccess.Query().Where(hcmperentryaccess.CaseID(v.d.CaseID), hcmperentryaccess.StateNEQ("INVALID")).FirstX(v.ctx)
	u := v.db.Client.User.GetX(v.ctx, uint32(a.UserID))
	pwd := x.logins[v.d.SubjectKey]
	if pwd == "" {
		t.Fatal("本人账号缺少本次登录口令")
	}
	return perLoginHTTP(t, x.fixture, object{"username": *u.Username, "password": pwd, "grant_type": "password"})
}

// selfChangeBody0035 页面定位只取当前库内版本，用于新请求或重放。
func (v *intake0035) selfChangeBody0035(t *testing.T, values map[string]string, request string) object {
	t.Helper()
	body := v.selfBody0037(t, values)
	if request != "" {
		body["requestId"] = request
	}
	return body
}

// selfAnswerBody0035 本人确认或报错只带当前版本和本次请求号。
func (v *intake0035) selfAnswerBody0035(t *testing.T, action string, fields []string, reason, request string) object {
	t.Helper()
	v.refresh0037(t)
	if request == "" {
		request = rand.Text()
	}
	body := object{"caseId": strconv.FormatInt(v.d.CaseID, 10), "requestId": request,
		"revision": strconv.FormatInt(v.d.RevisionID, 10), "version": strconv.FormatInt(v.d.Version, 10),
		"epoch": strconv.FormatInt(v.d.FillEpoch, 10), "action": action}
	if len(fields) > 0 {
		body["fields"] = fields
	}
	if reason != "" {
		body["reason"] = reason
	}
	return body
}

// selfEvidenceCount 统计本修订某类本人证据数量，重放不得追加第二份。
func (v *intake0035) selfEvidenceCount(t *testing.T, event string) int {
	t.Helper()
	return v.db.Client.HcmPerEvidence.Query().Where(hcmperevidence.TenantID(1), hcmperevidence.RevisionID(v.d.RevisionID),
		hcmperevidence.EventKey(event)).CountX(v.ctx)
}

// selfProxyStatus0035 使用现有原单查询核对本人结论，不手动写证据表。
func (v *intake0035) selfProxyStatus0035(t *testing.T) per.ProxyRecord {
	t.Helper()
	d := v.db.Client.HcmPerDocket.GetX(v.ctx, v.d.ID)
	sample := &takeoverSample{approvalEnv: v.approvalEnv, docket: d, before: v.db.Client.HcmRevision.GetX(v.ctx, d.RevisionID)}
	return sample.status0036(t, v.store.Session)
}

// TestPER0035SelfEntryHTTP 本人经 HTTP 保存、换图、声明，断网重试只成一次。
func TestPER0035SelfEntryHTTP(t *testing.T) {
	x := startFormal0037(t)
	x.prepareApplicant0037(t, formalApplicant0037{})
	d := x.register0037(t)
	v, f := x.selfOpen0035(t, d)
	caseID := strconv.FormatInt(v.d.CaseID, 10)
	// 未登录与伪造令牌都按会话拒绝，不返回任何单据内容。
	ghost := &fixture{http: f.http}
	ghost.call(t, selfRead0037Path, object{"caseId": caseID}, 401)
	ghost.token = "forged"
	ghost.call(t, selfRead0037Path, object{"caseId": caseID}, 401)
	// 本人读取当前步骤、可改项、安排与金额；工资组、编制与意见不在投影内。
	view := v.selfRead0037(t, f)
	require.Equal(t, "FILL", view["stage"])
	require.Equal(t, "待填写", view["message"])
	require.Equal(t, []any{"SAVE", "SUBMIT"}, view["actions"])
	offer := view["offer"].(object)
	require.Equal(t, "6300.00", offer["amount"])
	require.Equal(t, "co1", offer["company"])
	require.Equal(t, "post1", offer["position"])
	require.Equal(t, "CNY", offer["currency"])
	require.Equal(t, "MONTH", offer["unit"])
	require.Contains(t, fmt.Sprint(view["allowed"]), "name")
	require.NotContains(t, fmt.Sprint(view["allowed"]), "payGroup")
	// 借传其他单号与不存在同错，不泄露他人单据。
	f.call(t, selfRead0037Path, object{"caseId": strconv.FormatInt(v.d.CaseID+100000, 10)}, 404)
	// 旧页面版本先给版本冲突提示，不推进填写稿。
	stale := v.selfChangeBody0035(t, x.person.details0037(), "")
	stale["version"] = "999"
	conflict := f.call(t, "my-entry/save", stale, 409)
	require.Contains(t, fmt.Sprint(conflict["message"]), "资料版本已变化")
	// 首次暂存与同请求号重试只推进一版并只保留一条受理。
	request := rand.Text()
	values := x.person.details0037()
	saveBody := v.selfChangeBody0035(t, values, request)
	first := f.call(t, "my-entry/save", saveBody, 200)
	v.refresh0037(t)
	require.Equal(t, strconv.FormatInt(v.d.Version, 10), fmt.Sprint(first["version"]))
	beforeRetry := v.d.Version
	retry := f.call(t, "my-entry/save", saveBody, 200)
	require.Equal(t, first["version"], retry["version"])
	require.Equal(t, beforeRetry, v.db.Client.HcmPerDocket.GetX(v.ctx, v.d.ID).Version)
	require.Equal(t, 1, v.db.Client.HcmCommand.Query().Where(hcmcommand.TenantID(1),
		hcmcommand.ActionCode("PER_SELF_SAVE"), hcmcommand.RequestKey(request)).CountX(v.ctx))
	// 同一请求号更换内容必须冲突，不能伪装重放。
	diff := object{}
	for k, value := range saveBody {
		diff[k] = value
	}
	changedValues := map[string]string{}
	for k, value := range values {
		changedValues[k] = value
	}
	changedValues["phone"] = "+8613900000001"
	diff["values"] = changedValues
	f.call(t, "my-entry/save", diff, 409)
	// 本人改手机号后回读新值，不能写回共用或安排字段。
	updateBody := v.selfChangeBody0035(t, map[string]string{"phone": "+8613900000002"}, rand.Text())
	f.call(t, "my-entry/save", updateBody, 200)
	view = v.selfRead0037(t, f)
	require.Equal(t, "+8613900000002", view["values"].(object)["phone"])
	// 上传证件和银行卡原件，替换证件须递增版本并刷新原件。
	v.selfPhoto0037(t, f, "ID_BOTH")
	v.selfPhoto0037(t, f, "BANK_CARD")
	view = v.selfRead0037(t, f)
	require.Equal(t, "1", view["values"].(object)["identity.photo"])
	require.Equal(t, "1", view["values"].(object)["bank.photo"])
	v.selfPhoto0037(t, f, "ID_BOTH")
	var form data.FormContent
	require.NoError(t, json.Unmarshal(v.d.Form, &form))
	require.Equal(t, int64(2), form.Originals.Files[0].Edition)
	// 缺少真实性声明不能提交。
	noTruth := v.selfChangeBody0035(t, nil, rand.Text())
	f.call(t, "my-entry/declare", noTruth, 400)
	// 声明与原单切步同一次提交，重试不追加第二份真实性证据。
	declare := v.selfChangeBody0035(t, nil, rand.Text())
	declare["truth"] = true
	declared := f.call(t, "my-entry/declare", declare, 200)
	v.refresh0037(t)
	require.Equal(t, "VERIFY", declared["stage"])
	require.Equal(t, strconv.FormatInt(v.d.Version, 10), fmt.Sprint(declared["version"]))
	replayed := f.call(t, "my-entry/declare", declare, 200)
	require.Equal(t, declared["version"], replayed["version"])
	require.Equal(t, 1, v.selfEvidenceCount(t, "ENTRY_TRUTH"))
	// 声明后回读进入等待 HR 核验，旧页面不能再改资料。
	view = v.selfRead0037(t, f)
	require.Equal(t, "VERIFY", view["stage"])
	require.Equal(t, "等待 HR 核验", view["message"])
	require.Empty(t, view["actions"])
	old := v.selfChangeBody0035(t, map[string]string{"name": "合成姓名乙"}, rand.Text())
	old["version"] = strconv.FormatInt(v.d.Version-1, 10)
	f.call(t, "my-entry/save", old, 409)
	// 取消后只保留状态提示，不返回资料、安排或动作。
	v.db.Client.HcmPerEntryAccess.Update().Where(hcmperentryaccess.CaseID(v.d.CaseID),
		hcmperentryaccess.StateIn("WRITABLE", "READ_ONLY")).SetState("CANCELLED").
		SetExpiresAt(time.Now().UTC().Add(24 * time.Hour)).ExecX(v.ctx)
	v.db.Client.HcmPerDocket.UpdateOneID(v.d.ID).SetStage("CANCELLED").AddVersion(1).ExecX(v.ctx)
	cancelled := v.selfRead0037(t, f)
	require.Equal(t, "CANCELLED", cancelled["stage"])
	require.Contains(t, fmt.Sprint(cancelled["message"]), "已取消")
	require.Empty(t, cancelled["actions"])
	require.Empty(t, cancelled["allowed"])
	require.Empty(t, cancelled["values"])
	require.Empty(t, cancelled["reasons"])
	require.Empty(t, cancelled["offer"])
}

// TestPER0035SelfEntryProxyHTTP 代录内容由本人经 HTTP 查看、确认或报错，重放只留一份证据。
func TestPER0035SelfEntryProxyHTTP(t *testing.T) {
	x, v := formalProxy0036(t)
	x.submitProxy0036(t, v)
	s := x.session0037(t, v)
	f := x.selfLogin0037(t, v, s)
	view := v.selfRead0037(t, f)
	require.Equal(t, "VERIFY", view["stage"])
	values := view["values"].(object)
	require.Equal(t, x.person.Name, values["name"])
	require.Equal(t, x.person.Identity, values["identity.number"])
	require.Equal(t, x.person.Card, values["bank.number"])
	require.Equal(t, "6300.00", view["offer"].(object)["amount"])
	require.ElementsMatch(t, []any{"CONFIRM", "DISPUTE"}, view["actions"])
	// 本人确认只追加一份证据，同请求号重试不重复写入。
	confirm := v.selfAnswerBody0035(t, "CONFIRM", nil, "", rand.Text())
	confirmed := f.call(t, "my-entry/answer", confirm, 200)
	require.Equal(t, "", confirmed["state"])
	require.Equal(t, "本人已确认", v.selfProxyStatus0035(t).Label())
	retry := f.call(t, "my-entry/answer", confirm, 200)
	require.Equal(t, confirmed["version"], retry["version"])
	same := f.call(t, "my-entry/answer", confirm, 200)
	require.Equal(t, "", same["state"])
	proxyEvents := v.db.Client.HcmPerEvidence.Query().Where(hcmperevidence.RevisionID(v.d.RevisionID),
		hcmperevidence.EventKey("ENTRY_PROXY")).CountX(v.ctx)
	require.Equal(t, 2, proxyEvents)
	// 经办再改银行名称后旧确认作废，本人读取新内容并重新确认。
	// HR 代录改写入口由 b36e 线提供，此处沿用其既有正式代录夹具推动原单。
	x.person.Bank = "示例银行新城支行"
	v.proxySave0036(t, v.proxyMaterial0036(t, "EDIT", "PROXY_SUBMIT"), map[string]string{"bank.name": x.person.Bank, "bank.number": x.person.Card})
	require.Equal(t, "本人未确认", v.selfProxyStatus0035(t).Label())
	view = v.selfRead0037(t, f)
	require.Equal(t, x.person.Bank, view["values"].(object)["bank.name"])
	f.call(t, "my-entry/answer", v.selfAnswerBody0035(t, "CONFIRM", nil, "", rand.Text()), 200)
	require.Equal(t, "本人已确认", v.selfProxyStatus0035(t).Label())
	proxyEvents += 2
	// 点有误须写明原因并选择项目，原因只以密文引用落账。
	dispute := v.selfAnswerBody0035(t, "DISPUTE", []string{"phone"}, "手机号填写有误", rand.Text())
	disputed := f.call(t, "my-entry/answer", dispute, 200)
	require.Equal(t, "CHECK", disputed["state"])
	require.Equal(t, "本人说有误", v.selfProxyStatus0035(t).Label())
	replayed := f.call(t, "my-entry/answer", dispute, 200)
	require.Equal(t, "CHECK", replayed["state"])
	require.Equal(t, proxyEvents+1, v.db.Client.HcmPerEvidence.Query().Where(hcmperevidence.RevisionID(v.d.RevisionID),
		hcmperevidence.EventKey("ENTRY_PROXY")).CountX(v.ctx))
	last := v.db.Client.HcmPerEvidence.Query().Where(hcmperevidence.RevisionID(v.d.RevisionID),
		hcmperevidence.EventKey("ENTRY_PROXY")).Order(ent.Desc(hcmperevidence.FieldEdition)).FirstX(v.ctx)
	require.NotNil(t, last.ReasonRef)
	require.Positive(t, v.db.Client.HcmPerSecret.Query().Where(hcmpersecret.ID(*last.ReasonRef),
		hcmpersecret.Item("REASON"), hcmpersecret.CaseID(v.d.CaseID)).CountX(v.ctx))
	// 异议未解决时不能直接确认，读取时显示等待 HR 核实。
	f.call(t, "my-entry/answer", v.selfAnswerBody0035(t, "CONFIRM", nil, "", rand.Text()), 409)
	blocked := v.selfRead0037(t, f)
	require.Equal(t, "等待 HR 核实", blocked["message"])
	require.Empty(t, blocked["actions"])
	// 缺原因或空字段的报错直接拒绝。
	f.call(t, "my-entry/answer", v.selfAnswerBody0035(t, "DISPUTE", []string{"phone"}, "", rand.Text()), 400)
	f.call(t, "my-entry/answer", v.selfAnswerBody0035(t, "DISPUTE", nil, "缺少项目", rand.Text()), 400)
}

// swapSharedProfile0035 模拟另一家公司在用资料换版（0026 正式入口尚未合入），走生产资料采用接口。
func swapSharedProfile0035(t *testing.T, x *formal0037, v *intake0035, field, value string) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), x.db.Client
	row := db.HcmPerDocket.GetX(ctx, v.d.ID)
	require.NotNil(t, row.PersonID)
	root := *row.PersonID
	cmd := v.command(t, "PER_TEST_PROFILE_CHANGE")
	item := "NAME"
	if field == "PHONE" {
		item = "PHONE"
	}
	ensure(t, roles.AttemptTransaction(t.Context(), db, func(tx *ent.Tx) error {
		p := db.HcmPerPerson.GetX(ctx, root)
		at := time.Now().UTC()
		uses, err := data.LockProfileWorks(ctx, tx, data.ProfileWorkQuery{Tenant: p.TenantID, Person: p.ID, At: at})
		if err != nil {
			return err
		}
		if len(uses) == 0 {
			return errors.New("模拟换版缺少在职用途")
		}
		prof, err := tx.HcmPerProfile.Query().Where(hcmperprofile.TenantID(p.TenantID), hcmperprofile.PersonID(p.ID),
			hcmperprofile.FieldCode(field), hcmperprofile.ActiveUntilIsNil()).Order(ent.Desc(hcmperprofile.FieldEdition)).Only(ctx)
		if err != nil {
			return err
		}
		use := data.SecretUse{Tenant: p.TenantID, Book: row.BookID, Command: cmd.ID, Person: p.ID, Company: row.CompanyKey,
			Subject: p.PersonKey, Scope: "profile/change"}
		ref, err := x.store.Write(ctx, tx, data.SecretWrite{Use: use, Item: item, Plain: []byte(value)})
		if err != nil {
			return err
		}
		rev := row.RevisionID
		_, err = data.AdoptProfile(ctx, tx, data.ProfileAdoption{Keys: x.store.Keys, Tenant: p.TenantID, Person: p.ID,
			Field: field, Previous: prof.ID, Expected: prof.Version, Secret: ref.ID, Revision: &rev,
			Command: cmd.ID, At: at, Uses: uses})
		return err
	}).Err)
}

// TestPER0035SelfEntryProfileHTTP 未送审共用资料换版只作废相关核验，在审时必须先撤回或退回。
func TestPER0035SelfEntryProfileHTTP(t *testing.T) {
	x := startFormal0037(t)
	first := x.employ0037(t, formalApplicant0037{})
	x.prepareApplicant0037(t, formalApplicant0037{Company: "co2", Existing: first.PersonID})
	d := x.register0037(t)
	v, f := x.selfOpen0035(t, d)
	// 已有在职档案时共用值只读，首次读取按现档收窄并只允许补本单照片。
	initial := v.selfRead0037(t, f)
	require.Equal(t, "FILL", initial["stage"])
	require.NotContains(t, fmt.Sprint(initial["allowed"]), "name")
	v.selfPhoto0037(t, f, "ID_BOTH")
	v.selfPhoto0037(t, f, "BANK_CARD")
	view := v.selfRead0037(t, f)
	require.Equal(t, "FILL", view["stage"])
	require.NotContains(t, fmt.Sprint(view["allowed"]), "name")
	v.selfDeclare0037(t, f, view)
	// 未送审时共用姓名换版只点名新姓名，其他资料继续沿用原值。
	swapSharedProfile0035(t, x, v, "NAME", "合成新名")
	view = v.selfRead0037(t, f)
	require.Equal(t, "SUPPLEMENT", view["stage"])
	require.Contains(t, fmt.Sprint(view["reasons"]), "在用资料已变化")
	require.Len(t, view["reasons"].(object), 1)
	require.Equal(t, "合成新名", view["values"].(object)["name"])
	require.Equal(t, "+8613900000000", view["values"].(object)["phone"])
	// 重认只读新姓名版本后可继续补交。
	confirm := view["confirm"].(object)
	require.Len(t, confirm, 1)
	body := v.selfChangeBody0035(t, nil, rand.Text())
	body["truth"] = true
	body["confirm"] = object{"name": fmt.Sprint(confirm["name"])}
	f.call(t, "my-entry/declare", body, 200)
	v.refresh0037(t)
	v.readDraft0037(t)
	// 送审后进入审批在审，本人再改资料必须先撤回或退回。
	for _, field := range []per.PhotoField{per.IDType, per.IDName, per.IDNumber, per.IDExpiry, per.CardNumber, per.CardBank, per.CardHolder} {
		v.verifyField0037(t, field)
	}
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	require.Equal(t, "PENDING", sent["state"])
	v.refresh0037(t)
	// 在审期间共用电话再次换版，本人保存必须被拒并给出撤回或退回提示。
	before := v.db.Client.HcmPerDocket.GetX(v.ctx, v.d.ID)
	swapSharedProfile0035(t, x, v, "PHONE", "+8613900000008")
	inReview := v.selfRead0037(t, f)
	require.Equal(t, "PENDING", inReview["stage"])
	require.Equal(t, "公司正在审批", inReview["message"])
	stale := v.selfChangeBody0035(t, map[string]string{"phone": "+8613900000009"}, rand.Text())
	got := f.call(t, "my-entry/save", stale, 409)
	require.Contains(t, fmt.Sprint(got["message"]), "请先撤回或退回")
	after := v.db.Client.HcmPerDocket.GetX(v.ctx, v.d.ID)
	require.Equal(t, before.Version, after.Version)
	require.Equal(t, before.Form, after.Form)
}

// TestPER0035SelfEntryOtherCaseHTTP 本人令牌只能看办自己的单，换成他单编号读写均不可见。
func TestPER0035SelfEntryOtherCaseHTTP(t *testing.T) {
	x := startFormal0037(t)
	x.prepareApplicant0037(t, formalApplicant0037{})
	first := x.register0037(t)
	v, f := x.selfOpen0035(t, first)
	x.prepareApplicant0037(t, formalApplicant0037{Subject: "other-self", Login: "otherself", Name: "合成他单",
		Identity: document0037(9), Phone: "+8613900000009", Bank: "合成银行", Card: "000012345679"})
	other := x.register0037(t)
	require.NotEqual(t, first.CaseID, other.CaseID)
	before := x.db.Client.HcmPerDocket.GetX(x.ctx, other.ID)
	caseID := strconv.FormatInt(other.CaseID, 10)
	f.call(t, selfRead0037Path, object{"caseId": caseID}, 404)
	change := v.selfChangeBody0035(t, map[string]string{"name": "合成他名"}, rand.Text())
	change["caseId"], change["revision"] = caseID, strconv.FormatInt(other.RevisionID, 10)
	change["version"], change["epoch"] = strconv.FormatInt(other.Version, 10), strconv.FormatInt(other.FillEpoch, 10)
	f.call(t, "my-entry/save", change, 404)
	upload := object{"caseId": caseID, "requestId": rand.Text(), "revision": strconv.FormatInt(other.RevisionID, 10),
		"version": strconv.FormatInt(other.Version, 10), "epoch": strconv.FormatInt(other.FillEpoch, 10),
		"phase": "BEGIN", "category": "ID_BOTH", "sequence": 1, "edition": "1", "extension": "png",
		"size": "16", "digest": strings.Repeat("a", 64)}
	f.call(t, "my-entry/photo", upload, 404)
	answer := v.selfAnswerBody0035(t, "CONFIRM", nil, "", rand.Text())
	answer["caseId"], answer["revision"] = caseID, strconv.FormatInt(other.RevisionID, 10)
	answer["version"], answer["epoch"] = strconv.FormatInt(other.Version, 10), strconv.FormatInt(other.FillEpoch, 10)
	f.call(t, "my-entry/answer", answer, 404)
	after := x.db.Client.HcmPerDocket.GetX(x.ctx, other.ID)
	require.Equal(t, before.Version, after.Version)
	require.Equal(t, before.Form, after.Form)
}

// TestPER0035SelfEntryModeHTTP 本人入口只在已装配数据库的选账模式注册，不进免登录名单。
func TestPER0035SelfEntryModeHTTP(t *testing.T) {
	registered := func(f *fixture, path string) bool {
		t.Helper()
		found := false
		ensure(t, f.http.(*khttp.Server).WalkRoute(func(r khttp.RouteInfo) error {
			if r.Path == path {
				found = true
			}
			return nil
		}))
		return found
	}
	// 目录与未选账整合模式不注册本人入口。
	for _, build := range []func(*testing.T) *fixture{directoryFixture, workspaceFixture} {
		f := build(t)
		require.False(t, registered(f, "/admin/v1/my-entry/read"))
		require.False(t, registered(f, "/admin/v1/my-entry/photo"))
	}
	// 选账模式真实注册并校验专用会话，空令牌和伪造令牌均为会话失效。
	f := bookFixture(t)
	require.True(t, registered(f, "/admin/v1/my-entry/read"))
	// 会话校验先于资料服务装配，缺令牌同样要求重新登录。
	f.platform.Materials = func(int64) data.SecretRepo { return data.SecretRepo{} }
	f.call(t, selfRead0037Path, object{"caseId": "1"}, 401)
	f.token = "forged"
	f.call(t, selfRead0037Path, object{"caseId": "1"}, 401)
}
