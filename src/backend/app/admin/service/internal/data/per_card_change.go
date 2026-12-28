// 换卡提交只建立独立核对修订，采用留到另一位 HR 实际看过原照之后。
package data

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// CardRevision 一次换卡提交的受控输入，卡号与原因只保留密封引用。
type CardRevision struct {
	Tenant     int64            // 企业
	Book       int64            // 原账套
	Command    int64            // 本次命令
	Person     int64            // 永久档案
	Subject    string           // 已核本人
	Employment int64            // 兼容原照对应的在职工作
	Company    string           // 主职公司
	Org        int64            // 主职门店
	Member     uint32           // 当前经办成员
	Binding    int64            // 经办绑定
	ActorKey   string           // 经办自然人
	Card       SecretRef        // 已密封整卡
	Reason     SecretRef        // 已密封原因
	Basis      string           // 本次范围摘要
	ScopeBasis string           // 提交时范围摘要
	Profile    string           // 提交时整卡摘要
	Works      []int64          // 提交时全部在职工作
	Name       string           // 提交时已核姓名
	Submitter  per.ProfileGrant // 提交人完整授权
	Photo      int64            // 本人原件
	Edition    int64            // 原件版本
	At         time.Time        // 锁内时刻
}

// CreateCardRevision 原单、首修订、办理记录和唯一待核行在同一事务建立。
func CreateCardRevision(ctx context.Context, tx *ent.Tx, in CardRevision) (*ent.HcmPerReview, error) {
	if !in.valid() || tx == nil {
		return nil, roles.ErrInvalid
	}
	// 原单与修订同笔落库，延后外键只在事务末校验。
	row, err := tx.HcmCase.Create().SetTenantID(in.Tenant).SetBookID(in.Book).SetBusinessCode("PER").
		SetObjectKey(rand.Text()).SetCompanyKey(in.Company).Save(ctx)
	if err != nil {
		return nil, err
	}
	rev, err := in.installRevision(ctx, tx, row.ID)
	if err != nil {
		return nil, err
	}
	// 原单、参与人和排他占用在同一事务内建立。
	if err = in.installDocket(ctx, tx, row.ID, rev.ID); err != nil {
		return nil, err
	}
	return in.newReview(ctx, tx, rev.ID)
}

// valid 换卡必须同时具备本人、公司、经办、冻结范围摘要和两份密封引用。
func (in CardRevision) valid() bool {
	return in.basic() && in.identity() && in.frozen()
}

// basic 原单、人员、公司和命令必须齐备。
func (in CardRevision) basic() bool {
	return in.Tenant > 0 && in.Book > 0 && in.Command > 0 && in.Person > 0 && in.Subject != "" && in.Company != ""
}

// identity 经办、密封引用和锁内时刻不能缺失。
func (in CardRevision) identity() bool {
	return in.Member > 0 && in.Binding > 0 && in.ActorKey != "" && in.Card.ID > 0 && in.Reason.ID > 0 && !in.At.IsZero()
}

// frozen 提交时内容摘要、工作集、姓名和提交人须一并冻结。
func (in CardRevision) frozen() bool {
	return digestOK(in.Basis) && digestOK(in.ScopeBasis) && digestOK(in.Profile) && len(in.Works) > 0 &&
		in.Name != "" && in.Submitter.Action != "" && in.Photo > 0 && in.Edition > 0
}

// newReview 首代待核行引用本次修订，版本与摘要由提交时冻结。
func (in CardRevision) newReview(ctx context.Context, tx *ent.Tx, revision int64) (*ent.HcmPerReview, error) {
	return tx.HcmPerReview.Create().SetTenantID(in.Tenant).SetBookID(in.Book).SetRevisionID(revision).SetKind("CARD").
		SetObjectKey(fmt.Sprintf("card:%d", in.Person)).SetMemberID(int64(in.Member)).SetBindingID(in.Binding).SetActorKey(in.ActorKey).
		SetCommandID(in.Command).SetGeneration(1).SetState("PENDING").SetBasisDigest(in.Basis).SetSetDigest(in.Basis).Save(ctx)
}

// installRevision 修订正文只保存定位和摘要，不复制卡号或原因原文。
func (in CardRevision) installRevision(ctx context.Context, tx *ent.Tx, caseID int64) (*ent.HcmRevision, error) {
	body, err := json.Marshal(map[string]any{"field": "CARD", "card": in.Card.UID, "reason": in.Reason.UID,
		"basis": in.Basis, "scope_basis": in.ScopeBasis, "profile": in.Profile, "works": in.Works, "name": in.Name, "subject": in.Subject,
		"submitter": in.Submitter, "photo": in.Photo, "edition": in.Edition})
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
	// 原单只引用本修订和本次范围摘要。
	row, err := tx.HcmPerDocket.Create().SetTenantID(in.Tenant).SetBookID(in.Book).SetCaseID(caseID).SetRootCaseID(caseID).
		SetRevisionID(revisionID).SetKind("CARD").SetSubjectKey(in.Subject).SetCompanyKey(in.Company).SetOrgID(in.Org).
		SetPersonID(in.Person).SetEmploymentID(in.Employment).SetOwnerMember(int64(in.Member)).SetOwnerBindingID(in.Binding).SetStage("CARD").
		SetFillMode("NONE").SetFillEpoch(1).SetAllowedFields([]byte("[]")).SetBasisDigest(in.Basis).SetForm(form).Save(ctx)
	if err != nil {
		return err
	}
	// 同一主体同一企业只允许一条在办换卡。
	if err = reserveCard(ctx, tx, row); err != nil {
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

// ErrCardChecker 无独立合格来源时整笔提交回滚。
var ErrCardChecker = errors.New("没有合格的核对人")

// IssueCardPool 待核行下发前为每条来源建立独立池行，任何一行失败整笔回滚。
func IssueCardPool(ctx context.Context, tx *ent.Tx, row *ent.HcmPerReview, sources []CardSource) error {
	if tx == nil || row == nil || row.Kind != "CARD" || row.Generation <= 0 {
		return roles.ErrInvalid
	}
	// 最终按原单历任和真实别名过滤后仍必须有人可办理。
	if len(sources) == 0 {
		return ErrCardChecker
	}
	for _, s := range sources {
		if err := issueCardSource(ctx, tx, row, s); err != nil {
			return err
		}
	}
	return nil
}

// issueCardSource 一条来源一行，委托人只在代办时填写。
func issueCardSource(ctx context.Context, tx *ent.Tx, row *ent.HcmPerReview, s CardSource) error {
	if s.Member <= 0 || s.Binding <= 0 || s.Actor == "" || s.Source == "" || !digestOK(s.Basis) {
		return roles.ErrInvalid
	}
	// 来源摘要与代次一起冻结，回读时逐项比对。
	b := tx.HcmPerTaskPool.Create().SetTenantID(row.TenantID).SetBookID(row.BookID).SetReviewID(row.ID).
		SetGeneration(row.Generation).SetMemberID(s.Member).SetBindingID(s.Binding).SetActorKey(s.Actor).
		SetSourceKey(s.Source).SetBasisDigest(s.Basis)
	if s.Principal != "" {
		b.SetPrincipalKey(s.Principal)
	}
	return b.Exec(ctx)
}

// CardClose 退回只结束指定版本和代次的待核行。
type CardClose struct {
	Pool       *ent.HcmPerTaskPool // 本次退回的真实来源
	Command    int64               // 退回命令
	Proof      int64               // 退回证据
	Reason     int64               // 本代密封退回原因
	ID         int64               // 待核行
	Expected   int64               // 回执版本
	Generation int32               // 本次代次
	At         time.Time           // 锁内时刻
}

// CloseCardReview 退回只结束本代核对，原卡与其他来源均不改动。
func CloseCardReview(ctx context.Context, tx *ent.Tx, k CardClose) error {
	if tx == nil || k.ID <= 0 || k.Expected <= 0 || k.Generation <= 0 || k.At.IsZero() || k.Pool == nil || k.Proof <= 0 || k.Reason <= 0 || k.Command <= 0 {
		return roles.ErrInvalid
	}
	p := k.Pool
	if p.ReviewID == nil || *p.ReviewID != k.ID || p.Generation != k.Generation || p.ClosedAt != nil {
		return roles.ErrConflict
	}
	// 退回不代表已核看，单独记录结论、来源和核对人实际身份。
	n, err := tx.HcmPerReview.Update().Where(r.ID(k.ID), r.TenantID(p.TenantID), r.BookID(p.BookID), r.Kind("CARD"), r.State("PENDING"), r.Generation(k.Generation), r.Version(k.Expected)).
		SetReasonRef(k.Reason).SetProofID(k.Proof).SetSourceKey(p.SourceKey).SetVerdict("RETURNED").
		SetCheckMemberID(p.MemberID).SetCheckBindingID(p.BindingID).SetCheckActorKey(p.ActorKey).SetNillableCheckPrincipalKey(p.PrincipalKey).SetCheckCommandID(k.Command).
		SetState("RETURNED").SetDecidedAt(k.At).SetUpdatedAt(k.At).AddVersion(1).Save(ctx)
	if err == nil && n != 1 {
		return roles.ErrConflict
	}
	return err
}

// ReleaseCardDocket 换卡终结必须精确释放原修订占用，缺原单也应回滚。
func ReleaseCardDocket(ctx context.Context, tx *ent.Tx, row *ent.HcmPerReview, at time.Time) error {
	if tx == nil || row == nil || row.Kind != "CARD" || at.IsZero() {
		return roles.ErrInvalid
	}
	doc, err := tx.HcmPerDocket.Query().Where(d.TenantID(row.TenantID), d.BookID(row.BookID), d.RevisionID(row.RevisionID), d.Kind("CARD")).Only(ctx)
	if ent.IsNotFound(err) {
		return roles.ErrConflict
	}
	if err != nil {
		return err
	}
	return closeCardExclusion(ctx, tx, doc, at)
}

// CloseCardPool 退回后关闭本代全部来源，历史核看日志保留。
func CloseCardPool(ctx context.Context, tx *ent.Tx, row *ent.HcmPerReview, at time.Time) error {
	return ReviewClaim{ID: row.ID, Book: row.BookID, Generation: row.Generation}.CloseReviewPool(ctx, tx, row.TenantID, at)
}

// reserveCard 两种送核入口都在当前修订占位前复核同人全部在办事项，排除原单自身。
func reserveCard(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket) error {
	if err := perstore.CheckDocket(ctx, tx, doc, "SUBMIT"); err != nil {
		if errors.Is(err, flow.ErrConflict) {
			return roles.ErrConflict
		}
		return err
	}
	return perstore.ReserveDocket(ctx, tx, doc)
}
