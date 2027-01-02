// 双签启用日派生独立的名单核对规则，提交后只保留受控原件引用。
package directory

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	fr "go-wind-admin/app/admin/service/internal/data/ent/hcmflowrule"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmpergroup"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"strconv"
	"time"
)

// submitOpening 同号回执在统一命令账中识别，重试不另开待核件。
func (x *openingSession) submitOpening() (*api.OpeningReply, error) {
	// 预览不占号，正式提交须先排除其他公司已发出的同人入职。
	q := data.OpeningFactQuery{Tenant: x.lookup.Tenant, Root: x.frozen.Subject, At: x.Now}
	entries, err := q.OpeningEntries(x.ctx, x.Tx)
	if err != nil {
		return nil, err
	}
	if len(entries) > 0 {
		return nil, roles.ErrConflict
	}
	return x.acceptOpening()
}

// acceptOpening 企业锁内一次完成原单、占号、同名派发和回执。
func (x *openingSession) acceptOpening() (*api.OpeningReply, error) {
	var err error
	if err = x.openingRevision(); err != nil {
		return nil, err
	}
	if err = x.openingDocket(); err != nil {
		return nil, err
	}
	// 未通过原件防重时不登记待核组。
	if err = x.reserveGroup(); err != nil {
		return nil, err
	}
	if err = x.openingBatch(); err != nil {
		return nil, err
	}
	// 同名候选在提交事务内冻结并派核对任务，未出结论前不得启用。
	if err = x.dispatchOpeningNames(); err != nil {
		return nil, err
	}
	_, err = x.log(x.command, x.command.ObjectKey, workLog{After: x.rev.Version, Receipt: x.group.ID})
	return x.replyOpening("PENDING"), err
}

// openingRequest 原命令限定操作人、实名绑定、门店和同一份原请求。
func (x *openingSession) openingRequest(action string) flow.Request {
	q := x.request(action, x.openingAttempt(), "", []any{x.binding, x.store, x.in})
	// 命令按账号、成员及绑定防重，核对明细仍采用自然人回避。
	q.ActorKey, q.ActionCode = x.personnelActor(x.binding), action
	return q
}

// openingPrior 不从业务现状推测原命令结果。
func (x *openingSession) openingPrior(action string) (*api.OpeningReply, error) {
	q := x.openingRequest(action)
	c, err := x.priorRow(q)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if c.RequestDigest != q.Digest {
		return nil, roles.ErrConflict
	}
	return x.openingReplay(c, action)
}

// openingReplay 按正式回执的原修订反查受理组。
func (x *openingSession) openingReplay(c *ent.HcmCommand, action string) (*api.OpeningReply, error) {
	rev, err := strconv.ParseInt(c.ResultRef, 10, 64)
	if err != nil {
		return nil, roles.ErrConflict
	}
	// 原修订必须在当前账套恰好对应一个原组。
	group, err := x.Tx.HcmPerGroup.Query().Where(g.TenantID(x.lookup.Tenant), g.BookID(x.lookup.Book), g.RevisionID(rev)).Only(x.ctx)
	if err != nil {
		return nil, err
	}
	if group.RevisionID == nil || fmt.Sprint(*group.RevisionID) != c.ResultRef {
		return nil, roles.ErrConflict
	}
	x.group = group
	// 退回回查要区分已核明退回与普通受理失败。
	if action == "PER_REVIEW" && group.State == "FAILED" && group.IssueCode != nil && *group.IssueCode == "RETURNED" {
		return x.replyOpening("RETURNED"), nil
	}
	if action == "PER_REVIEW" {
		return x.replyOpening("APPLIED"), nil
	}
	return x.submittedReply(rev)
}

// submittedReply 人组选行的命令使用文件版本，回执必须还原当时的人组版本。
func (x *openingSession) submittedReply(rev int64) (*api.OpeningReply, error) {
	r, err := x.Tx.HcmRevision.Get(x.ctx, rev)
	if err != nil {
		return nil, err
	}
	if json.Unmarshal(r.Payload, &x.frozen) != nil {
		return nil, roles.ErrConflict
	}
	// 原受理门店已由入口核权，跨店单须逐店重核后才可返回旧回执。
	f := x.frozen
	if len(f.Stores) > 0 && !f.covered(x.access.openingStores("enroll_submit"), f.Stores[0]) {
		return nil, roles.ErrForbidden
	}
	return x.replyOpening("PENDING"), nil
}

// openingFlow 原件已由两人核准，按原件版次登记独立核对动作，不能使用入职链。
func (x *openingSession) openingFlow() (int64, error) {
	e, q := x.rule.Enable, x.lookup
	key := "opening-" + fmt.Sprint(e.ID, "-", x.post.OrgID)
	id, err := x.Tx.HcmFlowRule.Query().Where(fr.TenantID(q.Tenant), fr.BookID(q.Book), fr.BusinessCode("PER_REVIEW"), fr.RuleKey(key)).OnlyID(x.ctx)
	if !ent.IsNotFound(err) {
		return id, err
	}
	return x.createOpeningFlow(key)
}

// createOpeningFlow 从双签启用配置固定核对范围和有效期。
func (x *openingSession) createOpeningFlow(key string) (int64, error) {
	e, q := x.rule.Enable, x.lookup
	b, err := x.Tx.HcmPersonBinding.Get(x.ctx, *e.CheckerBindingID)
	if err != nil {
		return 0, err
	}
	// 规则只固定独立资格，核对者由实际办理时逐店查权。
	scope, err := json.Marshal([]string{fmt.Sprint(x.post.OrgID)})
	if err != nil {
		return 0, err
	}
	until := time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)
	if e.ValidUntil != nil {
		until = *e.ValidUntil
	}
	// 冻结发布人与核准时间，不取今日核对者。
	row, err := x.Tx.HcmFlowRule.Create().SetTenantID(q.Tenant).SetBookID(q.Book).SetRuleKey(key).SetRevisionNo(int32(e.RevisionNo)).
		SetCompanyKey(x.post.EmployerKey).SetBusinessCode("PER_REVIEW").SetFormKey("review").SetScopeSpec(scope).SetNodes([]byte(`[{"Code":"review","Mode":"REVIEW","Action":"enroll_check"}]`)).
		SetValidFrom(e.ValidFrom).SetValidUntil(until).SetPublishedAt(*e.DecisionAt).SetPublishedBy(b.UserID).Save(x.ctx)
	if err != nil {
		return 0, err
	}
	return row.ID, nil
}

// openingCase 同内容仍在办或已采用时，由原单唯一约束拦住重复登记。
func (x *openingSession) openingCase() (*ent.HcmCase, error) {
	key, err := x.openingObject()
	if err != nil {
		return nil, err
	}
	q := x.lookup
	return x.Tx.HcmCase.Create().SetTenantID(q.Tenant).SetBookID(q.Book).SetBusinessCode("PER").SetObjectKey(key).
		SetCompanyKey(x.post.EmployerKey).SetCurrentNo(1).Save(x.ctx)
}

// openingObject 每退回一次，同内容可以另立一份原单。采用依据仍按内容唯一，不会重复生效。
func (x *openingSession) openingObject() (string, error) {
	q, key := x.lookup, x.openingCaseKey()
	n, err := x.Tx.HcmPerGroup.Query().Where(g.TenantID(q.Tenant), g.BookID(q.Book), g.GroupKey(x.unit.Key), g.Digest(x.unit.Digest),
		g.State("FAILED"), g.IssueCode("RETURNED")).Count(x.ctx)
	if err != nil || n == 0 {
		return key, err
	}
	return orgDigest(key, n), nil
}

// openingRevision 原单与修订同一事务建立，拒绝从其他审批件取版本。
func (x *openingSession) openingRevision() error {
	rule, err := x.openingFlow()
	if err != nil {
		return err
	}
	q, f := x.lookup, x.frozen
	c, err := x.openingCase()
	if err != nil {
		return err
	}
	snap, err := json.Marshal(f)
	if err != nil {
		return err
	}
	// 核对版号与待核记录一致。
	x.rev, err = x.Tx.HcmRevision.Create().SetTenantID(q.Tenant).SetBookID(q.Book).SetCaseID(c.ID).SetRevisionNo(1).SetOwnerMemberID(int64(f.Member)).SetOwnerBindingID(f.Binding).
		SetSubjectKey(f.Subject).SetFormKey("review").SetFormVersion("1").SetPayload(snap).SetFlowRuleID(rule).SetSnapshot(snap).
		SetSubmittedAt(x.Now).SetSubmitterBindingID(f.Binding).SetAcceptNo(rand.Text()).SetApprovalState("PENDING").SetCurrentStep(1).SetVersion(1).Save(x.ctx)
	if err != nil {
		return err
	}
	return x.recordOpening()
}

// recordOpening 一次提交对应唯一的真实修订。
func (x *openingSession) recordOpening() error {
	var err error
	req := x.openingRequest("PER_SUBMIT")
	req.ObjectKey = fmt.Sprintf("case:%d", x.rev.CaseID)
	x.command, err = x.record(req, fmt.Sprint(x.rev.ID), "ACCEPTED")

	return err
}

// openingUse 密封原件仅供本次核对，过期不得再采用。
func (x *openingSession) openingUse(cmd int64, company string) data.SecretUse {
	due := x.Now.Add(24 * time.Hour)
	return data.SecretUse{Tenant: x.lookup.Tenant, Book: x.lookup.Book, Command: cmd, Case: x.rev.CaseID, Subject: x.frozen.Subject, Company: company, Scope: fmt.Sprintf("opening:%d", x.rev.ID), Due: &due}
}

// openingDocket 主单原件只存资料定位，不把工资写入主单。
func (x *openingSession) openingDocket() error {
	q, r := x.lookup, x.rev
	// 按人组单独封存，单人文件保留原件。
	raw := x.in.Content
	if x.original != nil {
		raw = x.original
	}
	ref, err := x.vault.Write(x.ctx, x.Tx, data.SecretWrite{Use: x.openingUse(x.command.ID, x.post.EmployerKey), Item: "TEMP", Plain: raw})
	if err != nil {
		return err
	}
	x.frozen.Ref = ref
	form, err := json.Marshal(x.frozen)
	if err != nil {
		return err
	}
	// 不进入入职待填阶段。
	return x.Tx.HcmPerDocket.Create().SetTenantID(q.Tenant).SetBookID(q.Book).SetCaseID(r.CaseID).SetRootCaseID(r.CaseID).SetRevisionID(r.ID).SetKind("REVIEW").
		SetSubjectKey(x.frozen.Subject).SetCompanyKey(x.post.EmployerKey).SetOrgID(x.post.OrgID).SetOwnerMember(r.OwnerMemberID).SetOwnerBindingID(x.binding).SetStage("REVIEW").
		SetFillMode("NONE").SetFillEpoch(1).SetAllowedFields([]byte("[]")).SetBasisDigest(x.frozen.Facts).SetForm(form).Exec(x.ctx)
}

// openingBatch 保存原始批、选组和真实受理回执。
func (x *openingSession) openingBatch() error {
	q, f := x.lookup, x.frozen
	b, err := x.Tx.HcmPerBatch.Create().SetTenantID(q.Tenant).SetBookID(q.Book).SetKind("IMPORT").SetOwnerID(int64(f.User)).SetBindingID(f.Binding).SetCommandID(x.command.ID).
		SetScopeDigest(f.Maker).SetSnapshotVersion(x.Guard).SetCriteria([]byte(`{"version":1,"template":"OPENING"}`)).SetDigest(x.unit.Digest).SetState("WAITING").SetCreatedAt(x.Now).SetExpiresAt(x.Now.Add(24 * time.Hour)).Save(x.ctx)
	if err != nil {
		return err
	}
	x.group, err = x.Tx.HcmPerGroup.Create().SetTenantID(q.Tenant).SetBookID(q.Book).SetBatchID(b.ID).SetGroupKey(x.unit.Key).SetDigest(x.unit.Digest).
		SetState("ACCEPTED").SetSelectedAt(x.Now).SetCaseID(x.rev.CaseID).SetRevisionID(x.rev.ID).Save(x.ctx)
	if err != nil {
		return err
	}
	return x.openingLine()
}

// openingLine 本次命令、核对号和物理行不可互换。
func (x *openingSession) openingLine() error {
	q, f := x.lookup, x.frozen
	review, err := x.Tx.HcmPerReview.Create().SetTenantID(q.Tenant).SetBookID(q.Book).SetVersion(x.rev.Version).SetMemberID(int64(f.Member)).SetBindingID(f.Binding).SetActorKey(f.Actor).
		SetCommandID(x.command.ID).SetRevisionID(x.rev.ID).SetKind("REVIEW").SetObjectKey(x.unit.Key).SetBasisDigest(f.Facts).SetGeneration(1).SetState("PENDING").Save(x.ctx)
	if err != nil {
		return err
	}
	x.linkParts()
	for _, y := range x.parts {
		if err = y.saveOpeningLine(review.ID); err != nil {
			return err
		}
	}
	return nil
}

// saveOpeningLine 同一份核对修订的所有业务公司逐行回指。
func (x *openingSession) saveOpeningLine(review int64) error {
	q, f := x.lookup, x.frozen
	item, err := x.Tx.HcmPerItem.Create().SetTenantID(q.Tenant).SetBookID(q.Book).SetGroupID(x.group.ID).SetSourceSystem("PER").SetSourceKind("OPENING").
		SetSourceKey(x.origin).SetSourceVersion("1").SetSheetKey(x.row.Tab).SetRowNo(int32(x.row.Line)).SetDigest(x.row.Sum()).SetIssues([]byte("[]")).SetDataRef(f.Ref.UID).Save(x.ctx)
	if err != nil {
		return err
	}
	// 原行、原号和实际办理账套均从已验签原件取得。
	return x.Tx.HcmPerImportLine.Create().SetTenantID(q.Tenant).SetAttemptKey(f.Attempt).SetSubjectKey(f.Subject).SetCompanyKey(x.post.EmployerKey).
		SetStaffNo(x.row.Values["原工号"]).SetBatchID(x.group.BatchID).SetGroupID(x.group.ID).SetItemID(item.ID).SetRowNo(item.RowNo).SetBookID(q.Book).SetSourceBookID(q.Book).
		SetCommandID(x.command.ID).SetCaseID(x.rev.CaseID).SetRevisionID(x.rev.ID).SetReviewID(review).SetState("PENDING").Exec(x.ctx)
}

// openingClaim 企业和公司原工号对应的来源在待核期间始终占用。
func (x *openingSession) openingClaim() personnelSource {
	return personnelSource{x.workSession, x.rev, "PER", "OPENING", x.origin, "1", x.unit.Digest}
}

// reserveGroup 只为新增公司原号保留，已在职补缺不得重复占号。
func (x *openingSession) reserveGroup() error {
	x.linkParts()
	adopted, err := x.adoptedOrigins()
	if err != nil {
		return err
	}
	active, err := x.activeOwnerCompanies()
	if err != nil {
		return err
	}
	// 逐公司判断是否已有采用来源，再由原单事务占号。
	for _, y := range x.parts {
		if err := x.reservePart(y, adopted, active); err != nil {
			return err
		}
	}
	return nil
}

// reservePart 已采用的来源只在现职补缺时放行，否则登记新在办。
func (x *openingSession) reservePart(y *openingSession, adopted, active map[string]bool) error {
	if adopted[y.origin] {
		if !active[y.post.EmployerKey] {
			return roles.ErrConflict
		}
		return nil
	}
	return y.openingClaim().reserve()
}

// dispatchOpeningNames 按 REVIEW 原单为同名候选建共用核对任务。
func (x *openingSession) dispatchOpeningNames() error {
	q := x.lookup
	doc, err := x.Tx.HcmPerDocket.Query().Where(d.TenantID(q.Tenant), d.BookID(q.Book), d.RevisionID(x.rev.ID), d.Kind("REVIEW")).Only(x.ctx)
	if err != nil {
		return err
	}
	// 本修订保留实际经办身份，接手及同名核对均按整条历史回避。
	actor := flow.Actor{MemberID: x.frozen.Member, BindingID: x.binding, PersonKey: x.frozen.Actor}
	handler := perstore.DocketParticipant{Docket: doc, CommandID: x.command.ID, Actor: actor, Role: "HANDLER"}
	if err = handler.Add(x.ctx, x.Tx); err != nil {
		return err
	}
	// 启用名单核对沿用共用任务表，但核对来源由启用原单的现经办范围决定。
	repo := x.vault
	repo.Reviewers = DispatchOpeningNameReviewers
	return data.DispatchOpeningNames(data.OpeningNameCall{Context: x.ctx, Tx: x.Tx, Repo: repo, Docket: doc, At: x.Now}, x.command.ID)
}
