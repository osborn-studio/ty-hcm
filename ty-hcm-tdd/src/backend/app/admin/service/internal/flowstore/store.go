// Package flowstore 在外层已核权、加锁的事务中持久化 flow 执行指令。
package flowstore

import (
	"context"
	"encoding/hex"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/flow"
)

// NewExecution 是一条已获批执行指令的完整创建依据。
type NewExecution struct {
	RevisionID         int64          // 获批修订。
	InitiatorBindingID int64          // 已核实的发起身份。
	OwnerMemberID      int64          // 跟进责任成员。
	ExecutorKey        string         // 受控执行身份。
	Value              flow.Execution // 初始执行值。
}

// UpdateExecution 是由既有 flow 规则产生的单次条件更新。
type UpdateExecution struct {
	Before *ent.HcmExecution // 锁内读取的旧行。
	Next   flow.Execution    // flow 计算出的下一值。
	At     time.Time         // 外层取得的数据库时刻。
}

// Create 仅创建版本一、尚未尝试的 READY 指令。
func Create(ctx context.Context, tx *ent.Tx, in NewExecution) (*ent.HcmExecution, error) {
	// 空事务、缺件和夹带结果的初始值均不可落库。
	if tx == nil || !validNew(in) {
		return nil, flow.ErrInvalid
	}
	// 不可变依据和初始状态一次写入，数据库错误原样返回。
	return createBuilder(tx, in).Save(ctx)
}

// createBuilder 映射全部不可变依据和初始执行字段。
func createBuilder(tx *ent.Tx, in NewExecution) *ent.HcmExecutionCreate {
	k, value := in.Value.Identity, in.Value
	return tx.HcmExecution.Create().SetTenantID(int64(k.TenantID)).SetBookID(k.BookID).
		SetRevisionID(in.RevisionID).SetInstructionKey(k.InstructionKey).SetHandlerCode(k.HandlerCode).
		SetEffectKey(k.EffectKey).SetInputDigest(k.InputDigest).SetInitiatorBindingID(in.InitiatorBindingID).
		SetExecutorKey(in.ExecutorKey).SetOwnerMemberID(in.OwnerMemberID).SetState("READY").
		SetVersion(1).SetAttemptNo(0).SetDueAt(value.DueAt)
}

// validNew 核对关联标识、初始状态和完整不可变依据。
func validNew(in NewExecution) bool {
	return in.RevisionID > 0 && in.InitiatorBindingID > 0 && in.OwnerMemberID > 0 &&
		validText(in.ExecutorKey, 64) && validIdentity(in.Value.Identity) && validInitial(in.Value)
}

// validInitial 限定新建指令不得包含任何后续执行结果。
func validInitial(value flow.Execution) bool {
	return value.State == "READY" && value.Version == 1 && value.AttemptNo == 0 && !value.DueAt.IsZero() &&
		validText(value.InitiatorKey, 64) && value.TerminateCommandID == 0 && value.ReceiptKey == "" &&
		value.ResultRef == "" && value.EvidenceRef == "" && value.IssueCode == ""
}

// Read 将持久化行还原为完整执行值，发起人取外层已核实自然人。
func Read(row *ent.HcmExecution, person string) (flow.Execution, error) {
	// 不接受空行、未核实人员或越界企业标识。
	if row == nil || !validText(person, 64) || row.TenantID <= 0 || row.TenantID > math.MaxUint32 {
		return flow.Execution{}, flow.ErrInvalid
	}
	value := executionValue(row, person)
	// 损坏或不完整的存储依据不得进入既有状态规则。
	if !validStored(value) {
		return flow.Execution{}, flow.ErrInvalid
	}
	return value, nil
}

// executionValue 映射指令、尝试、终止、回执和证据的当前值。
func executionValue(row *ent.HcmExecution, person string) flow.Execution {
	identity := flow.Effect{TenantID: uint32(row.TenantID), BookID: row.BookID, InstructionKey: row.InstructionKey,
		HandlerCode: row.HandlerCode, EffectKey: row.EffectKey, InputDigest: row.InputDigest}
	return flow.Execution{Identity: identity, State: row.State, Version: row.Version, AttemptNo: row.AttemptNo,
		DueAt: row.DueAt, InitiatorKey: person, TerminateCommandID: intValue(row.TerminateCommandID),
		ReceiptKey: stringValue(row.ReceiptKey), ResultRef: stringValue(row.ResultRef),
		EvidenceRef: stringValue(row.EvidenceRef), IssueCode: stringValue(row.IssueCode)}
}

// validStored 核对回读值可安全交给既有 flow 规则。
func validStored(value flow.Execution) bool {
	return validIdentity(value.Identity) && validText(value.State, 24) && validText(value.InitiatorKey, 64) &&
		!value.DueAt.IsZero() && value.Version > 0 && value.Version < math.MaxInt64 && value.AttemptNo >= 0
}

// Update 按企业、账套、修订和旧版本保存 flow 计算出的下一对象。
func Update(ctx context.Context, tx *ent.Tx, in UpdateExecution) (*ent.HcmExecution, error) {
	// 条件更新必须持有事务、旧行和数据库时刻。
	if tx == nil || in.Before == nil || in.At.IsZero() {
		return nil, flow.ErrInvalid
	}
	// 指令身份、单步版本和终态保护先于数据库写入。
	if err := checkUpdate(in.Before, in.Next); err != nil {
		return nil, err
	}
	row, err := updateBuilder(tx, in.Before, in).Save(ctx)
	// 条件未命中表示锁内版本已经变化。
	if ent.IsNotFound(err) {
		return nil, flow.ErrConflict
	}
	return row, err
}

// checkUpdate 核对终态、不可变指令标识和恰好一位的版本推进。
func checkUpdate(before *ent.HcmExecution, next flow.Execution) error {
	// 条件更新必须定位一条完整修订记录。
	if before.ID <= 0 || before.RevisionID <= 0 {
		return flow.ErrInvalid
	}
	// 已完成结果及完成时刻均不可覆盖。
	if before.FinishedAt != nil || finished(before.State) {
		return flow.ErrConflict
	}
	current, err := Read(before, next.InitiatorKey)
	if err != nil {
		return err
	}
	// 不允许跳版、跨指令或改变生效时刻。
	if next.Version != before.Version+1 || next.Identity != current.Identity || !next.DueAt.Equal(current.DueAt) {
		return flow.ErrConflict
	}
	// 其余状态合法性由调用方使用的 flow 规则保证。
	if !validText(next.State, 24) || next.AttemptNo < 0 {
		return flow.ErrInvalid
	}
	return nil
}

// updateBuilder 建立带租户、账套、修订和旧版本条件的更新。
func updateBuilder(tx *ent.Tx, before *ent.HcmExecution, in UpdateExecution) *ent.HcmExecutionUpdateOne {
	next := in.Next
	update := tx.HcmExecution.UpdateOneID(before.ID).Where(
		hcmexecution.TenantIDEQ(before.TenantID), hcmexecution.BookIDEQ(before.BookID),
		hcmexecution.RevisionIDEQ(before.RevisionID), hcmexecution.VersionEQ(before.Version),
		hcmexecution.FinishedAtIsNil(), hcmexecution.StateNotIn("APPLIED", "TERMINATED"),
	).SetVersion(next.Version).SetUpdatedAt(in.At).SetState(next.State).SetAttemptNo(next.AttemptNo)
	setOutcome(update, next)
	return setTimes(update, before, in)
}

// setOutcome 同步可空的原因、证据、终止命令和成功回执。
func setOutcome(update *ent.HcmExecutionUpdateOne, next flow.Execution) {
	setIssueAndEvidence(update, next)
	setTerminationCommand(update, next.TerminateCommandID)
	setReceiptAndResult(update, next)
}

// setIssueAndEvidence 显式清除 flow 已置空的原因和证据。
func setIssueAndEvidence(update *ent.HcmExecutionUpdateOne, next flow.Execution) {
	// 空原因表示恢复或核对成功。
	if next.IssueCode == "" {
		update.ClearIssueCode()
	} else {
		update.SetIssueCode(next.IssueCode)
	}
	// 新尝试会清除上一尝试的封止证据。
	if next.EvidenceRef == "" {
		update.ClearEvidenceRef()
	} else {
		update.SetEvidenceRef(next.EvidenceRef)
	}
}

// setTerminationCommand 显式同步可空终止命令。
func setTerminationCommand(update *ent.HcmExecutionUpdateOne, commandID int64) {
	if commandID == 0 {
		update.ClearTerminateCommandID()
		return
	}
	update.SetTerminateCommandID(commandID)
}

// setReceiptAndResult 显式同步可空成功回执与事实版本。
func setReceiptAndResult(update *ent.HcmExecutionUpdateOne, next flow.Execution) {
	// 成功回执只能由权威业务结果写入。
	if next.ReceiptKey == "" {
		update.ClearReceiptKey()
	} else {
		update.SetReceiptKey(next.ReceiptKey)
	}
	// 事实版本与成功回执保持同一空值语义。
	if next.ResultRef == "" {
		update.ClearResultRef()
	} else {
		update.SetResultRef(next.ResultRef)
	}
}

// setTimes 分别处理终止意图、核对和完成时刻。
func setTimes(update *ent.HcmExecutionUpdateOne, before *ent.HcmExecution, in UpdateExecution) *ent.HcmExecutionUpdateOne {
	setTerminationTime(update, before, in)
	setFinishedTime(update, in)
	setCheckedTime(update, before, in)
	return update
}

// setTerminationTime 首次登记终止意图时留时，后续封止保留原时刻。
func setTerminationTime(update *ent.HcmExecutionUpdateOne, before *ent.HcmExecution, in UpdateExecution) {
	// 无终止命令时同时清除可空时刻。
	if in.Next.TerminateCommandID == 0 {
		update.ClearTerminateRequestedAt()
		return
	}
	// 同一终止命令的后续回执保留首次登记时刻。
	if before.TerminateCommandID != nil && *before.TerminateCommandID == in.Next.TerminateCommandID && before.TerminateRequestedAt != nil {
		update.SetTerminateRequestedAt(*before.TerminateRequestedAt)
		return
	}
	update.SetTerminateRequestedAt(in.At)
}

// setFinishedTime 终态记录本次完成时刻，中间态清除误留值。
func setFinishedTime(update *ent.HcmExecutionUpdateOne, in UpdateExecution) {
	if finished(in.Next.State) {
		update.SetFinishedAt(in.At)
		return
	}
	update.ClearFinishedAt()
}

// setCheckedTime 仅在权威回执改变待核状态时记录核对时刻。
func setCheckedTime(update *ent.HcmExecutionUpdateOne, before *ent.HcmExecution, in UpdateExecution) {
	if wasChecked(before, in.Next) {
		update.SetLastCheckedAt(in.At)
	}
}

// wasChecked 区分普通命令推进与外部回执核对。
func wasChecked(before *ent.HcmExecution, next flow.Execution) bool {
	pending := before.State == "CHECKING" && next.State != "CHECKING"
	sealing := before.State == "BLOCKED" && before.TerminateCommandID != nil && next.State != before.State
	return pending || sealing
}

// finished 标识 flow 已定义的不可覆盖完成状态。
func finished(state string) bool {
	return state == "APPLIED" || state == "TERMINATED"
}

// validIdentity 核对原指令的稳定关联及冻结摘要。
func validIdentity(k flow.Effect) bool {
	return k.TenantID > 0 && k.BookID > 0 && validText(k.InstructionKey, 64) && validText(k.HandlerCode, 64) &&
		validText(k.EffectKey, 128) && validDigest(k.InputDigest)
}

// validDigest 仅接受定长十六进制摘要。
func validDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

// validText 拒绝空白边界、非法 UTF-8 和超长稳定键。
func validText(value string, limit int) bool {
	return value != "" && strings.TrimSpace(value) == value && utf8.ValidString(value) && utf8.RuneCountInString(value) <= limit
}

// stringValue 将可空文本还原为 flow 零值。
func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// intValue 将可空命令标识还原为 flow 零值。
func intValue(value *int64) int64 {
	if value == nil {
		return 0
	}
	return *value
}
