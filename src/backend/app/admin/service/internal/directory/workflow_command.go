package directory

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/flow"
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
	c, err := x.Tx.HcmCommand.Query().Where(hcmcommand.TenantID(int64(q.TenantID)), hcmcommand.BookID(q.BookID), hcmcommand.ActorKey(q.ActorKey),
		hcmcommand.ActionCode(q.ActionCode), hcmcommand.RequestKey(q.RequestKey)).Only(x.ctx)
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

// record 受理、状态与事件处于同一写事务。
func (x *workSession) record(q flow.Request, result, outcome string) (*ent.HcmCommand, error) {
	return x.Tx.HcmCommand.Create().SetTenantID(int64(q.TenantID)).SetBookID(q.BookID).SetActorKey(q.ActorKey).SetActionCode(q.ActionCode).
		SetObjectKey(q.ObjectKey).SetRequestKey(q.RequestKey).SetRequestDigest(q.Digest).SetTraceID(rand.Text()).SetOutcome(outcome).SetResultRef(result).Save(x.ctx)
}

// workLog 只保留请求依据的摘要、稳定编号和受理元数据。
type workLog struct {
	Revision     int32  // 原单修订
	Before       int64  // 变更前版本
	After        int64  // 当前版本
	Reason       string // 受控原因码
	ReasonDigest string // 说明摘要
	Receipt      any    // 非敏感受理回执
}

// log 审计失败必须回滚全部变更。
func (x *workSession) log(c *ent.HcmCommand, obj string, l workLog) (int64, error) {
	payload, err := json.Marshal(l)
	if err != nil {
		return 0, err
	}
	b := x.Tx.HcmEvent.Create().SetTenantID(c.TenantID).SetBookID(x.Actor.BookID).SetCommandID(c.ID).SetTraceID(c.TraceID).SetEventCode(c.ActionCode).
		SetActorKey(c.ActorKey).SetObjectKey(obj).SetOutcome(c.Outcome).SetDetails(payload)
	if l.Before > 0 {
		b.SetPreviousVersion(l.Before)
	}
	if l.After > 0 {
		b.SetNewVersion(l.After)
	}
	if l.Reason != "" {
		b.SetReasonCode(l.Reason)
	}
	e, err := b.Save(x.ctx)
	if err != nil {
		return 0, err
	}
	return e.ID, nil
}

// ruleRef 统一规则审计对象。
func ruleRef(id int64) string { return fmt.Sprintf("rule:%d", id) }
