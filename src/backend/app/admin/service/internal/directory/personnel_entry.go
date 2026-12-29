// 原单与修订在同一事务内建立，预留段号不占用正式号码。
package directory

import (
	"crypto/rand"
	"encoding/json"
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// entryPayload 只保留来源、经办原人及可编辑业务字段。
type entryPayload struct {
	Pair           *recordBasis                 `json:",omitempty"` // 直接选择的合拆双方和全体工作范围
	RelationExempt *relationExemption           `json:",omitempty"` // 本次申请的免占范围和原因
	RelationRanges []relationRange              `json:",omitempty"` // 按工作及岗位逐段冻结授权范围
	AssignmentDept string                       `json:",omitempty"` // 兼岗或支援申请中由经办人选定的接收部门
	Selection      *moveSelection               `json:",omitempty"` // 新办调动的选择和待核状态
	Issued         *issuedEntry                 `json:",omitempty"` // 正式登记单的发单与职责引用
	IssuedExit     string                       `json:",omitempty"` // 工作直接发起的密封受理摘要，历史核准件没有此标记。
	Payroll        *movePayroll                 `json:",omitempty"` // 调动原件只保存核准组合与密文引用
	ExitItemsFrom  int64                        `json:",omitempty"` // 恢复后沿用首次确认的交接修订。
	Replacement    *replacementLink             `json:",omitempty"` // 独立申请锁定的原单及核实凭据。
	ExitLink       *exitLink                    `json:",omitempty"` // 关联离职冻结的原截止和新安排。
	History        *historyBasis                `json:",omitempty"` // 核准历史的原始依据和组摘要
	Handover       bool                         `json:",omitempty"` // 单店交接草稿需双侧经办重新承接
	TransferFrom   *api.PersonnelAssignmentView `json:",omitempty"` // 转出事实
	TransferTo     *api.PersonnelAssignmentView `json:",omitempty"` // 接收事实
	Term           *perstore.TermProof          `json:",omitempty"` // 异动固定资料，入职时省略
	Owner          string                       // 原经办人稳定键
	DateTrial      string                       `json:",omitempty"` // 关联改期拟调整的试用末日
	PriorTrial     string                       `json:",omitempty"` // 当次改期前的试用末日
	DateVisit      *dateVisit                   `json:",omitempty"` // 仅实际到岗改期冻结本次亲验签署
	Profile        *profilePayload              `json:",omitempty"` // 姓名或证件的独立更正
	// 原始受理的业务身份。
	Store   string                  // 核准门店
	Object  string                  // 目录对象
	Key     string                  // 来源行
	Version string                  // 来源版本
	Digest  string                  // 原件摘要
	Segment string                  // 预留段号
	Data    *api.PersonnelDraftData // 已核准可编辑字段
}

// writeEntry 按固定动作分派，未开放招聘录用转入。
func (e *entrySession) writeEntry(action string) (*api.PersonnelDraftReply, error) {
	if action == "UPLOAD" {
		return e.attachEntry()
	}
	if action == "SAVE" || action == "VOID" {
		return e.editEntry(action)
	}
	if action != "CREATE" || e.input.Origin != "MANUAL" || !validKey(e.input.RequestId) {
		return nil, roles.ErrInvalid
	}
	return e.createEntry()
}

// createEntry 仅建立草稿，待办由后续独立送审创建。
func (e *entrySession) createEntry() (*api.PersonnelDraftReply, error) {
	a, q := e.access.q, e.input
	record, err := e.Tx.HcmCase.Create().SetTenantID(a.Tenant).SetBookID(a.Book).SetBusinessCode("PER").
		SetObjectKey(rand.Text()).SetCompanyKey(e.company).Save(e.ctx)
	if err != nil {
		return nil, err
	}
	// 草稿建立时即固定预留段号，后续更新不变。
	p := entryPayload{Owner: a.Actor, Store: e.store, Object: q.ObjectId, Key: q.SourceKey, Version: q.SourceVersion, Digest: e.digest,
		Segment: rand.Text(), Data: &api.PersonnelDraftData{}}
	if err := e.patchEntry(p.Data); err != nil {
		return nil, err
	}
	return e.initialRevision(record.ID, p)
}

// initialRevision 在同一原单内冻结首版的来源标识与预留段号。
func (e *entrySession) initialRevision(caseID int64, p entryPayload) (*api.PersonnelDraftReply, error) {
	a := e.access.q
	data, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	// 首版仅记录受控字段，不设送审快照或生效时间。
	row, err := e.Tx.HcmRevision.Create().SetTenantID(a.Tenant).SetBookID(a.Book).SetCaseID(caseID).
		SetRevisionNo(1).SetOwnerMemberID(a.Member).SetOwnerBindingID(e.owner.BindingID).SetFormKey(p.form()).
		SetFormVersion("1").SetSubjectKey(e.store).SetPayload(data).SetApprovalState("DRAFT").Save(e.ctx)
	if err != nil {
		return nil, err
	}
	return p.reply(row), nil
}

// reply 数据库标识与版本仅以文本传输。
func (p entryPayload) reply(row *ent.HcmRevision) *api.PersonnelDraftReply {
	return &api.PersonnelDraftReply{CaseId: fmt.Sprint(row.CaseID), RevisionId: fmt.Sprint(row.ID), RevisionNo: fmt.Sprint(row.RevisionNo),
		Version: fmt.Sprint(row.Version), State: row.ApprovalState, SegmentNo: p.Segment, ObjectId: p.Object,
		SourceKey: p.Key, SourceVersion: p.Version, Data: p.Data, Missing: entryMissing(p.Data)}
}
