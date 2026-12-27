// 验证服务端配置命令从真实会话、选账、个人直授到同事务受理和撤权回查。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// policyCatalog11 分别登记准备和核对。沿用已核准的真实组织目录及独立动作授权。
func policyCatalog11(items []object) []object {
	items[0]["objects"].([]object)[0]["key"] = "4001"
	return policyActions11(approvalItems(items))
}

// policyActions11 在各表单自己的经办和审批范围上附加独立配置资格。
func policyActions11(items []object) []object {
	for _, act := range []string{per.ConfigLoad, per.ConfigConfirm} {
		p := object{"states": []string{"STATELESS"}, "fields": object{"config": []string{"write"}}}
		if act == per.ConfigConfirm {
			p = object{"states": []string{"REQUESTED"}, "flow": "confirm", "node": "config", "fields": object{"config": []string{"read"}}}
		}
		items = append(items, object{"id": "per." + act, "name": "配置" + act, "resource": "personnel", "action": act, "profile": p, "objects": items[0]["objects"]})
	}
	return items
}

// configActor11 使用合成账号独立登录，调用被测内部服务端命令，不增加对外路由。
func configActor11(t *testing.T, f *fixture) directory.SelfAccess {
	t.Helper()
	auth := identity.New(f.db.Client, f.key)
	auth.EnableBookSelection()
	token, err := auth.Login(t.Context(), f.login["username"].(string), f.login["password"].(string))
	ensure(t, err)
	a, err := auth.Resolve(t.Context(), token.Access)
	ensure(t, err)
	if a.Admin || a.BookID == 0 {
		t.Fatal("未取得独立业务账套身份")
	}
	return directory.SelfAccess{User: a, Store: roles.New(f.db.Client)}
}

// configDraft11 用真实门店和账套日期构造规则，未出现人员资料。
func configDraft11(t *testing.T, a *approvalEnv) directory.PolicyCommand {
	t.Helper()
	body, err := json.Marshal(object{"schemaVersion": 1, "subtype": "ENTRY", "companyKey": "co1", "bookScope": []int64{a.book.ID}, "orgScope": []int64{4001},
		"zone": a.book.TimeZone, "business": "PER", "basis": "B", "columns": []string{"name"}, "checkVersion": 1, "signature": strings.Repeat("a", 64)})
	ensure(t, err)
	return directory.PolicyCommand{Request: rand.Text(), Draft: &perstore.PolicyDraft{Kind: "TEMPLATE", Key: "import-11", Revision: 1, From: "2028-01-01", Proof: "proof", Spec: body}}
}

// TestPER0011AuthenticatedPolicy 真实分工下各自重试都只读原回执，撤权后不可再读回。
func TestPER0011AuthenticatedPolicy(t *testing.T) {
	f := personnelFixture(t, policyCatalog11)
	a := approvalChecker(t, entryAt(t, f, "4001", per.ConfigLoad))
	grant := perDirect(t, f, a.account, per.ConfigConfirm)
	onboardFixture(t, a)
	maker, checker := configActor11(t, a.reader), configActor11(t, a.checker)
	draft := configDraft11(t, a)
	configDenied11(t, checker, draft)
	receipt := configTwice11(t, maker, draft)
	review11(t, a, receipt, grant)
}

// configTwice11 原请求相同只能产生一份受理。
func configTwice11(t *testing.T, s directory.SelfAccess, q directory.PolicyCommand) int64 {
	t.Helper()
	first, err := s.ConfigurePolicy(t.Context(), q)
	ensure(t, err)
	replay, err := s.ConfigurePolicy(t.Context(), q)
	ensure(t, err)
	if first.ID <= 0 || first.ID != replay.ID {
		t.Fatal("重试更换受理原号")
	}
	return first.ID
}

// review11 原确认和回读都要按独立核对权限再判。撤销后同请求也拒绝。
func review11(t *testing.T, a *approvalEnv, id int64, grant object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	v := db.HcmPerPolicy.Query().Where(hcmperpolicy.ID(id), hcmperpolicy.State("REQUESTED")).OnlyX(ctx)
	q := directory.PolicyCommand{Request: rand.Text(), Decision: &perstore.PolicyDecision{ID: id, Kind: v.Kind, Key: v.PolicyKey, Revision: v.RevisionNo, Version: v.Version, Digest: v.Digest}}
	configDenied11(t, configActor11(t, a.reader), q)
	checker := configActor11(t, a.checker)
	if configTwice11(t, checker, q) != id {
		t.Fatal("核准原件被替换")
	}
	// 仅此两项配置命令以及原审批事件允许持久化。
	if db.HcmCommand.Query().Where(hcmcommand.ActionCodeHasPrefix("PER_CONFIG_")).CountX(ctx) != 2 {
		t.Fatal("重复写入")
	}
	revokePolicy11(t, a, grant)
	configDenied11(t, checker, q)
	if got := db.HcmPerPolicy.GetX(ctx, id); got.State != "CONFIRMED" || got.Version != 2 {
		t.Fatal("撤权或重试改写已核版")
	}
}

// revokePolicy11 只撤销独立核对项，保留业务授权和选账会话。
func revokePolicy11(t *testing.T, a *approvalEnv, grant object) {
	t.Helper()
	rev := directRequest(t, a.fixture, a.account, "REVOKE")
	rev["recordId"], rev["recordVersion"] = grant["id"], grant["version"]
	directCommit(t, a.fixture, rev)
}

// policyDecision11 由独立核对人决定当前待核件，前版只按真实原号引用。
func policyDecision11(t *testing.T, a *approvalEnv, id, previous int64) directory.PolicyCommand {
	t.Helper()
	v := a.db.Client.HcmPerPolicy.GetX(viewer.NewSystemViewerContext(t.Context()), id)
	return directory.PolicyCommand{Request: rand.Text(), Decision: &perstore.PolicyDecision{ID: id, Kind: v.Kind, Key: v.PolicyKey,
		Revision: v.RevisionNo, Version: v.Version, Digest: v.Digest, Previous: previous}}
}

// policyActors11 让准备与核对分别使用独立会话和真实门店授权。
func policyActors11(t *testing.T) (*approvalEnv, directory.SelfAccess, directory.SelfAccess) {
	t.Helper()
	f := personnelFixture(t, policyCatalog11)
	a := approvalChecker(t, entryAt(t, f, "4001", per.ConfigLoad))
	perDirect(t, f, a.account, per.ConfigConfirm)
	onboardFixture(t, a)
	return a, configActor11(t, a.reader), configActor11(t, a.checker)
}

// configConfirmed11 先由两人核准有截止日的首版，返回待验证的原政策号。
func configConfirmed11(t *testing.T, a *approvalEnv, maker, checker directory.SelfAccess) int64 {
	t.Helper()
	draft := configDraft11(t, a)
	draft.Draft.Until = "2028-02-01"
	return a.confirmDraft11(t, maker, checker, draft)
}

// confirmDraft11 复用同一对实际经办和核准会话，保留各场景指定的原始配置内容。
func (a *approvalEnv) confirmDraft11(t *testing.T, maker, checker directory.SelfAccess, draft directory.PolicyCommand) int64 {
	t.Helper()
	receipt, err := maker.ConfigurePolicy(t.Context(), draft)
	ensure(t, err)
	_, err = checker.ConfigurePolicy(t.Context(), policyDecision11(t, a, receipt.ID, 0))
	ensure(t, err)
	return receipt.ID
}

// TestPER0011LimitedPriorRejected 有截止日的旧版续版整笔拒绝，关联事实保持原样。
func TestPER0011LimitedPriorRejected(t *testing.T) {
	a, maker, checker := policyActors11(t)
	old := configConfirmed11(t, a, maker, checker)
	// 先受理第二版，拒绝时不得撤销这份已经存在的待核稿。
	second := configDraft11(t, a)
	second.Draft.Revision, second.Draft.From = 2, "2028-03-01"
	receipt, err := maker.ConfigurePolicy(t.Context(), second)
	ensure(t, err)
	before := policyCounts11(t, a)
	decision := policyDecision11(t, a, receipt.ID, old)
	if receipt, err := checker.ConfigurePolicy(t.Context(), decision); receipt != nil || err == nil {
		t.Fatal("有限期旧版仍被续版")
	}
	// 两版状态和所有关联行数均须与核准前一致。
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	prior := db.HcmPerPolicy.GetX(ctx, old)
	pending := db.HcmPerPolicy.GetX(ctx, receipt.ID)
	if prior.State != "CONFIRMED" || prior.ClosedBy != nil || prior.ValidUntil == nil || prior.Version != 2 || pending.State != "REQUESTED" || pending.Version != 1 || before != policyCounts11(t, a) {
		t.Fatal("拒绝续版改变了规则、计数器、编制或锁期")
	}
}

// policyCounts11 同时核对规则、计数器、容量、席位和锁期行数。
func policyCounts11(t *testing.T, a *approvalEnv) [5]int {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	return [5]int{a.db.Client.HcmPerPolicy.Query().CountX(ctx), a.db.Client.HcmPerCounter.Query().CountX(ctx),
		a.db.Client.HcmPerCapacity.Query().CountX(ctx), a.db.Client.HcmPerSeat.Query().CountX(ctx), a.db.Client.HcmPerPeriodLock.Query().CountX(ctx)}
}

// TestPER0011ConcurrentDecision 两名合格核对人竞争同一待核版，只能一人发布。
func TestPER0011ConcurrentDecision(t *testing.T) {
	a, maker, checker := policyActors11(t)
	receipt, err := maker.ConfigurePolicy(t.Context(), configDraft11(t, a))
	ensure(t, err)
	// 两人分别取得同一待核版本，使用不同的请求号。
	agent := a.approvalAgent(t, per.ConfigConfirm)
	other := configActor11(t, agent)
	first, second := policyDecision11(t, a, receipt.ID, 0), policyDecision11(t, a, receipt.ID, 0)
	raceDecisions11(t, checker, other, [2]directory.PolicyCommand{first, second})
	// 双人竞争完成后，核实只记录准备和核准各一次。
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	row := db.HcmPerPolicy.GetX(ctx, receipt.ID)
	if row.State != "CONFIRMED" || row.Version != 2 || db.HcmCommand.Query().Where(hcmcommand.ActionCodeHasPrefix("PER_CONFIG_")).CountX(ctx) != 2 {
		t.Fatal("同一份待核规则被重复发布")
	}
}

// raceDecisions11 两名核对人同时发起各自的决定，只有一人可以成功并收到回执。
func raceDecisions11(t *testing.T, checker, other directory.SelfAccess, commands [2]directory.PolicyCommand) {
	t.Helper()
	start := make(chan struct{})
	type result struct {
		receipt *directory.PolicyReceipt // 本次请求的核准回执
		err     error                    // 对应请求的办理错误
	}
	results := make(chan result, 2)
	run := func(actor directory.SelfAccess, q directory.PolicyCommand) {
		<-start
		receipt, err := actor.ConfigurePolicy(t.Context(), q)
		results <- result{receipt, err}
	}
	// 两个调用同时越过起跑信号，结果顺序不影响唯一成功的断言。
	go run(checker, commands[0])
	go run(other, commands[1])
	close(start)
	one, two := <-results, <-results
	if (one.err == nil) == (two.err == nil) || one.receipt != nil && two.receipt != nil {
		t.Fatalf("并发核准结果错误 %v %v", one.err, two.err)
	}
}

// configDenied11 无授权拒绝不能同时返回原号。
func configDenied11(t *testing.T, s directory.SelfAccess, q directory.PolicyCommand) {
	t.Helper()
	if v, err := s.ConfigurePolicy(t.Context(), q); v != nil || err == nil {
		t.Fatalf("授予不符却返回 %v", v)
	}
}
