// 名单核证单元测试使用相互匹配的合成凭据，真实办理另由 HTTP 用例覆盖。
package data

import (
	"context"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"time"
)

// rosterOpening28 同一建档修订的复核、雇员、采用组和物理行。
func rosterOpening28(ctx context.Context, c *ent.Client, k NameCommand) {
	sum := k.Set.Basis
	c.HcmPerPerson.UpdateOneID(k.Check.Candidate).SetOriginBookID(5).SetRevisionID(6).SetProofRef(sum).ExecX(ctx)
	proof := c.HcmPerEvidence.Create().SetTenantID(1).SetBookID(5).SetMemberID(8).SetBindingID(8).SetActorKey("auditor").
		SetCommandID(2).SetRevisionID(6).SetEdition(1).SetEventKey("REVIEW").SetBasis([]byte("{}")).SetDigest(sum).SaveX(ctx)
	review := c.HcmPerReview.Create().SetTenantID(1).SetBookID(5).SetRevisionID(6).SetMemberID(7).SetBindingID(7).SetActorKey("maker").
		SetKind("REVIEW").SetObjectKey("opening").SetCommandID(1).SetState("APPROVED").SetGeneration(1).SetBasisDigest(sum).
		SetCheckActorKey("auditor").SetCheckCommandID(2).SetVerdict("APPROVED").SetProofID(proof.ID).SaveX(ctx)
	// 同批同组的已核明细，未把办成状态写入原单。
	group := c.HcmPerGroup.Create().SetTenantID(1).SetBookID(5).SetRevisionID(6).SetCaseID(6).SetGroupKey("opening").SetState("APPLIED").SetBatchID(1).SetDigest(sum).SaveX(ctx)
	item := c.HcmPerItem.Create().SetTenantID(1).SetBookID(5).SetGroupID(group.ID).SetSourceSystem("PER").SetSourceKind("OPENING").
		SetSourceKey("line").SetSourceVersion("1").SetSheetKey("sheet").SetRowNo(1).SetDigest(sum).SetDataRef("ref").SetIssues([]byte("[]")).SaveX(ctx)
	c.HcmPerImportLine.Create().SetTenantID(1).SetBookID(5).SetSourceBookID(5).SetAttemptKey("attempt").SetSubjectKey("subject").SetCompanyKey("company").
		SetGroupID(group.ID).SetBatchID(1).SetItemID(item.ID).SetRowNo(1).SetCaseID(6).SetRevisionID(6).SetReviewID(review.ID).SetState("APPLIED").ExecX(ctx)
	rosterExecution28(ctx, c, group)
}

// rosterExecution28 执行回执和生效来源必须指向同一实际采用组。
func rosterExecution28(ctx context.Context, c *ent.Client, group *ent.HcmPerGroup) {
	result := fmt.Sprintf("group:%d", group.ID)
	doc := c.HcmCase.Create().SetID(6).SetTenantID(1).SetBookID(5).SetBusinessCode("PER").SetCompanyKey("company").SetObjectKey("opening-case").SaveX(ctx)
	run := c.HcmExecution.Create().SetTenantID(1).SetBookID(5).SetRevisionID(6).SetHandlerCode("PER_OPENING").SetInstructionKey("opening-6").
		SetInputDigest(group.Digest).SetEffectKey(doc.ObjectKey).SetResultRef(result).SetInitiatorBindingID(7).SetOwnerMemberID(7).
		SetExecutorKey("auditor").SetState("APPLIED").SetDueAt(time.Now()).SetAttemptNo(1).SaveX(ctx)
	c.HcmPerEffect.Create().SetTenantID(1).SetBookID(5).SetRevisionID(6).SetSourceSystem("PER").SetSourceKind("OPENING").
		SetSourceKey("line").SetSourceVersion("1").SetDigest(group.Digest).SetExecutionID(run.ID).SetResultRef(result).SetAppliedAt(time.Now()).ExecX(ctx)
}
