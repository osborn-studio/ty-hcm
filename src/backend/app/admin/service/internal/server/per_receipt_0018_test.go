// 已受理旧单在停用后按原请求号回查，不重新创建任何原单或处理人。
package server_test

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"testing"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/pkg/entgo/viewer"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// legacyLookup18 只读入口不复用直接办理路由。
const legacyLookup18 = "enterprise-personnel-legacy/receipt"

// TestPER0018TermLookup 已受理异动重启回查，新旧命令域均可追溯。
func TestPER0018TermLookup(t *testing.T) {
	t.Setenv(legacySwitch18, "")
	a := termsSetup(t)
	a.allowPeriod(t, "", "")
	q := a.termSource(t, "STATUS", "REGULAR", 0)
	row := a.reader.call(t, termPath+"create", q, 200)
	old := historicTerm18(t, a, q, "PER_TERM_CREATE")
	cutover18(t, a.approvalEnv)
	before := legacyCounts18(t, a.fixture)
	// 原写接口即使请求号相同也不能重启，改走专用回执。
	if a.reader.call(t, termPath+"create", q, 409)["reason"] != "PER_LEGACY_DISABLED" {
		t.Fatal("旧入口重试未停用")
	}
	a.assertTerm18(t, q, row)
	a.assertTerm18(t, old, row)
	if !slices.Equal(before, legacyCounts18(t, a.fixture)) {
		t.Fatal("结果查询写入了业务记录")
	}
}

// historicTerm18 按历史受理协议在升级前夹具内追加同一来源的旧域凭据。
func historicTerm18(t *testing.T, a *termEnv, q object, domain string) object {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	saved := db.HcmCommand.Query().Where(c.RequestKey(q["requestId"].(string)), c.ActionCode(domain)).OnlyX(ctx)
	event := db.HcmEvent.Query().Where(e.CommandID(saved.ID), e.EventCode(saved.ActionCode)).OnlyX(ctx)
	old := maps.Clone(q)
	old["requestId"] = rand.Text()
	digest := historicDigest18(t, old, domain)
	cmd := db.HcmCommand.Create().SetTenantID(saved.TenantID).SetBookID(*saved.BookID).SetActorKey(saved.ActorKey).SetActionCode("WF_" + domain).
		SetObjectKey(saved.ObjectKey).SetRequestKey(old["requestId"].(string)).SetRequestDigest(digest).SetTraceID(rand.Text()).SetOutcome(saved.Outcome).SetResultRef(saved.ResultRef).SaveX(ctx)
	db.HcmEvent.Create().SetTenantID(cmd.TenantID).SetBookID(*cmd.BookID).SetCommandID(cmd.ID).SetActorKey(cmd.ActorKey).SetObjectKey(event.ObjectKey).
		SetEventCode(cmd.ActionCode).SetDetails(event.Details).SetTraceID(cmd.TraceID).SetOutcome(cmd.Outcome).SetNillableNewVersion(event.NewVersion).ExecX(ctx)
	return old
}

// historicDigest18 复现原协议的消息语义和旧域的同号比较。
func historicDigest18(t *testing.T, old object, domain string) string {
	t.Helper()
	raw, err := json.Marshal(old)
	ensure(t, err)
	var req proto.Message = &api.PersonnelTermRequest{}
	if domain == "PER_TRANSFER_TAKE" {
		req = &api.PersonnelTransferRequest{}
	}
	ensure(t, protojson.Unmarshal(raw, req))
	body, err := json.Marshal([]any{req})
	ensure(t, err)
	return fmt.Sprintf("%x", sha256.Sum256(body))
}

// assertTerm18 错主体、错轴、异义和无原受理均不开放。
func (a *termEnv) assertTerm18(t *testing.T, q, row object) {
	t.Helper()
	lookup := object{"operation": "CreatePersonnelTerm", "term": q}
	a.checker.call(t, legacyLookup18, lookup, 403)
	out := a.reader.call(t, legacyLookup18, lookup, 200)
	if out["requestId"] != q["requestId"] || out["caseId"] != row["caseId"] || out["revisionId"] != row["revisionId"] || out["state"] != "DRAFT" || out["commandId"] == "" {
		t.Fatal("异动原号、结果或修订错误")
	}
	other := maps.Clone(q)
	// 保留原请求号，仅替换来源，核实同号异义不会命中。
	lookup["term"] = other
	other["sourceKey"] = "another-source"
	a.reader.call(t, legacyLookup18, lookup, 409)
	other["requestId"] = rand.Text()
	a.reader.call(t, legacyLookup18, lookup, 404)
	lookup["operation"] = "CreatePersonnelResolution"
	a.reader.call(t, legacyLookup18, lookup, 400)
}

// TestPER0018TransferLookup 承接后原单号、第二次修订和原经办人隔离都必须保留。
func TestPER0018TransferLookup(t *testing.T) {
	a := transferSetup(t, true)
	a.allowPeriod(t, "", "")
	a.transferGrant(t, a.account, "transfer", "a")
	q := a.source(t, "co1", a.day)
	draft := a.checker.call(t, transferPath+"create", q, 200)
	q["requestId"], q["draftCaseId"] = rand.Text(), draft["caseId"]
	saved := a.reader.call(t, transferPath+"create", q, 200)
	old := historicTerm18(t, a.termEnv, q, "PER_TRANSFER_TAKE")
	// 先保存承接前的真实受理，再重启验证原提交与后继修订隔离。
	cutover18(t, a.approvalEnv)
	lookup := object{"operation": "CreatePersonnelTransfer", "transfer": q}
	a.checker.call(t, legacyLookup18, lookup, 403)
	a.reader.call(t, transferPath+"create", q, 409)
	out := a.reader.call(t, legacyLookup18, lookup, 200)
	if out["caseId"] != draft["caseId"] || out["revisionNo"] != "2" || out["revisionId"] != saved["revisionId"] {
		t.Fatal("承接没有回到原修订")
	}
	a.historicTake18(t, old, saved)
}

// historicTake18 即使是旧域受理，撤销接收店范围后也不能再回查。
func (a *transferEnv) historicTake18(t *testing.T, q, saved object) {
	t.Helper()
	lookup := object{"operation": "CreatePersonnelTransfer", "transfer": q}
	out := a.reader.call(t, legacyLookup18, lookup, 200)
	if out["revisionId"] != saved["revisionId"] || out["revisionNo"] != "2" {
		t.Fatal("未匹配旧域原承接")
	}
	revoke := directRequest(t, a.fixture, a.userID, "REVOKE")
	revoke["recordId"], revoke["recordVersion"] = a.grant["id"], a.grant["version"]
	directCommit(t, a.fixture, revoke)
	a.reader.call(t, legacyLookup18, lookup, 403)
}

// TestPER0018DraftRuleLookup 不把有权查回执等同于查看草稿明细或重新发布。
func TestPER0018DraftRuleLookup(t *testing.T) {
	a := legacyFixture18(t)
	create := draftCreate()
	draft := a.reader.call(t, draftPath+"create", create, 200)
	rule := approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"})
	published := a.call(t, approvalPath+"publish", rule, 200)
	cutover18(t, a)
	before := legacyCounts18(t, a.fixture)
	lookup := object{"operation": "CreatePersonnelDraft", "draft": create}
	// 原回执只能证明受理结果，无权据此读取草稿正文。
	out := a.reader.call(t, legacyLookup18, lookup, 200)
	if out["revisionId"] != draft["revisionId"] || out["data"] != nil {
		t.Fatal("草稿回查越界")
	}
	a.checker.call(t, legacyLookup18, lookup, 403)
	assertRule18(t, a, rule, published)
	if !slices.Equal(before, legacyCounts18(t, a.fixture)) {
		t.Fatal("回查重复发布或创建")
	}
}

// TestPER0018EventKey 历史审计引用不属于受理结果时禁止仅凭命令返回。
func TestPER0018EventKey(t *testing.T) {
	a := termsSetup(t)
	a.allowPeriod(t, "", "")
	q := a.termSource(t, "STATUS", "REGULAR", 0)
	a.reader.call(t, termPath+"create", q, 200)
	req := maps.Clone(q)
	req["requestId"] = rand.Text()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	orig := db.HcmCommand.Query().Where(c.RequestKey(q["requestId"].(string)), c.ActionCode("PER_TERM_CREATE")).OnlyX(ctx)
	cmd := db.HcmCommand.Create().SetTenantID(orig.TenantID).SetBookID(*orig.BookID).SetActorKey(orig.ActorKey).SetActionCode("WF_PER_TERM_CREATE").
		SetObjectKey(orig.ObjectKey).SetRequestKey(req["requestId"].(string)).SetRequestDigest(historicDigest18(t, req, "PER_TERM_CREATE")).SetTraceID(rand.Text()).SetOutcome(orig.Outcome).SetResultRef(orig.ResultRef).SaveX(ctx)
	db.HcmEvent.Create().SetTenantID(cmd.TenantID).SetBookID(*cmd.BookID).SetCommandID(cmd.ID).SetActorKey(cmd.ActorKey).SetObjectKey("case:9007199254740997").
		SetEventCode(cmd.ActionCode).SetDetails([]byte("{}")).SetTraceID(cmd.TraceID).SetOutcome(cmd.Outcome).ExecX(ctx)
	cutover18(t, a.approvalEnv)
	a.reader.call(t, legacyLookup18, object{"operation": "CreatePersonnelTerm", "term": req}, 409)
}

// assertRule18 发布者可以回读原版本，业务经办没有发布回查资格。
func assertRule18(t *testing.T, a *approvalEnv, rule, published object) {
	t.Helper()
	lookup := object{"operation": "PublishPersonnelRule", "rule": rule}
	if a.call(t, legacyLookup18, lookup, 200)["ruleId"] != published["id"] {
		t.Fatal("未读回发布版本")
	}
	a.reader.call(t, legacyLookup18, lookup, 403)
}
