// 本人异议及确认通过专用会话写入，不能用经办人权限替代本人。
package service

import (
	"context"
	"slices"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// SelfResponse 本人只对本单当前版本确认或逐项报错。
type SelfResponse struct {
	Target  data.FormTarget // 原单及页面版本
	Token   string          `json:"-"` // 当前本人凭据
	Action  string          // 有误或确认
	Request string          // 本次请求号
	Fields  []string        // 报错项目
	Reason  string          `json:"-"` // 待密封的原因
}

// EntryAnswer 由当前修订留证还原，旧版确认不能沿用。
type EntryAnswer struct {
	Disputed  []string            // 本次异议全部项目，更正后供当面逐项认可
	Finding   string              `json:"-"` // 本次核实说明，写受控证据
	CheckedBy ReviewStamp         // 核实代录异议的实际经办
	State     string              // 待核实、待认可或须终止重开
	Keys      []string            // 尚未更正的字段
	Accepted  int64               // 获本人认可的资料版本
	Person    identity.EntryScope // 本版确认的实际本人
}

// ResponseChange 不含登录凭据，由证据端在同一事务冻结本人和字段版本。
type ResponseChange struct {
	State   EntryVerification // 核准后状态
	Target  data.FormTarget   // 预期修订及填写代
	Action  string            // 实际动作
	Request string            // 请求号
	Reason  string            `json:"-"` // 本次报错说明
}

// ResponsePort 在同一事务复核身份、原单、版本及有效证据。
type ResponsePort interface {
	// LoadResponse 持锁核对本人关联和步骤，读取当前修订。
	LoadResponse(context.Context, *ent.Tx, identity.EntryScope, data.FormTarget) (EntryVerification, error)
	// StoreResponse 写逐项证据、核实标记、阻断审批及通知意图，版本冲突整体回滚。
	StoreResponse(context.Context, *ent.Tx, identity.EntryScope, ResponseChange) error
}

// ResponseService 原办理待办与审批流由上游事务处理。
type ResponseService struct {
	Session EntrySessions // 本人登录用途
	Port    ResponsePort  // 当前原单
}

// Respond 始终先走 EntrySession，不能使用 HR 持有的人员标识。
func (s ResponseService) Respond(ctx context.Context, tx *ent.Tx, q SelfResponse) error {
	_, err := personnelAction(ctx, func(ctx context.Context) (bool, error) {
		if tx == nil || s.Session == nil || s.Port == nil || !q.valid() {
			return false, roles.ErrInvalid
		}
		scope, err := s.Session.EntrySession(ctx, q.Token, q.Target.Case, q.Action)
		if err != nil {
			return false, err
		}
		// 写入前再由同一命令事务锁内复验。
		if scope.Case != q.Target.Case || scope.Binding <= 0 || scope.Epoch <= 0 || scope.Access <= 0 {
			return false, identity.ErrEntryHidden
		}
		return true, s.record(ctx, tx, scope, q)
	})
	return err
}

// valid 禁止确认夹带修改或用未知动作报错。
func (q SelfResponse) valid() bool {
	if !entryRequest.MatchString(q.Request) || q.Target.Case <= 0 || q.Target.Version <= 0 || q.Target.Revision <= 0 || q.Target.Epoch <= 0 {
		return false
	}
	if q.Action == "CONFIRM" {
		return q.Reason == "" && len(q.Fields) == 0
	}
	_, ok := per.ProfileText(q.Reason, 500)
	return q.Action == "DISPUTE" && ok && len(q.Fields) > 0
}

// record 先核实异议处理结果，再记本人的新决定。
func (s ResponseService) record(ctx context.Context, tx *ent.Tx, scope identity.EntryScope, q SelfResponse) error {
	v, err := s.Port.LoadResponse(ctx, tx, scope, q.Target)
	if err != nil {
		return err
	}
	if err = v.respond(scope, q); err != nil {
		return err
	}
	reason, _ := per.ProfileText(q.Reason, 500)
	change := ResponseChange{State: v, Action: q.Action, Target: q.Target, Request: q.Request, Reason: reason}
	return s.Port.StoreResponse(ctx, tx, scope, change)
}

// respond 代录完成或收到只读确认任务后才可表示意见。
func (v *EntryVerification) respond(s identity.EntryScope, q SelfResponse) error {
	if !v.responseOpen() || v.Version <= 0 || v.Answer.State == "REOPEN" {
		return roles.ErrConflict
	}
	if q.Action == "CONFIRM" {
		if v.Answer.State != "" && v.Answer.State != "ACCEPT" {
			return roles.ErrConflict
		}
		v.Answer.State, v.Answer.Keys, v.Answer.Accepted, v.Answer.Person = "", nil, v.Version, s
		return nil
	}
	// 报错使既往两种确认均失效，不能用新异议覆盖未解决项。
	if v.Answer.State == "CHECK" || !v.known(q.Fields) {
		return roles.ErrInvalid
	}
	v.Answer = EntryAnswer{State: "CHECK", Keys: slices.Clone(q.Fields), Disputed: slices.Clone(q.Fields)}
	v.Meeting = Meeting{}
	return nil
}

// responseOpen 资料核验、审批或待到岗才开放代录核对。
func (v EntryVerification) responseOpen() bool {
	if v.Mode == "SELF" && !v.Reopened {
		return v.Stage == "SUPPLEMENT"
	}
	switch v.Stage {
	case "VERIFY", "RETURNED", "PENDING", "APPROVING", "APPROVAL_BLOCKED", "ARRIVAL", "DATE_APPROVING":
		return v.Mode == "PROXY" || v.Reopened
	default:
		return false
	}
}

// known 报错只认当前本人可见的项目，持卡人与本人姓名联动。
func (v EntryVerification) known(keys []string) bool {
	items := v.Items()
	for i, key := range keys {
		if !slices.Contains(items, key) || slices.Contains(keys[:i], key) {
			return false
		}
	}
	return true
}
