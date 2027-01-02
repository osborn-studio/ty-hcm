// 本人及核验页共享公开办理记录和核准名称，禁止传出原始事件。
package directory

import (
	"context"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	person "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/roles"
	"strings"
	"time"
)

// EntryPage 附加投影不接受客户端自报的身份或角色。
type EntryPage struct {
	Zone        string                 // 原单账套时区，适用于本页所有时刻
	Materials   []*api.MyEntryMaterial // 本人当前件
	Hints       map[string]string      // 本人识别结论
	ProxyAt     *string                // 代录提交时间
	AnswerState *string                // 本人异议状态
	Names       map[string]string      // 获权安排名称
	Records     []*api.EntryPageRecord // 白名单记录
	Handler     string                 // 核准经办人
	Mode        string                 // 原单填写方式
	Arrangement map[string]string      // 经办核准的安排
	Progress    string                 // 单据进度
	Waiting     string                 // 下一步角色
	Bank        string                 // 仅显示核验状态
	Reasons     map[string]string      // 有权查看的退回原因
	Cleared     map[string]string      // 已清除的字段和日期
	Masked      map[string]string      // 办理详情里有权查看的遮住项，号码给后四位，工资为空
}

// entryEvents 只公开办理事实，审批意见和同名核对始终不从事件提取。
var entryEvents = map[string]string{
	"PER_ENTRY_ISSUE": "发起入职", "PER_SELF_SAVE": "保存资料", "PER_ENTRY_SUBMIT": "提交资料", "PER_ASSET": "上传资料",
	// 首次签署用 START，改后重新签署用 EDIT，二者与旧版 SUBMIT 同为实际交件。
	"PER_PROXY_START": "提交代录", "PER_PROXY_EDIT": "提交代录", "PER_PROXY_SUBMIT": "提交代录",
	"PER_PROXY_SAVE": "保存代录", "PER_PROXY_TO_SELF": "改为本人填写",
	"PER_SUBMIT": "提交审批", "PER_APPROVE": "审批通过", "PER_RETURN": "审批退回", "PER_WITHDRAW": "撤回审批",
	"PER_CANCEL": "取消办理", "PER_TAKEOVER": "接手办理", "PER_RESCHEDULE": "申请改期", "PER_DISPATCH": "办理入职",
	"PER_RESUME": "系统接着办理",
}

// EntryRecords 在原单事务内批量查询，公开事件不含原因明文和内部审批信息。
func EntryRecords(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, self bool) (EntryPage, error) {
	rows, err := tx.HcmEvent.Query().Where(ev.TenantID(d.TenantID), ev.BookID(d.BookID), ev.ObjectKey(caseRef(d.CaseID))).
		Select(ev.FieldCreatedAt, ev.FieldEventCode, ev.FieldActorKey).Order(ent.Asc(ev.FieldCreatedAt), ent.Asc(ev.FieldID)).All(ctx)
	if err != nil {
		return EntryPage{}, err
	}
	// 批量导入只有逐行建单回执，保留历史单据的原始办理时刻。
	issue, err := batchIssue(ctx, tx, d, rows)
	if err != nil {
		return EntryPage{}, err
	}
	ids := recordBindings(rows, d.OwnerBindingID, issue.Binding, self)
	names, err := pageHandlers(ctx, tx, uint32(d.TenantID), ids)
	if err != nil {
		return EntryPage{}, err
	}
	page := EntryPage{Handler: handlerLabel(names, d.OwnerBindingID), Mode: d.FillMode}
	page.addIssue(issue, names, self)
	page.addRecords(rows, names, self)
	return page, nil
}

// recordBindings 本人页只解析现任经办，内部页另核对原始办理人。
func recordBindings(rows []*ent.HcmEvent, owner, issuer int64, self bool) []int64 {
	ids := []int64{owner}
	if self {
		return ids
	}
	if issuer > 0 {
		ids = append(ids, issuer)
	}
	for _, row := range rows {
		ids = append(ids, eventBinding(row.ActorKey))
	}
	return ids
}

// eventBinding 只识别平台的固定办理身份格式。
func eventBinding(actor string) int64 {
	var user, member, binding int64
	if n, err := fmt.Sscanf(actor, "u:%d:m:%d:b:%d", &user, &member, &binding); err != nil || n != 3 {
		return 0
	}
	return binding
}

// addRecords 本人不展示其他审批人姓名、逐项核验或审批退回信息。
func (p *EntryPage) addRecords(rows []*ent.HcmEvent, names map[int64]string, self bool) {
	for _, row := range rows {
		code := strings.TrimPrefix(row.EventCode, "WF_")
		action := entryEvents[code]
		if !self && strings.HasPrefix(code, "PER_VERIFY_") {
			action = "核验资料"
		}
		// 拒绝将未列入页面的审计动作外传。
		if action == "" || self && (code == "PER_RETURN" || code == "PER_WITHDRAW" || code == "PER_RESUME") {
			continue
		}
		entry := &api.EntryPageRecord{At: row.CreatedAt.Format(time.RFC3339), Action: action}
		if !self {
			entry.Handler = handlerLabel(names, eventBinding(row.ActorKey))
			// 记录按时间和序号升序排列，后续暂存不影响最近一次交件。
			if code == "PER_PROXY_START" || code == "PER_PROXY_EDIT" || code == "PER_PROXY_SUBMIT" {
				p.ProxyAt = &entry.At
			}
		}
		p.Records = append(p.Records, entry)
	}
}

// EntryNames 授权之后补名称，账套和日期取自本次实际登记。
func EntryNames(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, fields map[string]string) (map[string]string, error) {
	if d.EffectiveOn == nil {
		return nil, roles.ErrConflict
	}
	batch := data.NameBatch{Tenant: uint32(d.TenantID), Book: d.BookID, Day: *d.EffectiveOn, Rows: []data.NameKeys{pageKeys(fields)}}
	rows, err := data.LoadPersonnelNames(ctx, tx.Client(), batch)
	if err != nil {
		return nil, err
	}
	labels := pageLabels(fields, rows[0])
	if key, ok := fields["supervisor"]; ok {
		labels["supervisor"], err = supervisorName(ctx, tx, d.TenantID, key)
	}
	return labels, err
}

// supervisorName 使用已核准上级的人员键，不借用平台账号显示名。
func supervisorName(ctx context.Context, tx *ent.Tx, tenant int64, key string) (string, error) {
	p, err := tx.HcmPerPerson.Query().Where(person.TenantID(tenant), person.PersonKey(key)).Select(person.FieldDisplayName).Only(ctx)
	if ent.IsNotFound(err) || err == nil && p.DisplayName == "" {
		return data.MissingName, nil
	}
	if err != nil {
		return "", err
	}
	return p.DisplayName, nil
}
