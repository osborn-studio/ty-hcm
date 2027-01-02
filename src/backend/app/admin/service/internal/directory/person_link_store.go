// 申请与新授权待核相同，只用受理记录和业务记录两张表。申请里没有姓名、工号和人员标识，显示时按核对人的范围现查。
package directory

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"go-wind-admin/app/admin/service/internal/roles"
)

// 提交和三种处理各用固定的受理类别。处理类别同时就是申请的最终状态。
const (
	linkSubmit   = "PERSON_LINK_SUBMIT"   // 提交申请
	linkApprove  = "PERSON_LINK_APPROVE"  // 核对通过
	linkReturn   = "PERSON_LINK_RETURN"   // 退回
	linkWithdraw = "PERSON_LINK_WITHDRAW" // 提交人撤回
)

// linkStates 处理类别对应页面看到的状态，没有处理记录的为待核。
var linkStates = map[string]string{linkApprove: "APPROVED", linkReturn: "RETURNED", linkWithdraw: "WITHDRAWN"}

// linkDetail 申请内容，只由提交的业务记录持有。
type linkDetail struct {
	User    uint32 `json:"user"`              // 待对应账号
	Version int64  `json:"version"`           // 提交时的账号版本，之后有任何变化都要重新申请
	Binding int64  `json:"binding,omitempty"` // 换人时原来的关联
	Action  string `json:"action"`            // 首次对应或换人
	Source  string `json:"source"`            // 花名册或核准名单
	Person  int64  `json:"person,omitempty"`  // 花名册来源的档案编号
	Key     string `json:"key,omitempty"`     // 名单来源的人员标识摘要，不能还原
	Reason  string `json:"reason"`            // 提交原因
}

// linkResult 处理结果，随处理的业务记录保留。
type linkResult struct {
	Application int64  `json:"application"`           // 申请号
	User        uint32 `json:"user"`                  // 待对应账号
	Reason      string `json:"reason,omitempty"`      // 退回原因
	NameDiffers bool   `json:"nameDiffers,omitempty"` // 核对人确认过姓名不同仍是同一个人
	Evidence    string `json:"evidence,omitempty"`    // 名单来源的核准引用
	Assignments int64  `json:"assignments,omitempty"` // 通过时收回的授权数
	Delegations int64  `json:"delegations,omitempty"` // 通过时收回的委托数
}

// linkApply 一份申请和它的处理结果。
type linkApply struct {
	cmd    *ent.HcmCommand // 提交的受理记录
	detail linkDetail      // 申请内容
	first  roles.Actor     // 提交人当时的身份代次
	done   *ent.HcmCommand // 处理的受理记录，待核时为空
	result linkResult      // 处理结果
}

// state 处理记录决定状态，不另存一份。
func (a linkApply) state() string {
	if a.done == nil {
		return "OPEN"
	}
	return linkStates[a.done.ActionCode]
}

// receipt 回执只有申请号和状态。
func (a linkApply) receipt() *api.PersonLinkReceipt {
	return &api.PersonLinkReceipt{Id: a.cmd.ID, State: a.state()}
}

// object 每份申请只有一个处理对象，通过、退回和撤回互斥。
func (a linkApply) object() string { return linkObject(a.cmd.ID) }

// linkObject 处理记录和关联依据都用它指回申请。
func linkObject(id int64) string { return fmt.Sprintf("person-link:%d", id) }

// linkRecord 一条受理记录和对应业务记录的内容。
type linkRecord struct {
	action, object, key string // 类别、对象和请求号
	digest, outcome     string // 内容摘要和受理结果
	result              string // 结果引用
	detail              any    // 业务记录正文
}

// record 受理记录和业务记录必须一起成功，任何一条失败都由外层整体撤销。
func (x *linkSession) record(r linkRecord) (*ent.HcmCommand, error) {
	raw, err := json.Marshal(r.detail)
	if err != nil {
		return nil, err
	}
	// 业务记录沿用受理记录的编号、追踪号和办理人。
	a := x.Actor
	cmd, err := x.Tx.HcmCommand.Create().SetTenantID(int64(a.TenantID)).SetBookID(a.BookID).SetActorKey(x.principal()).
		SetActionCode(r.action).SetObjectKey(r.object).SetRequestKey(r.key).SetRequestDigest(r.digest).SetTraceID(rand.Text()).
		SetOutcome(r.outcome).SetResultRef(r.result).Save(x.ctx)
	if err != nil {
		return nil, err
	}
	return cmd, x.Tx.HcmEvent.Create().SetTenantID(cmd.TenantID).SetBookID(a.BookID).SetCommandID(cmd.ID).SetTraceID(cmd.TraceID).
		SetActorKey(cmd.ActorKey).SetObjectKey(cmd.ObjectKey).SetEventCode(cmd.ActionCode).SetOutcome(cmd.Outcome).SetDetails(raw).Exec(x.ctx)
}

// principal 与新授权待核使用同一种发起人格式，核对时据此复验提交人。
func (x *linkSession) principal() string {
	return grantbasis.HoldActor(x.Actor.UserID, x.Actor.MembershipID, x.Actor.Epoch)
}

// offers 本企业的申请。查重看全企业，办理和清单只看本账套。
func offers(db *ent.Client, tenant uint32) *ent.HcmCommandQuery {
	return db.HcmCommand.Query().Where(hcmcommand.TenantID(int64(tenant)), hcmcommand.ActionCode(linkSubmit))
}

// open 读取本账套的一份申请，不存在和别的账套统一处理。
func (x *linkSession) open(id int64) (linkApply, error) {
	rows, err := offers(x.Tx.Client(), x.Actor.TenantID).Where(hcmcommand.BookID(x.Actor.BookID), hcmcommand.ID(id)).All(x.ctx)
	if err != nil {
		return linkApply{}, err
	}
	// 不说明是没有这份申请，还是在别的账套。
	if len(rows) == 0 {
		return linkApply{}, LinkMissing
	}
	list, err := x.applications(rows)
	if err != nil {
		return linkApply{}, err
	}
	return list[0], nil
}

// applications 批量取回申请内容和处理结果，顺序与受理记录相同。
func (x *linkSession) applications(rows []*ent.HcmCommand) ([]linkApply, error) {
	out := make([]linkApply, len(rows))
	objects := make([]string, len(rows))
	for i, cmd := range rows {
		first, err := x.review.Offerer(cmd)
		if err != nil {
			return nil, err
		}
		out[i], objects[i] = linkApply{cmd: cmd, first: first}, linkObject(cmd.ID)
	}
	done, err := x.decisions(objects)
	if err != nil {
		return nil, err
	}
	// 没有处理记录的就是待核。
	for i := range out {
		out[i].done = done[objects[i]]
	}
	return out, x.details(out)
}

// decisions 处理记录以申请对象为键，一次取回。
func (x *linkSession) decisions(objects []string) (map[string]*ent.HcmCommand, error) {
	rows, err := x.Tx.HcmCommand.Query().Where(hcmcommand.TenantID(int64(x.Actor.TenantID)), hcmcommand.ObjectKeyIn(objects...),
		hcmcommand.ActionCodeIn(linkApprove, linkReturn, linkWithdraw)).All(x.ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]*ent.HcmCommand, len(rows))
	for _, cmd := range rows {
		out[cmd.ObjectKey] = cmd
	}
	return out, nil
}

// details 申请内容或处理结果缺失时整份报错，不静默漏项。
func (x *linkSession) details(list []linkApply) error {
	var ids []int64
	for _, a := range list {
		ids = append(ids, a.cmd.ID)
		if a.done != nil {
			ids = append(ids, a.done.ID)
		}
	}
	rows, err := x.Tx.HcmEvent.Query().Where(hcmevent.TenantID(int64(x.Actor.TenantID)), hcmevent.CommandIDIn(ids...),
		hcmevent.EventCodeIn(linkSubmit, linkApprove, linkReturn, linkWithdraw)).All(x.ctx)
	// 按受理编号归集，查询失败时下面不再解析。
	raw := make(map[int64][]byte, len(rows))
	for _, r := range rows {
		raw[*r.CommandID] = r.Details
	}
	for i := 0; i < len(list) && err == nil; i++ {
		err = list[i].decode(raw)
	}
	return err
}

// decode 每份申请各解一次，待核的没有处理结果。
func (a *linkApply) decode(raw map[int64][]byte) error {
	if err := json.Unmarshal(raw[a.cmd.ID], &a.detail); err != nil || a.done == nil {
		return err
	}
	return json.Unmarshal(raw[a.done.ID], &a.result)
}

// linkAccounts 申请涉及的目标账号和提交人，供办理前按固定顺序加锁。
func linkAccounts(cmd *ent.HcmCommand) ([]uint32, error) {
	var user, first, member uint32
	var epoch int64
	_, err := fmt.Sscanf(cmd.ObjectKey, "account:%d", &user)
	if err == nil {
		_, err = fmt.Sscanf(cmd.ActorKey, "%d/%d/%d", &first, &member, &epoch)
	}
	return []uint32{user, first}, err
}

// linkMoment 页面统一使用带时区的时间。
func linkMoment(t time.Time) string { return t.UTC().Format(time.RFC3339) }
