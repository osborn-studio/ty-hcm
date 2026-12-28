// 行键因进程或业务日变化失效时，原号只能回查已提交的备注，不能据此恢复旧页或写入。
package directory

import (
	"encoding/json"
	"fmt"
	"strings"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/roles"
)

// noteReceipt 事件只存原受理结果和稳定工作摘要，不保存备注内容。
type noteReceipt struct {
	Result string // 原受理的人员版本。
	Work   string // 本账套雇佣和主职段的定位摘要。
}

// noteWork 取脱敏前的内部任职标识，同人另份工作不能接收旧命令回执。
func (line *rosterLine) noteWork() string {
	return orgDigest(line.company, line.item.Employment, line.item.Segment, line.item.Store)
}

// noteRequest 原始请求摘要包含旧页、行键、前版及全部写入内容。
func (x *rosterSession) noteRequest(in *api.PersonnelNoteRequest, object string) flow.Request {
	req := x.request("PER_NOTE", in.RequestId, object, in)
	req.ActionCode, req.ActorKey = "PER_NOTE", x.personnelActor(x.binding)
	return req
}

// priorNote 按本次锁内身份和请求号从主库取原目标，再核原请求摘要。
func (x *rosterSession) priorNote(in *api.PersonnelNoteRequest) (*ent.HcmCommand, error) {
	req := x.noteRequest(in, "")
	c, err := x.priorRow(req)
	if ent.IsNotFound(err) {
		return nil, roles.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	// 只有原命令提供目标引用，新请求缺少有效行键仍不能写。
	req.ObjectKey = c.ObjectKey
	return c, entryEditError(x.command.Prior(req, c))
}

// replayNote 从原事件定位已获权行，再核当前主职、账套和独立备注许可。
func (x *rosterSession) replayNote(in *api.PersonnelNoteRequest) (*api.PersonnelRosterItem, error) {
	c, err := x.priorNote(in)
	if err != nil {
		return nil, err
	}
	key, err := x.noteWorkKey(c)
	if err != nil {
		return nil, err
	}
	// 受理凭据只用来恢复定位，工作和当前授权仍从本次查询取得。
	line, err := x.authorizedNote(key)
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(c.ObjectKey, "EMPLOYMENT:") {
		return x.replayEmploymentNote(c, line)
	}
	return line.output, nil
}

// noteWorkKey 仅在本次授权且符合原筛选的行中匹配。旧事件缺少工作依据时不按人员猜测。
func (x *rosterSession) noteWorkKey(c *ent.HcmCommand) (string, error) {
	event, err := x.Tx.HcmEvent.Query().Where(e.TenantID(c.TenantID), e.BookID(x.Actor.BookID), e.CommandID(c.ID), e.EventCode(c.ActionCode),
		e.ActorKey(c.ActorKey), e.ObjectKey(c.ObjectKey), e.Outcome("COMPLETED")).Only(x.ctx)
	if ent.IsNotFound(err) || ent.IsNotSingular(err) {
		return "", roles.ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return x.noteReceiptKey(c, event)
}

// noteReceiptKey 按事件实际存储格式核对原命令，不将人员号猜测为工作号。
func (x *rosterSession) noteReceiptKey(c *ent.HcmCommand, event *ent.HcmEvent) (string, error) {
	var log struct {
		Receipt json.RawMessage // 人员旧件为对象，按工作密封的回执仅存工作与版号。
	}
	if c.Outcome != "COMPLETED" || json.Unmarshal(event.Details, &log) != nil {
		return "", roles.ErrNotFound
	}
	if strings.HasPrefix(c.ObjectKey, "EMPLOYMENT:") {
		return x.employmentNoteKey(c, log.Receipt)
	}
	var old noteReceipt
	if json.Unmarshal(log.Receipt, &old) != nil || old.Result != c.ResultRef {
		return "", roles.ErrNotFound
	}
	// 旧事件必须有完整工作摘要，避免同人另一雇佣取得回执。
	for key, line := range x.rows {
		if line.person != nil && c.ObjectKey == fmt.Sprintf("PERSON:%d", line.person.ID) && line.noteWork() == old.Work {
			return key, nil
		}
	}
	return "", roles.ErrNotFound
}

// employmentNoteKey 当前页按雇佣主键查主职，历史其他段、支援和兼岗均不接收回执。
func (x *rosterSession) employmentNoteKey(c *ent.HcmCommand, raw json.RawMessage) (string, error) {
	var ref string
	if json.Unmarshal(raw, &ref) != nil || ref != c.ResultRef {
		return "", roles.ErrNotFound
	}
	for key, line := range x.rows {
		if line.primary && line.employment > 0 && c.ObjectKey == fmt.Sprintf("EMPLOYMENT:%d", line.employment) {
			return key, nil
		}
	}
	return "", roles.ErrNotFound
}

// replayEmploymentNote 沿原受理命令和绑定查回该工作版本；新版本不能替代原版。
func (x *rosterSession) replayEmploymentNote(c *ent.HcmCommand, line *rosterLine) (*api.PersonnelRosterItem, error) {
	edition, err := x.priorNoteEdition(c.ID, line.employment)
	if err != nil {
		return nil, err
	}
	if c.ResultRef != fmt.Sprintf("%s:%d", c.ObjectKey, edition) {
		return nil, roles.ErrNotFound
	}
	return x.noteReply(line, edition)
}
