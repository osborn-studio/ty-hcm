// 办理命令、回执与审计事件共享受理时的跟踪依据。
package directory

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"strings"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perlog"
)

// request 绑定企业、账套、实际发起账号和操作摘要。
func (x *workSession) request(action, key, obj string, in any) flow.Request {
	a := x.Actor
	return flow.Request{TenantID: a.TenantID, BookID: a.BookID, ActorKey: accessPrincipal(a), ActionCode: "WF_" + action, ObjectKey: obj, RequestKey: key, Digest: orgDigest(in)}
}

// prior 已获权后再查回执。原请求号不得更换内容。
func (x *workSession) prior(q flow.Request) (*ent.HcmCommand, error) {
	if !validKey(q.RequestKey) {
		return nil, ErrInvalid
	}
	c, err := x.priorRow(q)
	if err != nil && !ent.IsNotFound(err) {
		return nil, err
	}
	// 提交未明时查空也不能当作首次受理。
	if x.command != nil {
		return c, entryEditError(x.command.Prior(q, c))
	}
	if c == nil {
		return nil, nil
	}
	saved := q
	saved.Digest, saved.ObjectKey = c.RequestDigest, c.ObjectKey
	return c, flow.Replay(saved, q, true)
}

// workflowTrace 只信任服务端受控入口建立的跟踪号，无入口的任务独立生成随机号。
func workflowTrace(ctx context.Context) string {
	if id := perlog.Trace(ctx); id != "" {
		return id
	}
	return rand.Text()
}

// record 受理、状态与事件处于同一写事务。重放只回查原命令，不更换原号。
func (x *workSession) record(q flow.Request, result, outcome string) (*ent.HcmCommand, error) {
	return x.Tx.HcmCommand.Create().SetTenantID(int64(q.TenantID)).SetBookID(q.BookID).SetActorKey(q.ActorKey).SetActionCode(q.ActionCode).
		SetObjectKey(q.ObjectKey).SetRequestKey(q.RequestKey).SetRequestDigest(q.Digest).SetTraceID(workflowTrace(x.ctx)).SetOutcome(outcome).SetResultRef(result).Save(x.ctx)
}

// workLog 只保留请求依据的摘要、稳定编号和受理元数据。
type workLog struct {
	Tab          string `json:"tab,omitempty"` // 日名册页签，不含筛选条件
	Revision     int32  // 原单修订
	Before       int64  // 变更前版本
	After        int64  // 当前版本
	Reason       string // 受控原因码
	ReasonDigest string // 说明摘要
	Receipt      any    // 非敏感受理回执
	StoreRecord  string // 页面传来的门店记录编号文字说明，不作证据
}

// log 审计失败必须回滚全部变更。
func (x *workSession) log(c *ent.HcmCommand, obj string, l workLog) (int64, error) {
	payload, err := json.Marshal(l)
	if err != nil {
		return 0, err
	}
	b := x.Tx.HcmEvent.Create().SetTenantID(c.TenantID).SetBookID(x.Actor.BookID).SetCommandID(c.ID).SetTraceID(c.TraceID).SetEventCode(c.ActionCode).
		SetActorKey(c.ActorKey).SetObjectKey(obj).SetOutcome(c.Outcome).SetDetails(payload)
	// 只为实际有依据的版本写入前后值。
	if l.Before > 0 {
		b.SetPreviousVersion(l.Before)
	}
	if l.After > 0 {
		b.SetNewVersion(l.After)
	}
	if l.Reason != "" {
		b.SetReasonCode(l.Reason)
	}
	// 事件写入失败必须让外层事务回滚。
	e, err := b.Save(x.ctx)
	if err != nil {
		return 0, err
	}
	return e.ID, nil
}

// ruleRef 统一规则审计对象。
func ruleRef(id int64) string { return fmt.Sprintf("rule:%d", id) }

// priorRow 新审批命中 0009 的命令域。存量委托不含代理后缀，已在生成受理键前按任务代次核实委托原件。
func (x *workSession) priorRow(q flow.Request) (*ent.HcmCommand, error) {
	actor := hcmcommand.And(hcmcommand.ActorKey(q.ActorKey), hcmcommand.ActionCode(q.ActionCode))
	if x.command != nil && (strings.HasPrefix(q.ObjectKey, "case:") || q.ActionCode == "PER_TERM_CREATE") && strings.HasPrefix(q.ActionCode, "PER_") {
		oldKey, _, _ := strings.Cut(q.ActorKey, ":d:")
		actor = hcmcommand.Or(actor, hcmcommand.And(hcmcommand.ActorKey(oldKey), hcmcommand.ActionCode("WF_"+q.ActionCode)))
	}
	row, err := x.Tx.HcmCommand.Query().Where(hcmcommand.TenantID(int64(q.TenantID)), hcmcommand.BookID(q.BookID), actor, hcmcommand.RequestKey(q.RequestKey)).Only(x.ctx)
	// 历史同号多对象不猜测，禁止再写。
	if ent.IsNotSingular(err) {
		return nil, ErrConflict
	}
	return row, err
}
