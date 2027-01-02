// 本人专用入口经真实登录、读取、暂存、上传、声明和代录确认走完整 HTTP 链路。
package server_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	khttp "github.com/go-kratos/kratos/v2/transport/http"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/server"
	"go-wind-admin/pkg/entgo/viewer"
)

// selfChangeBody0035 页面定位只取当前库内版本，用于新请求或重放。
func (v *intake0035) selfChangeBody0035(t *testing.T, values map[string]string, request string) object {
	t.Helper()
	body := v.selfBody0037(t, values)
	if request != "" {
		body["requestId"] = request
	}
	return body
}

// selfAnswer0035 一次代录确认或报错的请求参数。
type selfAnswer0035 struct {
	Action  string
	Fields  []string
	Reason  string
	Request string
}

// selfAnswerBody0035 本人确认或报错只带当前版本和本次请求号。
func (v *intake0035) selfAnswerBody0035(t *testing.T, q selfAnswer0035) object {
	t.Helper()
	v.refresh0037(t)
	if q.Request == "" {
		q.Request = rand.Text()
	}
	body := object{"caseId": strconv.FormatInt(v.d.CaseID, 10), "requestId": q.Request,
		"revision": strconv.FormatInt(v.d.RevisionID, 10), "version": strconv.FormatInt(v.d.Version, 10),
		"epoch": strconv.FormatInt(v.d.FillEpoch, 10), "action": q.Action}
	// 确认不带字段和原因，报错才带项目与说明。
	if len(q.Fields) > 0 {
		body["fields"] = q.Fields
	}
	if q.Reason != "" {
		body["reason"] = q.Reason
	}
	return body
}

// selfEvidenceCount 统计本修订某类本人证据数量，重放不得追加第二份。
func (v *intake0035) selfEvidenceCount(t *testing.T, event string) int {
	t.Helper()
	return v.db.Client.HcmPerEvidence.Query().Where(hcmperevidence.TenantID(1), hcmperevidence.RevisionID(v.d.RevisionID),
		hcmperevidence.EventKey(event)).CountX(v.ctx)
}

// selfProxyEvents0035 统计本修订代录证据数量。
func (v *intake0035) selfProxyEvents0035(t *testing.T) int {
	t.Helper()
	return v.db.Client.HcmPerEvidence.Query().Where(hcmperevidence.RevisionID(v.d.RevisionID),
		hcmperevidence.EventKey("ENTRY_PROXY")).CountX(v.ctx)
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
	selfRejectGuests0035(t, v, f)
	selfAssertFirstView0035(t, v.selfRead0037(t, f))
	selfAssertMissingCase0035(t, v, f)
	selfSaveFlow0035(t, x, v, f)
	selfUploadFlow0035(t, x, v, f)
	selfDeclareFlow0035(t, v, f)
	selfCancelledView0035(t, v, f)
}

// selfRejectGuests0035 未登录和伪造令牌都不返回任何单据内容。
func selfRejectGuests0035(t *testing.T, v *intake0035, f *fixture) {
	t.Helper()
	caseID := strconv.FormatInt(v.d.CaseID, 10)
	ghost := &fixture{http: f.http}
	ghost.call(t, selfRead0037Path, object{"caseId": caseID}, 401)
	ghost.token = "forged"
	ghost.call(t, selfRead0037Path, object{"caseId": caseID}, 401)
}

// selfAssertFirstView0035 校验首次页面的步骤、动作、安排和允许项白名单。
func selfAssertFirstView0035(t *testing.T, view object) {
	t.Helper()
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
}

// selfAssertMissingCase0035 借传不存在或其他单号与其他单据同错。
func selfAssertMissingCase0035(t *testing.T, v *intake0035, f *fixture) {
	t.Helper()
	f.call(t, selfRead0037Path, object{"caseId": strconv.FormatInt(v.d.CaseID+100000, 10)}, 404)
}

// selfSaveFlow0035 覆盖旧版本提示、首次暂存和同请求号重放与冲突。
func selfSaveFlow0035(t *testing.T, x *formal0037, v *intake0035, f *fixture) {
	t.Helper()
	selfSaveStale0035(t, x, v, f)
	request := rand.Text()
	values := x.person.details0037()
	saveBody := v.selfChangeBody0035(t, values, request)
	first := f.call(t, "my-entry/save", saveBody, 200)
	v.refresh0037(t)
	require.Equal(t, strconv.FormatInt(v.d.Version, 10), fmt.Sprint(first["version"]))
	v.selfSaveReplay0035(t, f, saveBody, first)
	v.selfSaveChanged0035(t, f, values, saveBody)
	selfSavePhone0035(t, v, f)
}

// selfSaveStale0035 旧页面版本先给明确版本冲突提示，不推进填写稿。
func selfSaveStale0035(t *testing.T, x *formal0037, v *intake0035, f *fixture) {
	t.Helper()
	stale := v.selfChangeBody0035(t, x.person.details0037(), "")
	stale["version"] = "999"
	conflict := f.call(t, "my-entry/save", stale, 409)
	require.Contains(t, fmt.Sprint(conflict["message"]), "资料版本已变化")
}

// selfSaveReplay0035 同请求号重试只回读数、不推进版本且只保留一条受理。
func (v *intake0035) selfSaveReplay0035(t *testing.T, f *fixture, saveBody, first object) {
	t.Helper()
	request := saveBody["requestId"].(string)
	before := v.d.Version
	retry := f.call(t, "my-entry/save", saveBody, 200)
	require.Equal(t, first["version"], retry["version"])
	require.Equal(t, before, v.db.Client.HcmPerDocket.GetX(v.ctx, v.d.ID).Version)
	require.Equal(t, 1, v.db.Client.HcmCommand.Query().Where(hcmcommand.TenantID(1),
		hcmcommand.ActionCode("PER_SELF_SAVE"), hcmcommand.RequestKey(request)).CountX(v.ctx))
}

// selfSaveChanged0035 同一请求号换内容必须冲突，不能伪装重放。
func (v *intake0035) selfSaveChanged0035(t *testing.T, f *fixture, values map[string]string, saveBody object) {
	t.Helper()
	diff := object{}
	for k, value := range saveBody {
		diff[k] = value
	}
	changed := map[string]string{}
	for k, value := range values {
		changed[k] = value
	}
	changed["phone"] = "+8613900000001"
	diff["values"] = changed
	f.call(t, "my-entry/save", diff, 409)
}

// selfSavePhone0035 本人改手机号后回读新值。
func selfSavePhone0035(t *testing.T, v *intake0035, f *fixture) {
	t.Helper()
	updateBody := v.selfChangeBody0035(t, map[string]string{"phone": "+8613900000002"}, rand.Text())
	f.call(t, "my-entry/save", updateBody, 200)
	view := v.selfRead0037(t, f)
	require.Equal(t, "+8613900000002", view["values"].(object)["phone"])
}

// selfUploadFlow0035 上传证件和银行卡原件，替换证件递增版号。
func selfUploadFlow0035(t *testing.T, x *formal0037, v *intake0035, f *fixture) {
	t.Helper()
	assertAtomicAttach0035(t, x)
	base := v.selfPhoto0037(t, f, "ID_BOTH")
	// 合件响应丢失后同请求重试只回读原归单结果，不再换版。
	before := v.db.Client.HcmPerDocket.GetX(v.ctx, v.d.ID).Version
	retry := f.call(t, "my-entry/photo", selfPhase0037(base, "ATTACH"), 200)
	require.NotEqual(t, "0", fmt.Sprint(retry["assetId"]))
	require.Equal(t, before, v.db.Client.HcmPerDocket.GetX(v.ctx, v.d.ID).Version)
	v.selfPhoto0037(t, f, "BANK_CARD")
	view := v.selfRead0037(t, f)
	require.Equal(t, "1", view["values"].(object)["identity.photo"])
	require.Equal(t, "1", view["values"].(object)["bank.photo"])
	v.selfPhoto0037(t, f, "ID_BOTH")
	var form data.FormContent
	require.NoError(t, json.Unmarshal(v.d.Form, &form))
	require.Equal(t, int64(2), form.Originals.Files[0].Edition)
}

// selfDeclareFlow0035 缺少声明拒交，声明与切步同事务且重放不重复留证。
func selfDeclareFlow0035(t *testing.T, v *intake0035, f *fixture) {
	t.Helper()
	noTruth := v.selfChangeBody0035(t, nil, rand.Text())
	f.call(t, "my-entry/declare", noTruth, 400)
	declare := v.selfChangeBody0035(t, nil, rand.Text())
	declare["truth"] = true
	declared := f.call(t, "my-entry/declare", declare, 200)
	v.refresh0037(t)
	require.Equal(t, "VERIFY", declared["stage"])
	require.Equal(t, strconv.FormatInt(v.d.Version, 10), fmt.Sprint(declared["version"]))
	replayed := f.call(t, "my-entry/declare", declare, 200)
	require.Equal(t, declared["version"], replayed["version"])
	require.Equal(t, 1, v.selfEvidenceCount(t, "ENTRY_TRUTH"))
	selfDeclaredView0035(t, v, f)
}

// selfDeclaredView0035 声明后进入等待核验，旧页面不能再改资料。
func selfDeclaredView0035(t *testing.T, v *intake0035, f *fixture) {
	t.Helper()
	view := v.selfRead0037(t, f)
	require.Equal(t, "VERIFY", view["stage"])
	require.Equal(t, "等待 HR 核验", view["message"])
	require.Empty(t, view["actions"])
	old := v.selfChangeBody0035(t, map[string]string{"name": "合成姓名乙"}, rand.Text())
	old["version"] = strconv.FormatInt(v.d.Version-1, 10)
	f.call(t, "my-entry/save", old, 409)
}

// selfCancelledView0035 取消后只留状态提示，不返回资料、安排或动作。
func selfCancelledView0035(t *testing.T, v *intake0035, f *fixture) {
	t.Helper()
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
	f := x.activateProxy0036(t, v)
	view := v.selfRead0037(t, f)
	selfProxyView0035(t, x, view)
	selfProxyConfirm0035(t, v, f, view)
	prior := selfProxyEdit0035(t, x, v, f)
	selfProxyDispute0035(t, v, f)
	require.Equal(t, "CHECK", f.call(t, "my-entry/answer", prior, 200)["state"])
}

// selfProxyView0035 本人经入口看到代录内容和本人动作。
func selfProxyView0035(t *testing.T, x *formal0037, view object) {
	t.Helper()
	require.Equal(t, "VERIFY", view["stage"])
	values := view["values"].(object)
	require.Equal(t, x.person.Name, values["name"])
	require.Equal(t, x.person.Identity, values["identity.number"])
	require.Equal(t, x.person.Card, values["bank.number"])
	require.Equal(t, "6300.00", view["offer"].(object)["amount"])
	require.ElementsMatch(t, []any{"CONFIRM", "DISPUTE"}, view["actions"])
}

// selfProxyConfirm0035 确认与重试只追加一份证据。
func selfProxyConfirm0035(t *testing.T, v *intake0035, f *fixture, view object) {
	t.Helper()
	confirm, confirmed := confirmMyEntry(t, f, view)
	require.Equal(t, confirmed["version"], v.selfRead0037(t, f)["version"])
	require.Equal(t, "本人已确认", v.selfProxyStatus0035(t).Label())
	retry := f.call(t, "my-entry/answer", confirm, 200)
	require.Equal(t, confirmed["version"], retry["version"])
	require.Equal(t, "", retry["state"])
	require.Equal(t, 2, v.selfProxyEvents0035(t))
}

// selfProxyEdit0035 经办再改银行名称后旧确认作废，本人重读新值并重新确认。
func selfProxyEdit0035(t *testing.T, x *formal0037, v *intake0035, f *fixture) object {
	t.Helper()
	// 用正式代录入口修改整卡。
	x.person.Bank = "示例银行新城支行"
	v.finalSave0036(t, x, map[string]string{"bank.name": x.person.Bank, "bank.number": x.person.Card}, true)
	require.Equal(t, "本人未确认", v.selfProxyStatus0035(t).Label())
	view := v.selfRead0037(t, f)
	require.Equal(t, x.person.Bank, view["values"].(object)["bank.name"])
	reconfirm := v.selfAnswerBody0035(t, selfAnswer0035{Action: "CONFIRM", Request: rand.Text()})
	f.call(t, "my-entry/answer", reconfirm, 200)
	require.Equal(t, "本人已确认", v.selfProxyStatus0035(t).Label())
	return reconfirm
}

// selfProxyDispute0035 点有误须写明原因并选择项目，原因只以密文引用落账。
func selfProxyDispute0035(t *testing.T, v *intake0035, f *fixture) {
	t.Helper()
	dispute := v.selfAnswerBody0035(t, selfAnswer0035{Action: "DISPUTE", Fields: []string{"phone"}, Reason: "手机号填写有误", Request: rand.Text()})
	disputed := f.call(t, "my-entry/answer", dispute, 200)
	require.Equal(t, "CHECK", disputed["state"])
	require.Equal(t, "本人说有误", v.selfProxyStatus0035(t).Label())
	replayed := f.call(t, "my-entry/answer", dispute, 200)
	require.Equal(t, "CHECK", replayed["state"])
	require.Equal(t, 1, v.selfProxyEvents0035(t)-4)
	selfProxyReason0035(t, v)
	selfProxyBlocked0035(t, v, f)
}

// selfProxyReason0035 最后一份代录证据引用说明密文，不保存原文。
func selfProxyReason0035(t *testing.T, v *intake0035) {
	t.Helper()
	last := v.db.Client.HcmPerEvidence.Query().Where(hcmperevidence.RevisionID(v.d.RevisionID),
		hcmperevidence.EventKey("ENTRY_PROXY")).Order(ent.Desc(hcmperevidence.FieldEdition)).FirstX(v.ctx)
	require.NotNil(t, last.ReasonRef)
	require.Positive(t, v.db.Client.HcmPerSecret.Query().Where(hcmpersecret.ID(*last.ReasonRef),
		hcmpersecret.Item("REASON"), hcmpersecret.CaseID(v.d.CaseID)).CountX(v.ctx))
}

// selfProxyBlocked0035 异议未解决时不能确认，缺原因或空字段直接拒绝。
func selfProxyBlocked0035(t *testing.T, v *intake0035, f *fixture) {
	t.Helper()
	confirm := v.selfAnswerBody0035(t, selfAnswer0035{Action: "CONFIRM", Request: rand.Text()})
	f.call(t, "my-entry/answer", confirm, 409)
	blocked := v.selfRead0037(t, f)
	require.Equal(t, "等待 HR 核实", blocked["message"])
	require.Empty(t, blocked["actions"])
	badReason := v.selfAnswerBody0035(t, selfAnswer0035{Action: "DISPUTE", Fields: []string{"phone"}, Request: rand.Text()})
	f.call(t, "my-entry/answer", badReason, 400)
	badFields := v.selfAnswerBody0035(t, selfAnswer0035{Action: "DISPUTE", Reason: "缺少项目", Request: rand.Text()})
	f.call(t, "my-entry/answer", badFields, 400)
}

// sharedSwap0035 模拟另一家公司在用资料换版（0026 正式入口尚未合入）。
type sharedSwap0035 struct {
	x     *formal0037
	v     *intake0035
	field string
	value string
}

// swapShared0035 经生产资料采用接口写入共用现值并切换档案版本。
func (w sharedSwap0035) swap(t *testing.T) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), w.x.db.Client
	row := db.HcmPerDocket.GetX(ctx, w.v.d.ID)
	require.NotNil(t, row.PersonID)
	cmd := w.v.command(t, "PER_TEST_PROFILE_CHANGE")
	ensure(t, roles.AttemptTransaction(t.Context(), db, func(tx *ent.Tx) error {
		return w.adopt(ctx, tx, row, cmd.ID)
	}).Err)
}

// adopt 在同一事务锁在职用途、密封新值并采用新档案版。
func (w sharedSwap0035) adopt(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDocket, cmd int64) error {
	p := tx.Client().HcmPerPerson.GetX(ctx, *row.PersonID)
	at := time.Now().UTC()
	// 真实在职用途与当前档案行一起锁定。
	uses, err := data.LockProfileWorks(ctx, tx, data.ProfileWorkQuery{Tenant: p.TenantID, Person: p.ID, At: at})
	if err != nil || len(uses) == 0 {
		if err == nil {
			err = errors.New("模拟换版缺少在职用途")
		}
		return err
	}
	// 当前档案版本必须与采用请求精确匹配。
	prof, err := tx.HcmPerProfile.Query().Where(hcmperprofile.TenantID(p.TenantID), hcmperprofile.PersonID(p.ID),
		hcmperprofile.FieldCode(w.field), hcmperprofile.ActiveUntilIsNil()).Order(ent.Desc(hcmperprofile.FieldEdition)).Only(ctx)
	if err != nil {
		return err
	}
	return w.adoptSecret(ctx, tx, data.ProfileAdoption{Keys: w.x.store.Keys, Tenant: p.TenantID, Person: p.ID,
		Field: w.field, Previous: prof.ID, Expected: prof.Version, Revision: &row.RevisionID, Command: cmd, At: at, Uses: uses},
		data.SecretUse{Tenant: p.TenantID, Book: row.BookID, Command: cmd, Person: p.ID, Company: row.CompanyKey,
			Subject: p.PersonKey, Scope: "profile/change"})
}

// adoptSecret 密封本次共用现值并完成档案采用。
func (w sharedSwap0035) adoptSecret(ctx context.Context, tx *ent.Tx, a data.ProfileAdoption, use data.SecretUse) error {
	item := "NAME"
	if w.field == "PHONE" {
		item = "PHONE"
	}
	ref, err := w.x.store.Write(ctx, tx, data.SecretWrite{Use: use, Item: item, Plain: []byte(w.value)})
	if err != nil {
		return err
	}
	a.Secret = ref.ID
	_, err = data.AdoptProfile(ctx, tx, a)
	return err
}

// TestPER0035SelfEntryProfileHTTP 未送审共用资料换版只作废相关项，在审时必须先撤回或退回。
func TestPER0035SelfEntryProfileHTTP(t *testing.T) {
	x := startFormal0037(t)
	first := x.employ0037(t, formalApplicant0037{})
	x.prepareApplicant0037(t, formalApplicant0037{Company: "co2", Existing: first.PersonID})
	d := x.register0037(t)
	v, f := x.selfOpen0035(t, d)
	selfProfileOpen0035(t, v, f)
	selfProfileUnsent0035(t, x, v, f)
	selfProfileSubmit0035(t, v, f)
	selfProfileFrozen0035(t, x, v, f)
}

// selfProfileOpen0035 已有在职档案时首次读取只允许补本单照片。
func selfProfileOpen0035(t *testing.T, v *intake0035, f *fixture) {
	t.Helper()
	initial := v.selfRead0037(t, f)
	require.Equal(t, "FILL", initial["stage"])
	require.NotContains(t, fmt.Sprint(initial["allowed"]), "name")
	// 第一次打开只是沿用，要逐项核对，但没有退回，也没有变化。
	require.Empty(t, initial["reasons"])
	require.Len(t, initial["confirm"].(object), 6)
	v.selfPhoto0037(t, f, "ID_BOTH")
	v.selfPhoto0037(t, f, "BANK_CARD")
	view := v.selfRead0037(t, f)
	require.Equal(t, "FILL", view["stage"])
	require.NotContains(t, fmt.Sprint(view["allowed"]), "name")
	v.selfDeclare0037(t, f, view)
}

// selfProfileUnsent0035 未送审共用姓名换版只点名新姓名，其他值继续沿用。
func selfProfileUnsent0035(t *testing.T, x *formal0037, v *intake0035, f *fixture) {
	t.Helper()
	sharedSwap0035{x: x, v: v, field: "NAME", value: "合成新名"}.swap(t)
	view := v.selfRead0037(t, f)
	require.Equal(t, "SUPPLEMENT", view["stage"])
	require.Contains(t, fmt.Sprint(view["reasons"]), "在用资料已变化")
	require.Len(t, view["reasons"].(object), 1)
	require.Equal(t, "合成新名", view["values"].(object)["name"])
	require.Equal(t, "+8613900000000", view["values"].(object)["phone"])
	selfProfileReconfirm0035(t, v, f, view)
}

// selfProfileReconfirm0035 重认只读新姓名版本后可继续补交。
func selfProfileReconfirm0035(t *testing.T, v *intake0035, f *fixture, view object) {
	t.Helper()
	confirm := view["confirm"].(object)
	require.Len(t, confirm, 1)
	body := v.selfChangeBody0035(t, nil, rand.Text())
	body["truth"] = true
	body["confirm"] = object{"name": fmt.Sprint(confirm["name"])}
	f.call(t, "my-entry/declare", body, 200)
	v.refresh0037(t)
	v.readDraft0037(t)
}

// selfProfileSubmit0035 十项核验后送审进入审批在审。
func selfProfileSubmit0035(t *testing.T, v *intake0035, f *fixture) {
	t.Helper()
	v.verifyAllEntries37(t)
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	require.Equal(t, "PENDING", sent["state"])
	v.refresh0037(t)
}

// selfProfileFrozen0035 在审期间换版只能撤回或退回，本人保存不改原单。
func selfProfileFrozen0035(t *testing.T, x *formal0037, v *intake0035, f *fixture) {
	t.Helper()
	before := v.db.Client.HcmPerDocket.GetX(v.ctx, v.d.ID)
	sharedSwap0035{x: x, v: v, field: "PHONE", value: "+8613900000008"}.swap(t)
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
	selfOtherProbe0035(t, v, f, other)
}

// selfOtherProbe0035 用本人令牌读取、保存、上传、回应和声明他单均返回不可见且原单不变。
func selfOtherProbe0035(t *testing.T, v *intake0035, f *fixture, other *ent.HcmPerDocket) {
	t.Helper()
	before := v.db.Client.HcmPerDocket.GetX(v.ctx, other.ID)
	caseID := strconv.FormatInt(other.CaseID, 10)
	f.call(t, selfRead0037Path, object{"caseId": caseID}, 404)
	selfOtherSave0035(t, v, f, other)
	selfOtherUpload0035(t, v, f, other)
	selfOtherAnswer0035(t, v, f, other)
	selfOtherDeclare0035(t, v, f, other)
	after := v.db.Client.HcmPerDocket.GetX(v.ctx, other.ID)
	require.Equal(t, before.Version, after.Version)
	require.Equal(t, before.Form, after.Form)
}

// selfOtherDeclare0035 借他单编号声明送审同样不可见，不能替他人作出本人声明。
func selfOtherDeclare0035(t *testing.T, v *intake0035, f *fixture, other *ent.HcmPerDocket) {
	t.Helper()
	declare := v.selfChangeBody0035(t, nil, rand.Text())
	declare["truth"] = true
	selfLocateCase0035(declare, other)
	f.call(t, "my-entry/declare", declare, 404)
}

// selfOtherSave0035 借他单编号暂存同样不可见。
func selfOtherSave0035(t *testing.T, v *intake0035, f *fixture, other *ent.HcmPerDocket) {
	t.Helper()
	change := v.selfChangeBody0035(t, map[string]string{"name": "合成他名"}, rand.Text())
	selfLocateCase0035(change, other)
	f.call(t, "my-entry/save", change, 404)
}

// selfLocateCase0035 把请求定位替换成指定他单当前版本。
func selfLocateCase0035(body object, other *ent.HcmPerDocket) {
	body["caseId"], body["revision"] = strconv.FormatInt(other.CaseID, 10), strconv.FormatInt(other.RevisionID, 10)
	body["version"], body["epoch"] = strconv.FormatInt(other.Version, 10), strconv.FormatInt(other.FillEpoch, 10)
}

// selfOtherUpload0035 借他单编号上传同样不可见。
func selfOtherUpload0035(t *testing.T, v *intake0035, f *fixture, other *ent.HcmPerDocket) {
	t.Helper()
	upload := object{"requestId": rand.Text(), "phase": "BEGIN", "category": "ID_BOTH", "sequence": 1,
		"edition": "1", "extension": "png", "size": "16", "digest": strings.Repeat("a", 64)}
	selfLocateCase0035(upload, other)
	f.call(t, "my-entry/photo", upload, 404)
}

// selfOtherAnswer0035 借他单编号确认同样不可见。
func selfOtherAnswer0035(t *testing.T, v *intake0035, f *fixture, other *ent.HcmPerDocket) {
	t.Helper()
	answer := v.selfAnswerBody0035(t, selfAnswer0035{Action: "CONFIRM", Request: rand.Text()})
	selfLocateCase0035(answer, other)
	f.call(t, "my-entry/answer", answer, 404)
}

// TestPER0035SelfEntryModeHTTP 本人入口只在已装配数据库的选账模式注册，不进免登录名单。
func TestPER0035SelfEntryModeHTTP(t *testing.T) {
	// 目录与未选账整合模式不注册本人入口。
	for _, build := range []func(*testing.T) *fixture{directoryFixture, workspaceFixture} {
		f := build(t)
		require.False(t, selfModeRegistered0035(t, f, "/admin/v1/my-entry/read"))
		require.False(t, selfModeRegistered0035(t, f, "/admin/v1/my-entry/photo"))
	}
	// 选账模式真实注册并校验专用会话，空令牌和伪造令牌均为会话失效。
	f := bookFixture(t)
	require.True(t, selfModeRegistered0035(t, f, "/admin/v1/my-entry/read"))
	selfModeSession0035(t, f)
}

// selfModeRegistered0035 枚举实际注册路由确认本人入口是否装配。
func selfModeRegistered0035(t *testing.T, f *fixture, path string) bool {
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

// selfModeSession0035 选账入口必须按专用会话拒绝空令牌与伪造令牌。
func selfModeSession0035(t *testing.T, f *fixture) {
	t.Helper()
	// 会话校验在正式材料入口仍须先于资料读取。
	f.http = server.NewPersonnelHTTP(f.platform, f.db.Client, keysFormal0037(t, "ID", "REASON"))
	f.call(t, selfRead0037Path, object{"caseId": "1"}, 401)
	f.token = "forged"
	f.call(t, selfRead0037Path, object{"caseId": "1"}, 401)
}

// TestPER0035DeclareChanges 最后一次改值可以和声明一起送交，旧回执不重复签署。
func TestPER0035DeclareChanges(t *testing.T) {
	t.Helper()
	x := startFormal0037(t)
	x.prepareApplicant0037(t, formalApplicant0037{})
	v, f := x.selfOpen0035(t, x.register0037(t))
	v.selfSave0037(t, f, x.person.details0037())
	v.selfPhoto0037(t, f, "ID_BOTH")
	v.selfPhoto0037(t, f, "BANK_CARD")
	// 仅替换一项，签署证据必须取自最终表单。
	phone := "+8613900000058"
	body := v.selfBody0037(t, map[string]string{"phone": phone})
	body["truth"] = true
	reply := f.call(t, "my-entry/declare", body, 200)
	require.Equal(t, "VERIFY", reply["stage"])
	require.Equal(t, phone, v.selfRead0037(t, f)["values"].(object)["phone"])
	require.Equal(t, reply, f.call(t, "my-entry/declare", body, 200))
	require.Equal(t, 1, v.selfEvidenceCount(t, "ENTRY_TRUTH"))
	v.refresh0037(t)
	proof := v.db.Client.HcmPerEvidence.Query().Where(hcmperevidence.RevisionID(v.d.RevisionID), hcmperevidence.EventKey("ENTRY_TRUTH")).OnlyX(v.ctx)
	require.Equal(t, v.d.BasisDigest, proof.Digest)
}

// assertAtomicAttach0035 模拟归单已提交后客户端中断，禁止依靠第二个事务回填回执。
func assertAtomicAttach0035(t *testing.T, x *formal0037) {
	t.Helper()
	x.db.Client.HcmCommand.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, mu ent.Mutation) (ent.Value, error) {
			m := mu.(*ent.HcmCommandMutation)
			ref, _ := m.ResultRef()
			if id, ok := m.ID(); ok && strings.HasPrefix(ref, "asset:") {
				// 独立连接不得先观察到已归单却没有回执的尝试。
				row, err := x.db.Client.HcmPerUpload.Get(x.ctx, id)
				if err != nil {
					return nil, err
				}
				if row.State == "ATTACHED" {
					return nil, context.Canceled
				}
			}
			return next.Mutate(ctx, mu)
		})
	})
}

// TestPER0035SharedDisputeHTTP 换版后本人可报有误，未处理不得通过重认送交。
func TestPER0035SharedDisputeHTTP(t *testing.T) {
	x := startFormal0037(t)
	first := x.employ0037(t, formalApplicant0037{})
	x.prepareApplicant0037(t, formalApplicant0037{Company: "co2", Existing: first.PersonID})
	v, f := x.selfOpen0035(t, x.register0037(t))
	selfProfileOpen0035(t, v, f)
	sharedSwap0035{x: x, v: v, field: "NAME", value: "合成新名"}.swap(t)
	view := v.selfRead0037(t, f)
	require.Contains(t, view["actions"], "DISPUTE")
	q := v.selfAnswerBody0035(t, selfAnswer0035{Action: "DISPUTE", Fields: []string{"name"}, Reason: "共用姓名有误"})
	require.Equal(t, "CHECK", f.call(t, "my-entry/answer", q, 200)["state"])
	require.Equal(t, "CHECK", f.call(t, "my-entry/answer", q, 200)["state"])
	selfSharedBlocked0035(t, v, f, view)
	v.resolveShared0036(t, f)
	v.correctShared0036(t, x, f)
}

// selfSharedBlocked0035 不能直接确认或以新请求提交先前的确认版本。
func selfSharedBlocked0035(t *testing.T, v *intake0035, f *fixture, view object) {
	t.Helper()
	blocked := v.selfRead0037(t, f)
	require.Equal(t, "等待 HR 核实", blocked["message"])
	require.Empty(t, blocked["confirm"])
	f.call(t, "my-entry/answer", v.selfAnswerBody0035(t, selfAnswer0035{Action: "CONFIRM"}), 409)
	body := v.selfChangeBody0035(t, nil, rand.Text())
	body["truth"], body["confirm"] = true, view["confirm"]
	f.call(t, "my-entry/declare", body, 409)
	last := v.db.Client.HcmPerEvidence.Query().Where(hcmperevidence.RevisionID(v.d.RevisionID), hcmperevidence.EventKey("ENTRY_SHARED")).OnlyX(v.ctx)
	require.NotNil(t, last.ReasonRef)
	require.NotContains(t, string(last.Basis), "共用姓名有误")
}

// resolveShared0036 本人有误期间不能切代录，核实人须留痕，核实无误后仍由本人重认。
func (v *intake0035) resolveShared0036(t *testing.T, f *fixture) {
	t.Helper()
	v.refresh0037(t)
	target := v.finalTarget0036()
	sw := object{"target": target, "proxy": true, "reason": object{"kind": "NO_LOGIN"}, "requestId": rand.Text()}
	v.reader.call(t, verifyPath+"proxy/switch", sw, 409)
	req := object{"target": target, "reason": "核对现行姓名资料与原件一致", "requestId": rand.Text()}
	v.checker.call(t, verifyPath+"dispute/resolve", req, 403)
	got := v.reader.call(t, verifyPath+"dispute/resolve", req, 200)
	require.Equal(t, got, v.reader.call(t, verifyPath+"dispute/resolve", req, 200))
	require.Equal(t, 2, v.countShared0036(t))
	// 不能借经办核实直接跳过本人重认。
	view := v.selfRead0037(t, f)
	require.Equal(t, "SUPPLEMENT", view["stage"])
	selfProfileReconfirm0035(t, v, f, view)
	require.Equal(t, "VERIFY", v.d.Stage)
}

// countShared0036 仅本修订两份证据，说明分开密封，不进入依据。
func (v *intake0035) countShared0036(t *testing.T) int {
	t.Helper()
	rows := v.db.Client.HcmPerEvidence.Query().Where(hcmperevidence.RevisionID(v.d.RevisionID), hcmperevidence.EventKey("ENTRY_SHARED")).AllX(v.ctx)
	for _, row := range rows {
		require.NotNil(t, row.ReasonRef)
		require.NotContains(t, string(row.Basis), "核对现行姓名资料与原件一致")
	}
	return len(rows)
}

// correctShared0036 确有错误等共用值逐项换版，不能借原核实结果自动认同新版本。
func (v *intake0035) correctShared0036(t *testing.T, x *formal0037, f *fixture) {
	t.Helper()
	sharedSwap0035{x: x, v: v, field: "NAME", value: "合成姓名改版"}.swap(t)
	view := v.selfRead0037(t, f)
	q := v.selfAnswerBody0035(t, selfAnswer0035{Action: "DISPUTE", Fields: []string{"name"}, Reason: "新姓名仍有误"})
	require.Equal(t, "CHECK", f.call(t, "my-entry/answer", q, 200)["state"])
	sharedSwap0035{x: x, v: v, field: "NAME", value: "合成姓名更正"}.swap(t)
	corrected := v.selfRead0037(t, f)
	require.NotEqual(t, view["confirm"], corrected["confirm"])
	require.Equal(t, "SUPPLEMENT", corrected["stage"])
	selfProfileReconfirm0035(t, v, f, corrected)
	require.Equal(t, "VERIFY", v.d.Stage)
}
