// 审批详情的事件、原因和查阅记录，拒绝任意原件引用及事件载荷透传。
package directory

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// history 只取本单送审、决定与重派事件；不回显账号、委托或任务池明细。
func (c *comparison) history() error {
	if !c.allows("opinion") {
		return nil
	}
	d := c.doc
	scope := e.ObjectKey(caseRef(d.CaseID))
	if c.submission > 0 {
		scope = e.Or(scope, e.CommandID(c.submission))
	}
	// 关联单的送审沿用原单号登记，仅纳入对应的那次申请。
	events, err := c.Tx.HcmEvent.Query().Where(e.TenantID(d.TenantID), e.BookID(d.BookID), scope,
		e.EventCodeIn("PER_SUSPEND", "PER_BLOCK", "PER_RESTORE", "PER_TERMINATE", "PER_DISPATCH", "PER_CHECK", "PER_SUBMIT", "PER_APPROVE", "PER_RETURN", "PER_WITHDRAW", "PER_REASSIGN", "PER_EXCEPTION_RETURN", "PER_RESCHEDULE", "PER_RESTORE_EXIT", "PER_CANCEL_EXIT", "PER_RESCHEDULE_EXIT")).Order(ent.Asc(e.FieldID)).All(c.ctx)
	if err != nil {
		return err
	}
	for _, row := range events {
		c.detail.Records = append(c.detail.Records, &api.PersonnelCompareHistory{Action: strings.TrimPrefix(row.EventCode, "PER_"), At: row.CreatedAt.Format(time.RFC3339Nano), Actor: c.actorName(row.ActorKey)})
	}
	return nil
}

// actorName 历史账号换绑后不沿用新人姓名。
func (c *comparison) actorName(key string) string {
	var user, member uint32
	var binding int64
	if n, err := fmt.Sscanf(key, "u:%d:m:%d:b:%d", &user, &member, &binding); err != nil || n != 3 {
		return data.MissingName
	}
	m := c.team.Members[member]
	if m == nil || m.UserID != user || m.BindingID != binding || m.Name == "" {
		return data.MissingName
	}
	return m.Name
}

// compareReason 仅解析登记中受理事务写入的说明引用。
func (c *comparison) compareReason(d *ent.HcmPerDocket) (string, error) {
	var form struct {
		Reason  string `json:"reasonId"`  // 原因密文
		Command string `json:"commandId"` // 建单命令
	}
	if json.Unmarshal(d.Form, &form) != nil {
		return "", ErrConflict
	}
	// 双重定位防止从其他命令引用同一原件。
	id, err := per.RecordID(form.Reason)
	if err != nil {
		return "", ErrConflict
	}
	cmd, err := per.RecordID(form.Command)
	if err != nil {
		return "", ErrConflict
	}
	return c.readNote(id, cmd)
}

// readNote 使用原用途和保留期复核，日志落库失败时不交付。
func (c *comparison) readNote(id, cmd int64) (string, error) {
	d := c.doc
	notes, err := perstore.NameNotes(c.ctx, c.Tx, d, map[int64]int64{id: cmd})
	if err != nil {
		return "", err
	}
	return notes[id], c.logPageSecret(id, "DECISION_REASON")
}

// logPageSecret 查阅与授权在同一笔企业锁事务内，按实际资料项分别留痕。
func (c *comparison) logPageSecret(id int64, field string) error {
	d := c.doc
	digest := orgDigest(d.RevisionID, d.Version, c.me.BindingID, id)
	return c.Tx.HcmPerViewLog.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetCaseID(d.CaseID).SetRevisionID(d.RevisionID).
		SetUserID(int64(c.Actor.UserID)).SetBindingID(c.me.BindingID).SetPurpose("DETAIL").SetFieldCode(field).SetSecretID(id).
		SetTraceKey(workflowTrace(c.ctx)).SetScopeDigest(digest).SetReadKey(rand.Text()).SetPhase("GRANTED").Exec(c.ctx)
}
