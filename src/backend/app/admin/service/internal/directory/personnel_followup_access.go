// 交接事项按原单和门店核权：责任人才能办理，查看沿用既有经办与本店查看动作。
package directory

import (
	"context"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// followupPermit 复用的动作名只取既有目录：经办负责交接，店长和审批人只读。
func followupPermit(x *workSession, t *approvalTicket, d *ent.HcmPerDocket, write bool) bool {
	if x.me == nil || x.me.Person == "" || d == nil || d.OrgID == 0 || d.TenantID != int64(x.Actor.TenantID) || d.BookID != x.Actor.BookID {
		return false
	}
	fields, err := perstore.LoadFieldVersions(x.ctx, x.Tx.Client(), d.TenantID, []string{d.CompanyKey})
	if err != nil {
		return false
	}
	fv, ok := fields.Resolve(d.CompanyKey, d.OrgID)
	if !ok {
		return false
	}
	return permitsFollowupAction(x, t, followupRequest(x, t, d, write), fv)
}

// permitsFollowupAction 字段矩阵和目录必须允许同一职责，不按职责重复读库。
func permitsFollowupAction(x *workSession, t *approvalTicket, q policy.Request, fv perstore.FieldVersion) bool {
	write := q.Fields["handover"] == "write"
	// 逐个既有动作按各自职责列核矩阵与授权，不拼接不同动作。
	for _, action := range followupActions(write) {
		if !fv.Matrix.Allows(action, "handover", write) {
			continue
		}
		q.Action = action
		if policy.Allows(q, followupGrants(x, t, q, action)) {
			return true
		}
	}
	return false
}

// followupActions 办理只用经办动作，查看同时允许本店负责人和审批人。
func followupActions(write bool) []string {
	if write {
		return []string{"handle"}
	}
	return []string{"handle", "storeView", "approvalView"}
}

// followupRequest 只用服务端核定的身份、门店和业务日构造判定请求。
func followupRequest(x *workSession, t *approvalTicket, d *ent.HcmPerDocket, write bool) policy.Request {
	use := "read"
	if write {
		use = "write"
	}
	// 目录对象取原单冰冻对象，缺失时退回当前门店。
	object := t.body.Object
	if object == "" {
		object = fmt.Sprint(d.OrgID)
	}
	day := x.Now.UTC().Format(time.DateOnly)
	if loc, err := time.LoadLocation(x.team.Book.TimeZone); err == nil {
		day = x.Now.In(loc).Format(time.DateOnly)
	}
	return policy.Request{Tenant: int64(x.Actor.TenantID), Book: x.Actor.BookID, Member: int64(x.me.MembershipID), At: x.Now,
		Date: day, Menu: "personnel", Action: "handle", State: followupState(t, d), Fields: map[string]string{"handover": use},
		Objects: []string{object}, Actor: x.me.Person}
}

// followupGrants 只提取同店、同动作且无流程条件的单份来源，禁止拼接。
func followupGrants(x *workSession, t *approvalTicket, q policy.Request, action string) []policy.Grant {
	items, object := personnelItems(x.team.Catalog), q.Objects[0]
	// 门店键以原单冻结门店为准，缺省时才用目录对象名。
	store := t.body.Store
	if store == "" {
		store = object
	}
	var grants []policy.Grant
	for _, row := range x.me.Rows {
		// 其他动作、对象、门店或带工资组限定的行不参与本次授权。
		it, ok := items[row.ItemID]
		if !ok || it.Action != action || row.ObjectID != object || row.Kind != "STORE" || row.Key != store || row.Group != "" {
			continue
		}
		// 只有无流程节点限制的同动作资料才能用于交接办理。
		if p, err := scopecatalog.NormalizeProfile(it.Profile); err == nil && p.Flow == "" && p.Node == "" {
			grants = append(grants, approvalGrant(q, p, row))
		}
	}
	return grants
}

// followupState 按原单类型与办理阶段给出既有目录状态，不用请求自报。
func followupState(t *approvalTicket, d *ent.HcmPerDocket) string {
	switch {
	case t.row.FormKey == "exit" || d.Kind == "EXIT":
		return "EXIT"
	case d.Stage == "ARRIVAL":
		return "ARRIVAL"
	case d.Stage == "APPLIED" || d.Stage == "COMPLETED" || d.Stage == "CANCELLED" || d.Stage == "TERMINATED":
		return "COMPLETED"
	default:
		return "ACTIVE"
	}
}

// followupDocketOwner 读取当前办理稿责任人成员、绑定及绑定上的自然人。
func followupDocketOwner(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (data.FollowupOwner, error) {
	if d.OwnerMember <= 0 || d.OwnerBindingID <= 0 {
		return data.FollowupOwner{}, roles.ErrForbidden
	}
	binding, err := tx.HcmPersonBinding.Query().Where(hcmpersonbinding.ID(d.OwnerBindingID), hcmpersonbinding.PersonKeyNEQ("")).Only(ctx)
	if err != nil || binding.PersonKey == "" {
		return data.FollowupOwner{}, roles.ErrForbidden
	}
	return data.FollowupOwner{Member: d.OwnerMember, Binding: binding.ID, Key: binding.PersonKey}, nil
}

// followupActorMatches 当前会话须保持责任成员和绑定，自然人按核准归并根核对。
func followupActorMatches(x *workSession, owner data.FollowupOwner, aliases map[string]string) bool {
	return x.me != nil && x.me.Person != "" && owner.Binding > 0 &&
		int64(x.me.MembershipID) == owner.Member && x.me.BindingID == owner.Binding && followupSamePerson(x.me.Person, owner.Key, aliases)
}

// followupSamePerson 只用有效归并根认定同一自然人，断链或成环不得放行。
func followupSamePerson(actor, owner string, aliases map[string]string) bool {
	actorRoot := perstore.PolicyPerson(actor, aliases)
	ownerRoot := perstore.PolicyPerson(owner, aliases)
	return actorRoot != "" && ownerRoot != "" && actorRoot == ownerRoot
}

// followupDay 只把持久当地日投影成页面日期。
func followupDay(row *ent.HcmPerFollowup) string {
	if row.FromDay == nil {
		return ""
	}
	return row.FromDay.Format(time.DateOnly)
}

// followupPeriod 复用逐日事项的稳定期间键。
func followupPeriod(row *ent.HcmPerFollowup) string {
	if row.FromDay == nil {
		return "NONE"
	}
	return row.FromDay.Format("D20060102")
}

// followupRef 把当前行转换为受控前件。
func followupRef(row *ent.HcmPerFollowup) perstore.FollowupItemRef {
	return perstore.FollowupItemRef{Item: row.ItemKey, Period: followupPeriod(row), ID: row.ID, Edition: row.Edition, Version: row.Version}
}

// followupID 缺少可选外键时返回零值。
func followupID(id *int64) int64 {
	if id == nil {
		return 0
	}
	return *id
}
