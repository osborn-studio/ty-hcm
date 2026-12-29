// 批量发单按本单已受理的导入行补足办理记录，不暴露其他行和原始表格。
package directory

import (
	"context"
	"time"

	"entgo.io/ent/dialect/sql"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmperbatch"
	l "go-wind-admin/app/admin/service/internal/data/ent/hcmperimportline"
)

// batchIssueRecord 发起日期取本行建单命令，办理人取原始批次绑定。
type batchIssueRecord struct {
	At      time.Time // 实际发单时刻
	Binding int64     // 原发起人办理绑定
}

// batchIssue 仅对没有发单事件的入职单核对原始导入回执，重放不重复显示。
func batchIssue(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, events []*ent.HcmEvent) (batchIssueRecord, error) {
	for _, row := range events {
		if row.EventCode == "PER_ENTRY_ISSUE" || row.EventCode == "WF_PER_ENTRY_ISSUE" {
			return batchIssueRecord{}, nil
		}
	}
	var rows []batchIssueRecord
	err := tx.HcmPerImportLine.Query().Where(l.TenantID(d.TenantID), l.BookID(d.BookID), l.CaseID(d.CaseID), l.CompanyKey(d.CompanyKey), l.RegistrationIDNotNil()).Modify(joinIssueReceipt).Scan(ctx, &rows)
	if err != nil || len(rows) != 1 {
		return batchIssueRecord{}, err
	}
	return rows[0], nil
}

// joinIssueReceipt 同一账套的发单命令必须与行上尝试号一致，不能用上传时刻代替。
func joinIssueReceipt(q *sql.Selector) {
	cmd, batch := sql.Table(c.Table), sql.Table(b.Table)
	q.Join(cmd).On(q.C(l.FieldCommandID), cmd.C(c.FieldID)).On(q.C(l.FieldTenantID), cmd.C(c.FieldTenantID)).On(q.C(l.FieldBookID), cmd.C(c.FieldBookID)).On(q.C(l.FieldAttemptKey), cmd.C(c.FieldRequestKey))
	q.Join(batch).On(q.C(l.FieldBatchID), batch.C(b.FieldID)).On(q.C(l.FieldTenantID), batch.C(b.FieldTenantID)).On(q.C(l.FieldBookID), batch.C(b.FieldBookID))
	q.Where(sql.And(sql.EQ(cmd.C(c.FieldActionCode), "PER_ENTRY_ISSUE"), sql.EQ(cmd.C(c.FieldOutcome), "ACCEPTED"), sql.EQ(batch.C(b.FieldKind), "IMPORT")))
	q.Select().AppendSelectAs(cmd.C(c.FieldCreatedAt), "at").AppendSelectAs(batch.C(b.FieldBindingID), "binding")
}

// addIssue 本人只看到发起动作，内部页按初始经办人而非当前接手人展示。
func (p *EntryPage) addIssue(v batchIssueRecord, names map[int64]string, self bool) {
	if v.Binding <= 0 || v.At.IsZero() {
		return
	}
	row := &api.EntryPageRecord{At: v.At.Format(time.RFC3339), Action: entryEvents["PER_ENTRY_ISSUE"]}
	if !self {
		row.Handler = handlerLabel(names, v.Binding)
	}
	p.Records = append(p.Records, row)
}
