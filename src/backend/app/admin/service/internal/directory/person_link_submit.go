// 提交只多一份待核申请和一条业务记录，账号、关联、授权和登录都不变。
package directory

import (
	"context"
	"crypto/hmac"
	"errors"
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/accounts"
	"go-wind-admin/app/admin/service/internal/adminscope"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"go-wind-admin/app/admin/service/internal/roles"
)

// linkRequest 核对过格式的提交内容。
type linkRequest struct {
	User    uint32 // 待对应账号
	Version int64  // 用户编辑页给出的账号版本
	Ref     string // 找员工时得到的选择凭据
	Source  string // 员工来源
	Reason  string // 去掉首尾空白的原因
}

// Submit 提交人失去响应后可用同一请求号重试，返回原申请和它现在的状态。
func (p PersonLinks) Submit(ctx context.Context, in *api.PersonLinkSubmit) (*api.PersonLinkReceipt, error) {
	var out *api.PersonLinkReceipt
	op := roles.AccountOperation{TargetID: in.GetUserId(), Write: true}
	err := p.run(ctx, op, func(x *linkSession) error {
		q, err := linkInput(in)
		if err != nil {
			return err
		}
		// 重试先认原申请，不因为之后的变化另建一份。
		if out, err = x.prior(q, in.GetRequestKey()); err != nil || out != nil {
			return err
		}
		out, err = x.submit(q, in.GetRequestKey())
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// linkInput 账号、版本、凭据、来源、原因和请求号缺一不可。
func linkInput(in *api.PersonLinkSubmit) (linkRequest, error) {
	kind, known := linkSource(in.GetSource())
	reason, ok := linkText(in.GetReason(), 500)
	q := linkRequest{User: in.GetUserId(), Version: in.GetAccountVersion(), Ref: in.GetRef(), Source: kind, Reason: reason}
	if !known || !ok || q.User == 0 || q.Version <= 0 || q.Ref == "" || len(q.Ref) > 128 || !validKey(in.GetRequestKey()) {
		return q, LinkInvalid
	}
	return q, nil
}

// prior 同一提交人的同一请求号只对应一份申请，换了账号、员工或原因都拒绝。
func (x *linkSession) prior(q linkRequest, key string) (*api.PersonLinkReceipt, error) {
	rows, err := offers(x.Tx.Client(), x.Actor.TenantID).Where(hcmcommand.BookID(x.Actor.BookID), hcmcommand.ActorKey(x.principal()),
		hcmcommand.RequestKey(key)).All(x.ctx)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	if len(rows) > 1 || rows[0].RequestDigest != grantbasis.Digest(q) {
		return nil, LinkChanged
	}
	// 返回申请现在的状态，可能已经处理。
	list, err := x.applications(rows)
	if err != nil {
		return nil, err
	}
	return list[0].receipt(), nil
}

// submit 员工、账号和占用情况都按锁内数据重新核对，页面上的提示不作数。
func (x *linkSession) submit(q linkRequest, key string) (*api.PersonLinkReceipt, error) {
	staff, err := x.chosen(q)
	if err != nil {
		return nil, err
	}
	// 提交人身份不明时，谁都无法核对这份申请。
	if x.review.Key() == "" {
		return nil, LinkForbidden
	}
	row, err := x.account(q)
	if err != nil {
		return nil, err
	}
	if err = x.vacant(staff, q.User); err != nil {
		return nil, err
	}
	// 换人会收回原有授权，不能因此没有管理员。
	if err = x.keepsAdmin(q.User); err != nil {
		return nil, err
	}
	return x.save(linkOffer{linkRequest: q, key: key, staff: staff, row: row})
}

// chosen 在本人此刻看得到的员工里找出选中的那一位。离职、换店、失去范围或拿别人的凭据都找不到。
func (x *linkSession) chosen(q linkRequest) (*linkStaff, error) {
	rows, err := x.source(q.Source)
	if err != nil {
		return nil, err
	}
	for _, s := range rows {
		if hmac.Equal([]byte(x.ref(q.Source, s)), []byte(q.Ref)) {
			// 看不到姓名原文就认不准人。
			if s.name == nil {
				return nil, LinkPerson
			}
			return s, nil
		}
	}
	return nil, LinkPerson
}

// account 账号须在管理范围内、正常，并且仍是提交人看到的那一版。
func (x *linkSession) account(q linkRequest) (accounts.Row, error) {
	row, err := editorRow(x.ctx, x.Editor, q.User)
	if errors.Is(err, ErrNotFound) {
		return row, LinkMissing
	}
	if err != nil {
		return row, err
	}
	if row.Status != "NORMAL" || row.Epoch != q.Version {
		return row, LinkAccount
	}
	return row, nil
}

// vacant 员工没有对上任何账号，账号和员工都没有别的待核申请。
func (x *linkSession) vacant(s *linkStaff, user uint32) error {
	owners, err := x.owners([]*linkStaff{s})
	if err != nil {
		return err
	}
	group := x.group(s.key)
	if len(owners[group[0]]) > 0 {
		return LinkTaken
	}
	// 账号和员工各自只能有一份待核申请。
	waiting, err := x.waiting()
	if err != nil {
		return err
	}
	if waiting.users[user] || waiting.has(s, group) {
		return LinkPending
	}
	return nil
}

// keepsAdmin 提交时就提示，不等到核对通过才失败。
func (x *linkSession) keepsAdmin(user uint32) error {
	windows, err := adminscope.Timeline(x.ctx, x.Tx.Client(), x.Actor.TenantID, x.Now)
	if err != nil {
		return err
	}
	if errors.Is(accounts.KeepsAdmin(windows, x.Actor, user, x.Now), accounts.ErrLastAdmin) {
		return LinkLastAdmin
	}
	return nil
}

// linkOffer 核对过的一份申请。
type linkOffer struct {
	linkRequest              // 提交内容
	key         string       // 请求号
	staff       *linkStaff   // 选中的员工
	row         accounts.Row // 账号现状
}

// detail 花名册来源只存档案编号，名单来源只存标识摘要。
func (o linkOffer) detail() linkDetail {
	d := linkDetail{User: o.User, Version: o.Version, Binding: o.row.BindingID, Action: "BIND", Source: o.Source, Reason: o.Reason}
	if o.row.BindingID > 0 {
		d.Action = "REBIND"
	}
	if o.Source == linkList {
		d.Key = grantbasis.Digest(o.staff.key)
	} else {
		d.Person = o.staff.id
	}
	return d
}

// save 受理结果为已接收，处理后才改为办结。结果引用是提交人标识的摘要，核对时用来认人。
func (x *linkSession) save(o linkOffer) (*api.PersonLinkReceipt, error) {
	cmd, err := x.record(linkRecord{action: linkSubmit, object: fmt.Sprintf("account:%d", o.User), key: o.key, digest: grantbasis.Digest(o.linkRequest),
		outcome: "ACCEPTED", result: grantbasis.Digest(x.review.Key()), detail: o.detail()})
	if err != nil {
		return nil, err
	}
	return linkApply{cmd: cmd}.receipt(), nil
}
