// 旧单人任务同代有接收和审批两个决定。原号回查必须保留各自的授权和资料范围。
package server_test

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/pkg/entgo/viewer"
)

// legacySteps15 两次请求均保留真实预览凭据和原号。
type legacySteps15 struct {
	*transferEnv
	operator         *fixture // 两步的实际办理人。
	receive, approve object   // 接收与终审命令。
	first, last      object   // 两个节点各自的回执。
}

// TestPER0015LegacyReplay 同人同代两步全部办完后，先查终审再查接收。
func TestPER0015LegacyReplay(t *testing.T) {
	a := transferSetup(t, true)
	s := &legacySteps15{transferEnv: a, operator: a.checker}
	s.complete(t)
	s.checkReplay(t)
}

// TestPER0015LegacyDelegations 同一代理按两份委托办理。某步的委托失效后只限制该步。
func TestPER0015LegacyDelegations(t *testing.T) {
	a := transferSetup(t, true)
	s := &legacySteps15{transferEnv: a, operator: a.approvalAgent(t, "approve")}
	first, last := s.assign(t)
	s.complete(t)
	s.checkIdentity(t, s.receive, first)
	s.checkIdentity(t, s.approve, last)
	s.checkReplay(t)
	// 接收委托过期不能使终审失效，也不能借终审委托回查接收。
	expireWorkDelegation(t, first, false)
	s.operator.call(t, approvalPath+"change", s.receive, 403)
	s.checkFinal(t)
	expireWorkDelegation(t, last, true)
	s.operator.call(t, approvalPath+"change", s.approve, 403)
}

// assign 接收取目标店委托，终审取原店委托。两份原件的委托方相同。
func (s *legacySteps15) assign(t *testing.T) (*ent.HcmDelegation, *ent.HcmDelegation) {
	t.Helper()
	db, ctx := s.db.Client, viewer.NewSystemViewerContext(t.Context())
	id := db.User.Query().Where(user.Username("approval_agent")).OnlyIDX(ctx)
	s.transferGrant(t, id, "transfer_receive", "b")
	for _, store := range []string{"a", "b"} {
		s.transferGrant(t, id, "transfer_approve", store)
	}
	// 接收和终审核准依据分开保存。
	d := s.approveDelegate(t, "b").Update().SetNodeCode("receive").SetSourceKey("receive-transfer").SaveX(ctx)
	return d, s.approveDelegate(t, "a")
}

// complete 旧入口不登记候选池，两次批准的请求号不同、任务代次相同。
func (s *legacySteps15) complete(t *testing.T) {
	t.Helper()
	s.allowPeriod(t, "", "")
	draft := s.reader.call(t, transferPath+"create", s.source(t, "co1", s.day), 200)
	sent := approvalConfirm(t, s.reader, approvalAction(draft, "SUBMIT"))
	s.receive = approvalAction(sent, "APPROVE")
	s.first = approvalConfirm(t, s.operator, s.receive)
	s.approve = approvalAction(s.first, "APPROVE")
	s.last = approvalConfirm(t, s.operator, s.approve)
	// 两份完整回执必须先有不同的用途。
	if s.receive["generation"] != s.approve["generation"] || s.first["state"] != "PENDING" || s.first["data"] == nil ||
		s.last["state"] != "APPROVED" || s.last["execution"] != "READY" || s.last["executionVersion"] == nil {
		t.Fatal("没有形成同代的接收和终审")
	}
}

// checkIdentity 每条受理身份只包含办理本步的委托。
func (s *legacySteps15) checkIdentity(t *testing.T, q object, d *ent.HcmDelegation) {
	t.Helper()
	db, ctx := s.db.Client, viewer.NewSystemViewerContext(t.Context())
	c := db.HcmCommand.Query().Where(hcmcommand.RequestKey(q["requestId"].(string))).OnlyX(ctx)
	if !strings.HasSuffix(c.ActorKey, fmt.Sprintf(":b:%d:d:%d:p:%d", d.DelegateBindingID, d.ID, d.PrincipalBindingID)) {
		t.Error("受理身份没有绑定对应步骤的委托", d.NodeCode)
	}
}

// checkFinal 原号回查终审须带原执行、执行版本及前后任职。
func (s *legacySteps15) checkFinal(t *testing.T) {
	t.Helper()
	got := s.operator.call(t, approvalPath+"change", s.approve, 200)
	if !reflect.DeepEqual(got, s.last) {
		t.Error("终审回查返回了其他节点的资料或执行版本")
	}
}

// checkReplay 接收回查不带执行和终审字段。回查不再受理，不新增任务或审计。
func (s *legacySteps15) checkReplay(t *testing.T) {
	t.Helper()
	db, ctx := s.db.Client, viewer.NewSystemViewerContext(t.Context())
	events, commands := db.HcmEvent.Query().CountX(ctx), db.HcmCommand.Query().CountX(ctx)
	s.checkFinal(t)
	got := s.operator.call(t, approvalPath+"change", s.receive, 200)
	checkReception15(t, got)
	if !reflect.DeepEqual(got["data"], s.first["data"]) || got["execution"] != s.first["execution"] || got["executionVersion"] != s.first["executionVersion"] {
		t.Error("接收回查越过了该步的资料范围")
	}
	// 明确核验该修订没有走候选池。
	id, err := strconv.ParseInt(s.last["revisionId"].(string), 10, 64)
	ensure(t, err)
	if db.HcmTask.Query().Where(hcmtask.RevisionID(id), hcmtask.PoolMode(false), hcmtask.State("APPROVED")).CountX(ctx) != 2 ||
		db.HcmExecution.Query().Where(hcmexecution.RevisionID(id)).CountX(ctx) != 1 || db.HcmEvent.Query().CountX(ctx) != events || db.HcmCommand.Query().CountX(ctx) != commands {
		t.Fatal("重试增加了执行、命令或审计，或没有覆盖旧任务")
	}
}
