// 维护历史只记录受控平台标识、范围和计数，绝不写入口令、密钥或资料正文。
package main

import (
	"bytes"
	"context"
	"encoding/json"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
)

// maintEventDetails 是维护历史的最小摘要，所有字段均不含凭据或原文。
type maintEventDetails struct {
	BindingID     int64                   `json:"bindingId"`               // 当前自然人绑定。
	RequestDigest string                  `json:"requestDigest,omitempty"` // 本次请求内容摘要。
	Item          string                  `json:"item,omitempty"`          // 资料用途。
	Version       int32                   `json:"version,omitempty"`       // 旧密钥版本。
	Pending       int                     `json:"pending,omitempty"`       // 处理前待核数量。
	Processed     int                     `json:"processed,omitempty"`     // 本请求累计实际处理数量。
	Kind          string                  `json:"kind,omitempty"`          // 转换来源类别。
	Row           int64                   `json:"row,omitempty"`           // 转换来源记录。
	Field         string                  `json:"field,omitempty"`         // 转换来源原用途。
	Edition       int64                   `json:"edition,omitempty"`       // 转换来源版本。
	Command       int64                   `json:"command,omitempty"`       // 转换来源指令。
	Evidence      string                  `json:"evidence,omitempty"`      // 独立核对或签发依据引用。
	PendingBlock  *data.RetirementBlocked `json:"pendingBlock,omitempty"`  // 重封开始前的完整盘点口径。
	Remaining     int                     `json:"remaining,omitempty"`     // 处理后的库内真实剩余。
	NextAfterID   int64                   `json:"nextAfterId,omitempty"`   // 下一批续跑游标。
	Done          bool                    `json:"done,omitempty"`          // 本范围是否已完成。
}

// maintEvent 是一次受控维护动作的历史登记内容。
type maintEvent struct {
	TenantID   int64             // 企业。
	BookID     int64             // 当前账套。
	RequestKey string            // 请求号，作为追踪号。
	Action     string            // 受控动作分类。
	ObjectKey  string            // 目标范围键。
	Outcome    string            // 处理结果分类。
	Actor      maintActor        // 已核操作人。
	Details    maintEventDetails // 最小化摘要。
}

// maintAuditScope 限定历史查询的企业、动作和目标范围。
type maintAuditScope struct {
	TenantID  int64  // 企业。
	Action    string // 动作分类。
	ObjectKey string // 目标范围键。
}

// maintPersonCheck 描述一次自然人去重核查。
type maintPersonCheck struct {
	Scope      maintAuditScope // 历史范围。
	PersonRoot string          // 当前操作人归并后的自然人键。
}

// recordMaintEvent 写入一条历史；同键同摘要复用，同键异摘要直接拒绝。
func recordMaintEvent(ctx context.Context, db *ent.Client, ev maintEvent) error {
	if !validMaintEvent(ev) {
		return errMaintGate
	}
	payload, err := json.Marshal(ev.Details)
	if err != nil {
		return errMaintGate
	}
	system := viewer.NewSystemViewerContext(ctx)
	rows, err := db.HcmEvent.Query().Where(e.TenantID(ev.TenantID), e.BookID(ev.BookID), e.EventCode(ev.Action),
		e.ObjectKey(ev.ObjectKey), e.TraceID(ev.RequestKey), e.Outcome(ev.Outcome)).All(system)
	if err != nil {
		return errMaintGate
	}
	for _, row := range rows {
		// 同一条历史必须包含相同摘要，不能静默吞掉换内容的写入。
		if !bytes.Equal(row.Details, payload) {
			return errMaintGate
		}
	}
	if len(rows) > 0 {
		return nil
	}
	_, err = insertMaintEvent(ctx, db, ev, payload)
	return err
}

// insertMaintEvent 只在首次受理时写入完整维护历史。
func insertMaintEvent(ctx context.Context, db *ent.Client, ev maintEvent, payload []byte) (int64, error) {
	row, err := db.HcmEvent.Create().SetTenantID(ev.TenantID).SetBookID(ev.BookID).SetTraceID(ev.RequestKey).
		SetObjectKey(ev.ObjectKey).SetEventCode(ev.Action).SetActorKey(ev.Actor.accountKey()).
		SetOutcome(ev.Outcome).SetDetails(payload).Save(viewer.NewSystemViewerContext(ctx))
	if err != nil {
		return 0, errMaintGate
	}
	return row.ID, nil
}

// createMaintEvent 为请求级开始事件生成主键，供后续累计进度。
func createMaintEvent(ctx context.Context, db *ent.Client, ev maintEvent) (int64, error) {
	if !validMaintEvent(ev) {
		return 0, errMaintGate
	}
	payload, err := json.Marshal(ev.Details)
	if err != nil {
		return 0, errMaintGate
	}
	_, err = insertMaintEvent(ctx, db, ev, payload)
	if err != nil {
		return 0, err
	}
	// 重新按请求定位新事件，避免依赖驱动 LastInsertId。
	rows, err := db.HcmEvent.Query().Where(e.TenantID(ev.TenantID), e.BookID(ev.BookID), e.EventCode(ev.Action),
		e.ObjectKey(ev.ObjectKey), e.TraceID(ev.RequestKey), e.Outcome(ev.Outcome)).All(viewer.NewSystemViewerContext(ctx))
	if err != nil || len(rows) == 0 {
		return 0, errMaintGate
	}
	return rows[len(rows)-1].ID, nil
}

// maintRetired 核对同一范围是否已有已完成退役历史，已退出版本不得重复办理。
func maintRetired(ctx context.Context, db *ent.Client, tenant int64, objectKey string) (bool, error) {
	if db == nil || tenant <= 0 || objectKey == "" {
		return false, errMaintGate
	}
	return db.HcmEvent.Query().Where(e.TenantID(tenant), e.EventCode("PER_RETIRE"), e.ObjectKey(objectKey),
		e.Outcome("COMPLETED")).Exist(viewer.NewSystemViewerContext(ctx))
}

// validMaintEvent 在落库前核对范围、操作人和固定文本长度。
func validMaintEvent(ev maintEvent) bool {
	return ev.TenantID > 0 && ev.BookID > 0 && maintRequestKey(ev.RequestKey) &&
		maintText(ev.Action, 64) && maintText(ev.ObjectKey, 128) && maintText(ev.Outcome, 24) && ev.Actor.BindingID > 0
}

// maintText 校验非空 UTF-8 文本长度，不接收控制字符。
func maintText(value string, limit int) bool {
	if value == "" || len([]rune(value)) > limit {
		return false
	}
	// 逐字符拒绝控制字符。
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// maintPreparedBy 核对该范围是否已由同一自然人办理，换账号或合并别名同样命中。
func maintPreparedBy(ctx context.Context, db *ent.Client, check maintPersonCheck) (bool, error) {
	if !validPersonCheck(check) {
		return false, errMaintGate
	}
	ids, err := maintScopeBindings(ctx, db, check.Scope)
	if err != nil {
		return false, errMaintGate
	}
	if len(ids) == 0 {
		return false, nil
	}
	roots, err := maintBindingRoots(ctx, db, check.Scope.TenantID, ids)
	if err != nil {
		return false, errMaintGate
	}
	// 任一历史办理人归并后与当前自然人相同即视为自核。
	for _, root := range roots {
		if root == check.PersonRoot {
			return true, nil
		}
	}
	return false, nil
}

// validPersonCheck 拒绝缺少企业、动作、范围或自然人权重的冲突核查。
func validPersonCheck(check maintPersonCheck) bool {
	return check.Scope.TenantID > 0 && check.Scope.Action != "" && check.Scope.ObjectKey != "" && check.PersonRoot != ""
}

// maintScopeBindings 一次取齐范围内历史并提取去重绑定标识。
func maintScopeBindings(ctx context.Context, db *ent.Client, scope maintAuditScope) ([]int64, error) {
	rows, err := db.HcmEvent.Query().Where(e.TenantID(scope.TenantID), e.EventCode(scope.Action), e.ObjectKey(scope.ObjectKey)).
		Select(e.FieldDetails).All(viewer.NewSystemViewerContext(ctx))
	if err != nil {
		return nil, errMaintGate
	}
	return maintEventBindings(rows)
}

// maintEventBindings 批量提取历史中的绑定标识；缺失或损坏的摘要一律拒绝。
func maintEventBindings(rows []*ent.HcmEvent) ([]int64, error) {
	seen := map[int64]bool{}
	var ids []int64
	for _, row := range rows {
		var detail maintEventDetails
		// 不信任历史中的畸形或缺失绑定，按无法核实拒绝。
		if json.Unmarshal(row.Details, &detail) != nil || detail.BindingID <= 0 {
			return nil, errMaintGate
		}
		if !seen[detail.BindingID] {
			seen[detail.BindingID] = true
			ids = append(ids, detail.BindingID)
		}
	}
	return ids, nil
}

// maintBindingRoots 批量把绑定归并为自然人键，不逐行查询。
func maintBindingRoots(ctx context.Context, db *ent.Client, tenant int64, ids []int64) ([]string, error) {
	rows, err := db.HcmPersonBinding.Query().Where(b.IDIn(ids...)).Select(b.FieldID, b.FieldPersonKey).
		All(viewer.NewSystemViewerContext(ctx))
	if err != nil || len(rows) != len(ids) {
		return nil, errMaintGate
	}
	aliases, err := maintAliases(viewer.NewSystemViewerContext(ctx), db, tenant)
	if err != nil {
		return nil, errMaintGate
	}
	roots := make([]string, 0, len(rows))
	for _, row := range rows {
		// 每个绑定必须能还原到唯一自然人键。
		root := perstore.PolicyPerson(row.PersonKey, aliases)
		if root == "" {
			return nil, errMaintGate
		}
		roots = append(roots, root)
	}
	return roots, nil
}

// maintBindingRoot 按绑定标识取出归并后的自然人键。
func maintBindingRoot(ctx context.Context, db *ent.Client, tenant int64, bindingID int64) (string, error) {
	if db == nil || tenant <= 0 || bindingID <= 0 {
		return "", errMaintGate
	}
	system := viewer.NewSystemViewerContext(ctx)
	row, err := db.HcmPersonBinding.Query().Where(b.ID(bindingID)).Select(b.FieldPersonKey).Only(system)
	if err != nil {
		return "", errMaintGate
	}
	// 复用企业已核准的人员合并链再比较。
	aliases, err := maintAliases(system, db, tenant)
	if err != nil {
		return "", errMaintGate
	}
	root := perstore.PolicyPerson(row.PersonKey, aliases)
	if root == "" {
		return "", errMaintGate
	}
	return root, nil
}
