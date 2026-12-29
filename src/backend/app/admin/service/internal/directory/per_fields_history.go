// 历史与站内提示按当前公司和绑定重新验权。
package directory

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	secret "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
)

// FieldNotices 只回最近一百条变动时点，无需接收人确认。
func (w Workflow) FieldNotices(ctx context.Context, q *api.StewardQuery) (*api.FieldNoticeList, error) {
	return fieldWork(ctx, w, fieldTarget{company: q.GetCompanyKey()}, func(s *fieldSession) (*api.FieldNoticeList, error) {
		rows, err := s.fieldEvents("PER_FIELDS_NOTICE", s.noticeKey(s.Actor.MembershipID)).Limit(100).Select(ev.FieldCreatedAt).All(s.ctx)
		if err != nil {
			return nil, err
		}
		out := &api.FieldNoticeList{}
		for _, row := range rows {
			out.ChangedAt = append(out.ChangedAt, row.CreatedAt.UTC().Format(time.RFC3339Nano))
		}
		return out, nil
	})
}

// fieldEvents 按公司级对象键查事件，不能借提示读取内容。
func (s *fieldSession) fieldEvents(code, key string) *ent.HcmEventQuery {
	return s.Tx.HcmEvent.Query().Where(ev.TenantID(int64(s.Actor.TenantID)), ev.EventCode(code), ev.ObjectKey(key)).
		Order(ent.Desc(ev.FieldCreatedAt), ent.Desc(ev.FieldID))
}

// FieldHistory 仅当前负责人可查当前公司和门店的修改历史。
func (w Workflow) FieldHistory(ctx context.Context, q *api.FieldHistoryQuery) (*api.FieldHistoryPage, error) {
	target := fieldTarget{company: q.GetScope().GetCompanyKey()}
	return fieldWork(ctx, w, target, func(s *fieldSession) (*api.FieldHistoryPage, error) {
		if err := s.scope(q.Scope); err != nil {
			return nil, err
		}
		rows, err := s.historyRows(q)
		if err != nil {
			return nil, err
		}
		return s.historyPage(q, rows)
	})
}

// historyRows 时间边界均须带时区，按原时点过滤。
func (s *fieldSession) historyRows(q *api.FieldHistoryQuery) ([]*ent.HcmEvent, error) {
	if q.PageSize > 100 || (q.Page == 0) != (q.PageSize == 0) {
		return nil, ErrInvalid
	}
	query := s.fieldEvents("PER_FIELDS_SAVE", fieldObject(s.company, q.Scope.GetOrgId()))
	if q.From != "" {
		v, err := time.Parse(time.RFC3339Nano, q.From)
		if err != nil {
			return nil, ErrInvalid
		}
		// 起点包含该时刻，便于按连续的历史窗口核查。
		query.Where(ev.CreatedAtGTE(v))
	}
	if q.Until != "" {
		v, err := time.Parse(time.RFC3339Nano, q.Until)
		if err != nil {
			return nil, ErrInvalid
		}
		query.Where(ev.CreatedAtLT(v))
	}
	return query.All(s.ctx)
}

// matchesFieldRecord 同一条差异须完整符合条件，不能跨不同职责拼出搜索结果。
func matchesFieldRecord(r *api.FieldRecord, q *api.FieldHistoryQuery) bool {
	if q.MemberId != 0 && q.MemberId != r.MemberId {
		return false
	}
	if q.Field == "" && q.Duty == "" && q.Before == "" && q.After == "" {
		return true
	}
	for _, cell := range r.Differences {
		if (q.Field == "" || cell.Field == q.Field) && (q.Duty == "" || cell.Duty == q.Duty) &&
			(q.Before == "" || q.Before == cell.Before) && (q.After == "" || q.After == cell.After) {
			return true
		}
	}
	return false
}

// historyPage 先从受控事件筛选，再一次取回原因。不按记录逐条查库。
func (s *fieldSession) historyPage(q *api.FieldHistoryQuery, rows []*ent.HcmEvent) (*api.FieldHistoryPage, error) {
	records, refs, err := s.historyRecords(q, rows)
	if err != nil {
		return nil, err
	}
	reasons, err := s.fieldReasons(refs)
	if err != nil {
		return nil, err
	}
	page, err := s.filterReasons(q, records, reasons)
	if err != nil {
		return nil, err
	}
	return page, s.historyLabels(page)
}

// historyLabels 只对授权及筛选后当页出现的成员批量取名。
func (s *fieldSession) historyLabels(page *api.FieldHistoryPage) error {
	var ids []uint32
	for _, row := range page.Items {
		ids = append(ids, row.MemberId)
	}
	if len(ids) == 0 {
		return nil
	}
	// 不为授权外记录解析姓名。
	people, err := s.memberLabels(ids)
	if err != nil {
		return err
	}
	for _, row := range page.Items {
		row.MemberName = people.member(row.MemberId).Name
	}
	return nil
}

// historyRecords 对应审计原命令和修改时点。
func (s *fieldSession) historyRecords(q *api.FieldHistoryQuery, rows []*ent.HcmEvent) ([]fieldAudit, []int64, error) {
	var refs []int64
	var records []fieldAudit
	for _, row := range rows {
		body := struct {
			Receipt fieldAudit `json:"Receipt"`
		}{}
		// 回执内的命令号必须与事件所属命令一致，防止串读其他修改。
		if json.Unmarshal(row.Details, &body) != nil || body.Receipt.Record == nil || row.CommandID == nil ||
			body.Receipt.Record.CommandId != fmt.Sprint(*row.CommandID) {
			return nil, nil, ErrConflict
		}
		r := body.Receipt.Record
		if matchesFieldRecord(r, q) {
			r.ChangedAt = row.CreatedAt.UTC().Format(time.RFC3339Nano)
			records = append(records, body.Receipt)
			refs = append(refs, body.Receipt.ReasonID)
		}
	}
	return records, refs, nil
}

// fieldReasons 只允许本企业未清除的资料权限原因。
func (s *fieldSession) fieldReasons(ids []int64) (map[int64]*ent.HcmPerSecret, error) {
	rows, err := s.Tx.HcmPerSecret.Query().Where(secret.TenantID(int64(s.Actor.TenantID)), secret.IDIn(ids...),
		secret.Item("FIELD_REASON"), secret.PurgedAtIsNil(), secret.EraseState("OPEN")).All(s.ctx)
	if err != nil {
		return nil, err
	}
	out := map[int64]*ent.HcmPerSecret{}
	for _, r := range rows {
		out[r.ID] = r
	}
	return out, nil
}

// filterReasons 说明在锁内核验后才能匹配，任何依赖故障都不返回部分结果。
func (s *fieldSession) filterReasons(q *api.FieldHistoryQuery, records []fieldAudit, reasons map[int64]*ent.HcmPerSecret) (*api.FieldHistoryPage, error) {
	start, end := fieldWindow(q)
	out := &api.FieldHistoryPage{}
	var count int64
	for _, a := range records {
		reason, err := s.openReason(a.Record.CommandId, reasons[a.ReasonID])
		if err != nil {
			return nil, err
		}
		// 筛选仅作用于已通过授权并成功解封的说明。
		if !strings.Contains(reason, q.Reason) {
			continue
		}
		if count >= start && count < end {
			a.Record.Reason = reason
			out.Items = append(out.Items, a.Record)
		}
		count++
	}
	out.Total = fmt.Sprint(count)
	return out, nil
}

// fieldWindow 只使用校验过的页码和每页条数。
func fieldWindow(q *api.FieldHistoryQuery) (int64, int64) {
	if q.PageSize == 0 {
		return 0, 20
	}
	size, page := int64(q.PageSize), int64(q.Page)
	return (page - 1) * size, page * size
}

// openReason 防止同企业不同命令的说明被调换。
func (s *fieldSession) openReason(command string, r *ent.HcmPerSecret) (string, error) {
	if r == nil || r.CommandID == nil || fmt.Sprint(*r.CommandID) != command || r.Cipher == nil || r.Item != "FIELD_REASON" {
		return "", ErrConflict
	}
	// 新写及重封直接摘要密文，旧字段说明摘要覆盖单元素数组。
	if r.Digest != fmt.Sprintf("%x", sha256.Sum256(*r.Cipher)) && r.Digest != orgDigest(*r.Cipher) {
		return "", ErrConflict
	}
	ref := per.SecretRef{Tenant: r.TenantID, UID: r.UID, Item: r.Item, Version: r.KeyVersion}
	b, err := fieldReader(s.ctx, r.TenantID, r.KeyVersion).Open(ref, *r.Cipher)
	defer clear(b)
	return string(b), err
}
