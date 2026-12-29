// 代录确认只认可同一原单、填写代和受控引用的最后一份证据。
package perstore

import (
	"context"
	"encoding/json"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
)

// proxyBasis 受控引用的摘要和当次决定，不复制个人原文或照片。
type proxyBasis struct {
	Record   per.ProxyRecord  // 当次处理后的代录结论
	Form     string           // 表单内容与版本的摘要
	Kind     string           // 本次处理动作
	Checked  []string         // 当面核对的实际项目
	Edition  int64            // 证据顺序
	Reported map[string]int64 `json:",omitempty"` // 本人报错时各字段的实际变更版
}

// proxyDocket 代录只由该原单当前获权的经办人填写。
func proxyDocket(d *ent.HcmPerDocket) bool {
	if d == nil || d.Kind != "ENTRY" || d.FillMode != "PROXY" || d.WriterRef == nil || d.OwnerBindingID <= 0 || len(d.Form) == 0 {
		return false
	}
	// 发单带类型前缀。历史接手记录直接使用十进制绑定主键。
	id := fmt.Sprint(d.OwnerBindingID)
	return *d.WriterRef == id || *d.WriterRef == "binding:"+id
}

// lastProxy 锁内只取当前修订最新一件。历史件即便结论通过也不回退查找。
func lastProxy(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (proxyBasis, error) {
	row, err := tx.HcmPerEvidence.Query().Where(e.TenantID(d.TenantID), e.BookID(d.BookID), e.RevisionID(d.RevisionID), e.EventKey("ENTRY_PROXY")).Order(ent.Desc(e.FieldEdition)).First(ctx)
	if ent.IsNotFound(err) {
		return reopenedBasis(ctx, tx, d)
	}
	if err != nil {
		return proxyBasis{}, err
	}
	v, err := readProxyBasis(row, d)
	if err != nil {
		return proxyBasis{}, err
	}
	return v.continued(ctx, tx, d)
}

// readProxyBasis 按写入时序列化格式复算，隔离数据库的 JSON 排版差异。
func readProxyBasis(row *ent.HcmPerEvidence, d *ent.HcmPerDocket) (proxyBasis, error) {
	var v proxyBasis
	if json.Unmarshal(row.Basis, &v) != nil || v.Edition != row.Edition || v.Edition <= 0 || v.Record.Subject != d.SubjectKey {
		return proxyBasis{}, flow.ErrConflict
	}
	raw, err := json.Marshal(v)
	if err != nil || digest(raw) != row.Digest {
		return proxyBasis{}, flow.ErrConflict
	}
	return v, nil
}

// ProxyStatus 供获权的待办和办理步骤取本次确认，缺证据与资料版变化都须重核。
func ProxyStatus(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (per.ProxyRecord, error) {
	return proxyStatus(ctx, tx, d, false)
}

// ProxyReview 仅供经办核实。暂存使原确认失效，但不会抹掉尚未处理的异议。
func ProxyReview(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (per.ProxyRecord, error) {
	return proxyStatus(ctx, tx, d, true)
}

// proxyStatus 仅在核实未结异议时允许读取报错前件，送审、到岗仍要求表单完全相同。
func proxyStatus(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, review bool) (per.ProxyRecord, error) {
	if tx == nil {
		return per.ProxyRecord{}, flow.ErrConflict
	}
	ok, err := proxyWriter(ctx, tx, d)
	if err != nil {
		return per.ProxyRecord{}, err
	}
	if !ok {
		return per.ProxyRecord{}, flow.ErrConflict
	}
	// 只读取该修订最新依据，不能退回上一版确认。
	v, err := lastProxy(ctx, tx, d)
	if err != nil {
		return per.ProxyRecord{}, err
	}
	if v.Edition == 0 || v.Form != digest(d.Form) && (!review || v.Record.Response != "DISPUTED") {
		return per.ProxyRecord{}, flow.ErrConflict
	}
	return v.Record, nil
}

// checkProxy 未确认允许明示送审和审批，实际到岗先检查本人确认或当面证据。
func checkProxy(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, action string) error {
	if d.Kind != "ENTRY" || action == "ISSUE" || action == "LINK" {
		return nil
	}
	// 只有需要本人确认的入职单才核对代录状态。
	required, err := NeedsEntryConfirmation(ctx, tx, d)
	if err != nil || !required {
		return err
	}
	v, err := ProxyStatus(ctx, tx, d)
	if err != nil {
		return err
	}
	// 送审和审批允许本人未确认，派发到岗必须已有本人确认或当面证据。
	if !v.CanSubmit() || action == "DISPATCH" && !v.Ready() {
		return flow.ErrConflict
	}
	return nil
}
