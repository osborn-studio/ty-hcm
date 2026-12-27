// 换卡提交只建立独立核对修订，采用留到另一位 HR 实际看过原照之后。
package data

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// CardRevision 一次换卡提交的受控输入，卡号与原因只保留密封引用。
type CardRevision struct {
	Tenant   int64     // 企业
	Book     int64     // 原账套
	Command  int64     // 本次命令
	Person   int64     // 永久档案
	Subject  string    // 已核本人
	Company  string    // 主职公司
	Org      int64     // 主职门店
	Member   uint32    // 当前经办成员
	Binding  int64     // 经办绑定
	ActorKey string    // 经办自然人
	Card     SecretRef // 已密封整卡
	Reason   SecretRef // 已密封原因
	Basis    string    // 本次范围摘要
	At       time.Time // 锁内时刻
}

// CreateCardRevision 原单、首修订、办理记录和唯一待核行在同一事务建立。
func CreateCardRevision(ctx context.Context, tx *ent.Tx, in CardRevision) (*ent.HcmPerReview, error) {
	if !in.valid() || tx == nil {
		return nil, roles.ErrInvalid
	}
	row, err := tx.HcmCase.Create().SetTenantID(in.Tenant).SetBookID(in.Book).SetBusinessCode("PER").
		SetObjectKey(rand.Text()).SetCompanyKey(in.Company).Save(ctx)
	if err != nil {
		return nil, err
	}
	rev, err := in.installRevision(ctx, tx, row.ID)
	if err != nil {
		return nil, err
	}
	if err = in.installDocket(ctx, tx, row.ID, rev.ID); err != nil {
		return nil, err
	}
	return tx.HcmPerReview.Create().SetTenantID(in.Tenant).SetBookID(in.Book).SetRevisionID(rev.ID).SetKind("CARD").
		SetObjectKey(fmt.Sprintf("card:%d", in.Person)).SetMemberID(int64(in.Member)).SetBindingID(in.Binding).SetActorKey(in.ActorKey).
		SetCommandID(in.Command).SetGeneration(1).SetState("PENDING").SetBasisDigest(in.Basis).SetSetDigest(in.Basis).Save(ctx)
}

// valid 换卡必须同时具备本人、公司、经办和两份密封引用。
func (in CardRevision) valid() bool {
	return in.Tenant > 0 && in.Book > 0 && in.Command > 0 && in.Person > 0 && in.Subject != "" && in.Company != "" &&
		in.Member > 0 && in.Binding > 0 && in.ActorKey != "" && in.Card.ID > 0 && in.Reason.ID > 0 && digestOK(in.Basis) && !in.At.IsZero()
}

// installRevision 修订正文只保存定位和摘要，不复制卡号或原因原文。
func (in CardRevision) installRevision(ctx context.Context, tx *ent.Tx, caseID int64) (*ent.HcmRevision, error) {
	body, err := json.Marshal(map[string]string{"field": "CARD", "card": in.Card.UID, "reason": in.Reason.UID, "basis": in.Basis})
	if err != nil {
		return nil, err
	}
	return tx.HcmRevision.Create().SetTenantID(in.Tenant).SetBookID(in.Book).SetCaseID(caseID).SetRevisionNo(1).
		SetOwnerMemberID(int64(in.Member)).SetOwnerBindingID(in.Binding).SetFormKey("card").SetFormVersion("1").
		SetSubjectKey(in.Subject).SetPayload(body).SetApprovalState("DRAFT").Save(ctx)
}

// installDocket 换卡原单占用同一主体事项，并记录当前经办参与。
func (in CardRevision) installDocket(ctx context.Context, tx *ent.Tx, caseID, revisionID int64) error {
	form, err := json.Marshal(map[string]string{"field": "CARD", "card": in.Card.UID, "basis": in.Basis})
	if err != nil {
		return err
	}
	row, err := tx.HcmPerDocket.Create().SetTenantID(in.Tenant).SetBookID(in.Book).SetCaseID(caseID).SetRootCaseID(caseID).
		SetRevisionID(revisionID).SetKind("CARD").SetSubjectKey(in.Subject).SetCompanyKey(in.Company).SetOrgID(in.Org).
		SetPersonID(in.Person).SetOwnerMember(int64(in.Member)).SetOwnerBindingID(in.Binding).SetStage("CARD").
		SetFillMode("NONE").SetFillEpoch(1).SetAllowedFields([]byte("[]")).SetBasisDigest(in.Basis).SetForm(form).Save(ctx)
	if err != nil {
		return err
	}
	if err = perstore.ReserveDocket(ctx, tx, row); err != nil {
		return err
	}
	party := perstore.DocketParticipant{Docket: row, CommandID: in.Command, Role: "HANDLER",
		Actor: flow.Actor{MemberID: in.Member, BindingID: in.Binding, PersonKey: in.ActorKey}}
	return party.Add(ctx, tx)
}

// CardSource 一条经回避筛选的核对来源，入池后即本次唯一可用的授权依据。
type CardSource struct {
	Member    int64  // 成员
	Binding   int64  // 绑定
	Actor     string // 自然人
	Source    string // 授权摘要
	Basis     string // 本次核对依据
	Principal string // 委托人
}

// IssueCardPool 待核行下发前为每条来源建立独立池行，任何一行失败整笔回滚。
func IssueCardPool(ctx context.Context, tx *ent.Tx, row *ent.HcmPerReview, sources []CardSource) error {
	if tx == nil || row == nil || row.Kind != "CARD" || row.Generation <= 0 {
		return roles.ErrInvalid
	}
	for _, s := range sources {
		if s.Member <= 0 || s.Binding <= 0 || s.Actor == "" || s.Source == "" || !digestOK(s.Basis) {
			return roles.ErrInvalid
		}
		b := tx.HcmPerTaskPool.Create().SetTenantID(row.TenantID).SetBookID(row.BookID).SetReviewID(row.ID).
			SetGeneration(row.Generation).SetMemberID(s.Member).SetBindingID(s.Binding).SetActorKey(s.Actor).
			SetSourceKey(s.Source).SetBasisDigest(s.Basis)
		if s.Principal != "" {
			b.SetPrincipalKey(s.Principal)
		}
		if err := b.Exec(ctx); err != nil {
			return err
		}
	}
	return nil
}

// CloseCardReview 退回只结束本代核对，原卡与其他来源均不改动。
func CloseCardReview(ctx context.Context, tx *ent.Tx, id, expected int64, generation int32, at time.Time) error {
	if tx == nil || id <= 0 || expected <= 0 || generation <= 0 || at.IsZero() {
		return roles.ErrInvalid
	}
	n, err := tx.HcmPerReview.Update().Where(r.ID(id), r.Kind("CARD"), r.State("PENDING"), r.Generation(generation), r.Version(expected)).
		SetState("RETURNED").SetDecidedAt(at).SetUpdatedAt(at).AddVersion(1).Save(ctx)
	if err == nil && n != 1 {
		return roles.ErrConflict
	}
	return err
}

// CloseCardPool 退回后关闭本代全部来源，历史核看日志保留。
func CloseCardPool(ctx context.Context, tx *ent.Tx, row *ent.HcmPerReview, at time.Time) error {
	return ReviewClaim{ID: row.ID, Book: row.BookID, Generation: row.Generation}.CloseReviewPool(ctx, tx, row.TenantID, at)
}
