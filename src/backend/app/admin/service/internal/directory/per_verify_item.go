// 逐项核验在已锁原单内复核经办人、动作和字段用途，并共用同一次命令与审计。
package directory

import (
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// VerifyRights 本次逐项核验的实际人员及独立权限，不接受客户端自报。
type VerifyRights struct {
	Member    int64  // 当前成员
	Binding   int64  // 当前绑定
	Epoch     int64  // 账号代次
	Actor     string // 实际经办自然人
	Authority string // 当前核验授权摘要
	Handle    bool   // 具有核验动作权限
	Original  bool   // 具有身份原件查看资格
	Card      bool   // 具有银行卡原件查看资格
	Meet      bool   // 具有当面核对资格
	Field     bool   // 对当前核验项目有对应字段用途
}

// Rights 复核核验动作与字段用途；当前经办和阶段由调用方在同一锁内核对。
func (x *VerifyWork) Rights(item string) (VerifyRights, error) {
	if x == nil || x.t == nil || x.t.me == nil || x.Doc == nil || item == "" {
		return VerifyRights{}, ErrForbidden
	}
	t := x.t
	r := VerifyRights{Member: int64(t.me.MembershipID), Binding: t.me.BindingID, Epoch: x.Epoch,
		Actor: x.Actor.PersonKey, Authority: x.authority()}
	step := t.verificationStep(x.Doc)
	r.Handle = t.handlerPermit(t.me, "verify", step)
	r.Original = t.verifyFieldPermit(t.me, "identity.photo", "original", step)
	r.Card = t.verifyFieldPermit(t.me, "bank.photo", "original", step)
	r.Meet = t.handlerPermit(t.me, "inPerson", x.Doc.Stage)
	r.Field = t.verifyFieldPermit(t.me, item, verifyItemPurpose(item), step)
	return r, nil
}

// authority 当前经办和授权版本的稳定摘要，同一人同一资格多次核验保持一致。
func (x *VerifyWork) authority() string {
	t := x.t
	return orgDigest("verify", t.Actor.TenantID, t.Actor.BookID, t.me.MembershipID, t.me.BindingID, x.Epoch, t.Guard, t.team.Catalog.Version)
}

// verifyFieldPermit 按当前门店和核验动作复核一个字段用途。
func (t *approvalTicket) verifyFieldPermit(m *scopeproof.Colleague, field, purpose, state string) bool {
	if m == nil || m.Person == "" || t.body.Data == nil || field == "" || purpose == "" {
		return false
	}
	// 字段用途逐项独立核权，不借其他动作或分店拼接。
	q := policy.Request{Tenant: int64(t.Actor.TenantID), Book: t.Actor.BookID, Member: int64(m.MembershipID), At: t.Now,
		Date: t.body.Data.GetArrivalDate(), Menu: "personnel", Action: "verify", State: state, Actor: m.Person,
		Objects: []string{t.body.Object}, Fields: map[string]string{field: purpose}}
	return t.storePermit(m, q, t.body.Store)
}

// verifyItemPurpose 逐项核验沿资料目录的既有用途，不新增用途值。
func verifyItemPurpose(item string) string {
	switch item {
	case "identity.photo", "bank.photo", "registration", "materials":
		return "original"
	default:
		return "read"
	}
}

// VerifyPhotoField 导出既有照片字段映射，供服务层复用同一口径。
func VerifyPhotoField(item string) (per.PhotoField, bool) {
	f, ok := verifyPhotoField(item)
	return f, ok
}

// StartCommand 在同一次核验事务内先取得命令编号，供密封说明和结论共用。
func (x *VerifyWork) StartCommand() (*ent.HcmCommand, error) {
	if x == nil || x.t == nil || x.Doc == nil {
		return nil, ErrForbidden
	}
	return x.t.workSession.record(x.Request, fmt.Sprint(x.Doc.RevisionID), "COMPLETED")
}

// Audit 记录本次核验事件的版本变化和受控回执摘要。
func (x *VerifyWork) Audit(cmd *ent.HcmCommand, before, after int64, receipt map[string]string) error {
	if x == nil || x.t == nil || cmd == nil {
		return ErrForbidden
	}
	event, err := x.t.log(cmd, x.Request.ObjectKey, workLog{Revision: x.t.row.RevisionNo, Before: before, After: after, Receipt: receipt})
	if err != nil {
		return err
	}
	// 与旧核实记录保持同一追溯链，变更写入失败时整笔回滚。
	tx, ctx := x.t.Tx, x.t.ctx
	rows, err := tx.HcmPerReview.Query().Where(hcmperreview.CommandID(cmd.ID), hcmperreview.RevisionID(x.Doc.RevisionID), hcmperreview.Kind("FIELD")).All(ctx)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return ErrConflict
	}
	return x.recordReviewed(cmd, event, rows)
}

// recordReviewed 整批退回沿同一审计事件逐项登记变更。
func (x *VerifyWork) recordReviewed(cmd *ent.HcmCommand, event int64, rows []*ent.HcmPerReview) error {
	var changes []*ent.HcmPerChangeCreate
	for _, row := range rows {
		changes = append(changes, x.t.Tx.HcmPerChange.Create().SetTenantID(row.TenantID).SetBookID(row.BookID).SetRevisionID(row.RevisionID).
			SetCommandID(cmd.ID).SetEventID(event).SetObjectKind("REVIEW").SetObjectID(row.ID).SetObjectVersion(row.Version).SetAfterRef(cmd.ResultRef))
	}
	return x.t.Tx.HcmPerChange.CreateBulk(changes...).Exec(x.t.ctx)
}
