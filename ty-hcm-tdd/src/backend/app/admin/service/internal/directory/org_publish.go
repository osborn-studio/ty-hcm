// 将审批依据、原树投影、范围变动和审计放在同一事务。
package directory

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"go-wind-admin/app/admin/service/internal/orgclock"
	"go-wind-admin/app/admin/service/internal/orgperiod"
	"go-wind-admin/app/admin/service/internal/orgscope"
	"strings"
)

// orgEvidence 原件按批准号归档，超长证据以可复核摘要入库，不截断多字节文本。
func orgEvidence(parts ...string) string {
	value := strings.Join(parts, " / ")
	if orgText(value) {
		return value
	}
	return "sha256:" + orgDigest(parts)
}

// publish 审批号绑定唯一修订，预演也实际检查所有数据库约束。
func (x *orgRequest) publish(ctx context.Context, p orgPermit) error {
	return x.publishEvidence(ctx, orgEvidence(p.Applicant, p.Approver, p.Evidence, x.review.Approval.Reason))
}

// publishEvidence 仅在独立校验政策或外部核准后写入同一个组织版本事务。
func (x *orgRequest) publishEvidence(ctx context.Context, evidence string) error {
	if err := x.archive(ctx); err != nil {
		return err
	}
	a := x.review.Approval
	if !orgText(evidence) {
		return ErrConflict
	}
	// 分开保存生效时刻与实际应用时刻，保留到期队列。
	row := x.version(x.next).SetApprovalID(a.ApprovalId).SetEffectiveAt(x.effective).SetEvidence(evidence)
	if !x.review.Scheduled {
		row.SetAppliedAt(x.Now)
	}
	if err := row.Exec(ctx); err != nil {
		return err
	}
	return x.closeScopes(ctx)
}

// closeScopes 由组织的原分支计算范围，不新授任何权限。
func (x *orgRequest) closeScopes(ctx context.Context) error {
	change := orgscope.Change{TenantID: x.Actor.TenantID, At: x.effective, IDs: x.affected}
	count, err := orgscope.Close(ctx, x.Tx, change)
	if err != nil {
		return err
	}
	return x.logOrg(ctx, count)
}

// archive 首次接入时批量填入原历史，以后只允许关闭尚未截止的原版本。
func (x *orgRequest) archive(ctx context.Context) error {
	if len(x.used) == 0 {
		return x.baseline(ctx)
	}
	if x.previous.ID == 0 {
		return nil
	}
	n, err := x.Tx.HcmOrgVersion.Update().Where(hcmorgversion.TenantID(int64(x.Actor.TenantID)), hcmorgversion.ID(x.previous.Version), hcmorgversion.ValidUntilIsNil()).SetValidUntil(orgDate(x.next.From)).Save(ctx)
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrConflict
	}
	return nil
}

// baseline 首次改隶时已补写被替换版本的截止日，新修订单独入库。
func (x *orgRequest) baseline(ctx context.Context) error {
	at, err := orgclock.Start(x.source.BaselineOn, x.zone)
	if err != nil {
		return ErrConflict
	}
	evidence := orgEvidence(x.source.Reviewer, x.source.Evidence)
	if !orgText(evidence) {
		return ErrConflict
	}
	// 先就地构建全部新增行，在循环外一次写入。
	items := make([]*ent.HcmOrgVersionCreate, 0, len(x.rows)-1)
	for _, n := range x.rows[:len(x.rows)-1] {
		r := x.version(n).SetApprovalID(fmt.Sprintf("baseline-%d", n.ID)).SetEvidence(evidence).SetEffectiveAt(at).SetAppliedAt(x.Now)
		if n.Until != "" {
			r.SetValidUntil(orgDate(n.Until))
		}
		items = append(items, r)
	}
	return x.Tx.HcmOrgVersion.CreateBulk(items...).Exec(ctx)
}

// version 受理人及企业编号来自服务端鉴权。
func (x *orgRequest) version(n orgperiod.Node) *ent.HcmOrgVersionCreate {
	return x.Tx.HcmOrgVersion.Create().SetTenantID(int64(x.Actor.TenantID)).SetActorID(int64(x.Actor.UserID)).
		SetOrgID(int64(n.ID)).SetNillableParentID(orgNumber(n.ParentID)).SetNillableLeaderID(orgNumber(n.LeaderID)).
		SetNillableMergeID(orgNumber(n.MergeID)).SetBrand(n.Brand).SetKind(n.Kind).SetStatus(n.Status).
		SetName(n.Name).SetCode(n.Code).SetValidFrom(orgDate(n.From))
}

// orgNumber 未设置的组织关系不创建虚构主键。
func orgNumber(id uint32) *int64 {
	if id == 0 {
		return nil
	}
	key := int64(id)
	return &key
}

// logOrg 保留操作、影响范围和材料摘要，敏感核准原文不写日志。
func (x *orgRequest) logOrg(ctx context.Context, closed int) error {
	if err := x.Tx.HcmTenantGuard.UpdateOneID(int64(x.Actor.TenantID)).AddVersion(1).Exec(ctx); err != nil {
		return err
	}
	row, err := x.cmd.audit(ctx, x.Tx, x.next.ID)
	if err != nil {
		return err
	}
	x.receipt = receipt(row)
	// 事件只记录可核验的元数据，禁止把人员和核算资料写入。
	details, err := json.Marshal(map[string]any{"approval": x.input.ApprovalId, "proof": x.proof, "effective": x.review.EffectiveAt, "action": x.review.Approval.Action, "closed": closed, "scheduled": x.review.Scheduled})
	if err != nil {
		return err
	}
	return x.Tx.HcmEvent.Create().SetTenantID(int64(x.Actor.TenantID)).SetBookID(x.Actor.BookID).
		SetActorKey(fmt.Sprintf("account:%d", x.Actor.UserID)).SetTraceID(rand.Text()).SetEventCode(x.orgEvent()).
		SetObjectKey(fmt.Sprintf("org:%d", x.next.ID)).SetNewVersion(x.Guard + 1).SetOutcome("COMPLETED").SetDetails(details).Exec(ctx)
}

// orgEvent 政策直存与流程审批分别记账。
func (x *orgRequest) orgEvent() string {
	if x.intent != nil {
		return "ORG_POLICY_APPLIED"
	}
	return "ORG_APPROVED"
}
