// 两位管理员核对通过后的关联写入。与原来的关联共用同一套收回授权、旧登录失效和业务记录。
package accounts

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/roles"
)

// Review 一次核对的申请和双方，随账号记录永久保留。
type Review struct {
	Application int64     `json:"application"` // 申请受理号
	Submitter   uint32    `json:"submitter"`   // 提交人账号
	Reviewer    uint32    `json:"reviewer"`    // 核对人账号
	SubmittedAt time.Time `json:"submittedAt"` // 提交时刻
	ReviewedAt  time.Time `json:"reviewedAt"`  // 通过时刻
}

// Reviewed 调用方已经核对过双方身份、员工是否在册和是否已对应，这里不再查人员名单。
type Reviewed struct {
	Change Change // 账号、原版本、关联或换人、请求号和原因
	Person Person // 已核对的人员和依据
	Review Review // 提交人和核对人
}

// valid 只接受关联和换人，两人不能是同一个账号，核对人也不能给自己办。
func (in Reviewed) valid(e roles.Editor) bool {
	c, p, r := in.Change, in.Person, in.Review
	if !c.valid(false) || c.Action != "BIND" && c.Action != "REBIND" || c.ID == e.Actor.UserID {
		return false
	}
	if p.PersonKey != c.PersonKey || p.TenantID != e.Actor.TenantID || !textOK(p.EvidenceRef, 64) {
		return false
	}
	return r.Application > 0 && r.Submitter > 0 && r.Reviewer > 0 && r.Submitter != r.Reviewer && e.Actor.RequireShared && e.Digest != ""
}

// ApplyReviewed 在调用方的核对事务内写入关联，企业版本由调用方推进。账号版本、状态和管理员空缺仍按原规则复核。
func ApplyReviewed(ctx context.Context, e roles.Editor, in Reviewed) (Impact, error) {
	if !in.valid(e) {
		return Impact{}, ErrInvalid
	}
	p := pending{Actor: e.Actor, Input: in.Change, Person: in.Person, Review: &in.Review}
	x := session{ctx: ctx, tx: e.Tx, actor: e.Actor, snapshot: e.AccountSnapshot}
	if err := x.inspect(&p); err != nil {
		return Impact{}, translate(err)
	}
	// 受理记录与原来的关联同一格式，只多出双方和申请号。
	c := in.Change
	_, err := x.writeChange(p, Confirm{ID: c.ID, Action: c.Action, RequestKey: c.RequestKey, Ticket: e.Digest})
	return p.View, translate(err)
}
