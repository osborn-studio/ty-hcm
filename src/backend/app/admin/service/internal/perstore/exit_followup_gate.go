// 交接事项的办结与追加更正复用离职交接判定，供正式入口在锁内调用。
package perstore

import (
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/roles"
)

// FollowupItemRef 是页面所见的事项版本及当地日键。
type FollowupItemRef struct {
	Item    string // 稳定明细键
	Period  string // 当地日或无期间标记
	ID      int64  // 事项行号
	Edition int64  // 版次
	Version int64  // 并发版本
}

// FollowupFacts 是锁内重新读取的现行事项事实。
type FollowupFacts struct {
	Item       string // 稳定明细键
	Period     string // 当地日键
	ID         int64  // 事项行号
	Edition    int64  // 版次
	Version    int64  // 并发版本
	Owner      uint32 // 责任成员
	Kind       string // 事项类别
	Status     string // 核实及承接状态
	Proof      string // 当前结论受控依据
	Downstream bool   // 是否已有下游指令
}

// FollowupEdit 是一次已核权限的办结或追加更正请求。
type FollowupEdit struct {
	SourceItem string          // 锁内由原报到或工作恢复的稳定明细键
	Expected   FollowupItemRef // 页面所见版本
	Actor      flow.Actor      // 当前经办身份及绑定
	Authorized bool            // 现有权限动作已经核准
	Action     string          // CLOSE 或 CORRECT
	Key        string          // 更正凭据
	Proof      string          // 本次受控依据
}

// FollowupDecision 是同一判定层给出的执行结论。
type FollowupDecision struct {
	Action  string          // CLOSE 或 APPEND
	Prior   FollowupItemRef // 原事项版本
	Edition int64           // 输出后的版次
	Key     string          // 更正凭据
	Proof   string          // 本次受控依据
}

// followupSourceKey 由调用方已核的来源构造稳定明细键。
type followupSourceKey string

// ItemKey 保留调用方锁内恢复的稳定明细，不接受空值。
func (s followupSourceKey) ItemKey() (string, error) {
	if s == "" {
		return "", roles.ErrInvalid
	}
	return string(s), nil
}

// DecideExitFollowup 复用既有离职交接判定，不另立一套办结与追加规则。
func DecideExitFollowup(f FollowupFacts, q FollowupEdit) (FollowupDecision, error) {
	item := exitFollowup{ref: factRef(f), owner: f.Owner, kind: f.Kind, status: f.Status, proof: f.Proof, downstream: f.Downstream}
	edit := exitFollowupEdit{source: followupSourceKey(q.SourceItem), expected: refOf(q.Expected), actor: exitParty{actor: q.Actor, authorized: q.Authorized},
		action: q.Action, proof: q.Proof, key: q.Key}
	d, err := item.decide(edit)
	if err != nil {
		return FollowupDecision{}, err
	}
	return followupDecision(d), nil
}

// factRef 把锁内事实转为既有前件结构。
func factRef(f FollowupFacts) exitFollowupRef {
	return exitFollowupRef{item: f.Item, period: f.Period, id: f.ID, edition: f.Edition, version: f.Version}
}

// refOf 把入口所见前件转为既有前件结构。
func refOf(r FollowupItemRef) exitFollowupRef {
	return exitFollowupRef{item: r.Item, period: r.Period, id: r.ID, edition: r.Edition, version: r.Version}
}

// followupDecision 把既有判定结论映射为公开结构。
func followupDecision(d exitFollowupDecision) FollowupDecision {
	return FollowupDecision{Action: d.action, Prior: itemRefOf(d.prior), Edition: d.edition, Key: d.key, Proof: d.proof}
}

// itemRefOf 把既有前件映射为公开结构。
func itemRefOf(r exitFollowupRef) FollowupItemRef {
	return FollowupItemRef{Item: r.item, Period: r.period, ID: r.id, Edition: r.edition, Version: r.version}
}
