// 人工核结只认登记事项本版的责任身份、办结依据与受理命令，不借用初始待核引用。
package data

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// manualLedger 责任登记、改派和人工核结只按本事项的真实发生顺序核对。
type manualLedger struct {
	evidence map[int64][]*ent.HcmPerEvidence // 事项下按写入顺序排列的证据
	commands map[int64]*ent.HcmCommand       // 已完成的人工办结命令
	aliases  map[string]string               // 与办理入口同源的身份归并
}

// manualClosures 一次读取本企业办结命令，未完成或缺少独立结论的项保持待核。
func (f *retentionBatch) manualClosures(ctx context.Context, tx *ent.Tx, proofs []*ent.HcmPerEvidence) error {
	ledger, ids := manualProofs(proofs)
	if len(ids) == 0 {
		return nil
	}
	cmds, err := tx.HcmCommand.Query().Where(c.TenantID(f.tenant), c.IDIn(ids...), c.ActionCode("PER_FOLLOWUP_CLOSE"), c.Outcome("COMPLETED")).All(ctx)
	if err != nil {
		return err
	}
	ledger.commands = retentionIndex(cmds, func(v *ent.HcmCommand) int64 { return v.ID })
	ledger.aliases, err = tenantAliases(ctx, tx, f.tenant)
	if err != nil {
		return err
	}
	// 旧版更正与外部交接继续由各自的规则核实。
	f.manual = map[int64]bool{}
	for _, item := range f.items {
		if item.Routing == "MANUAL" && item.Status == "CLOSED" && item.SupersededAt == nil {
			f.manual[item.ID] = ledger.closed(item)
		}
	}
	return nil
}

// manualProofs 仅登记和人工核查参与责任及办结验证。
func manualProofs(rows []*ent.HcmPerEvidence) (manualLedger, []int64) {
	ledger := manualLedger{evidence: map[int64][]*ent.HcmPerEvidence{}}
	var ids []int64
	for _, row := range rows {
		if row.ProofKind == nil || row.FollowupID == nil {
			continue
		}
		// 只按办结和改派证据收集命令编号。
		switch *row.ProofKind {
		case "MANUAL_CHECK":
			ids = append(ids, row.CommandID)
		case "REGISTER":
		default:
			continue
		}
		id := *row.FollowupID
		ledger.evidence[id] = append(ledger.evidence[id], row)
	}
	return ledger, ids
}

// closed 登记后可改派，其他动作不能替代当前责任人的唯一办结。
func (l manualLedger) closed(item *ent.HcmPerFollowup) bool {
	rows := l.evidence[item.ID]
	if len(rows) < 2 || *rows[0].ProofKind != "REGISTER" || !registeredPeriod(item, rows[0]) {
		return false
	}
	var owner FollowupOwner
	for i, ev := range rows {
		if !sameManualItem(item, ev, i) {
			return false
		}
		// 除末条核结外，只允许登记或有效改派，不覆盖上一次办结。
		if i == len(rows)-1 {
			return l.authorized(owner, ev) && closeEvidence(item, ev) && closeCommand(item, ev, l.commands[ev.CommandID])
		}
		next, err := recordedOwner(ev, item.OwnerMember)
		if err != nil || !next.valid() {
			return false
		}
		owner = next
	}
	return false
}

// sameManualItem 仅在首项登记后接受本人本版人工核查。
func sameManualItem(item *ent.HcmPerFollowup, ev *ent.HcmPerEvidence, i int) bool {
	return ev.BookID == item.BookID && ev.RevisionID == item.RevisionID && ev.Edition == item.Edition && (i == 0 || *ev.ProofKind == "MANUAL_CHECK")
}

// registeredPeriod 日项必须核到同一覆盖日，离职直接登记的无日项只认同一事项。
func registeredPeriod(item *ent.HcmPerFollowup, ev *ent.HcmPerEvidence) bool {
	var b struct {
		Item    string `json:"item"`    // 登记事项
		Day     string `json:"day"`     // 实际期间
		Edition int64  `json:"edition"` // 登记版次
	}
	if json.Unmarshal(ev.Basis, &b) != nil || b.Item != item.ItemKey || b.Edition != item.Edition {
		return false
	}
	if item.FromDay == nil {
		return item.UntilDay == nil && (b.Day == "" || b.Day == "NONE")
	}
	return item.UntilDay != nil && item.FromDay.AddDate(0, 0, 1).Equal(*item.UntilDay) && b.Day == followupPeriod(item)
}

// authorized 办结人必须仍是当时责任成员及绑定，归并身份沿用正式办理规则。
func (l manualLedger) authorized(owner FollowupOwner, ev *ent.HcmPerEvidence) bool {
	root := perstore.PolicyPerson(owner.Key, l.aliases)
	return owner.Member == ev.MemberID && owner.Binding == ev.BindingID && root != "" && root == perstore.PolicyPerson(ev.ActorKey, l.aliases)
}

// closeEvidence 重建写方规范 JSON 摘要，数据库 JSON 字段顺序不作为证据。
func closeEvidence(item *ent.HcmPerFollowup, ev *ent.HcmPerEvidence) bool {
	if ev.ProofKey == nil || ev.ReplyTo != nil || !perstore.FollowupRef(item.ProofRef) {
		return false
	}
	key := closeProofKey(item.ID, item.Edition, item.ProofRef)
	if *ev.ProofKey != key || ev.EventKey != sumText([]byte(fmt.Sprintf("%d/MANUAL_CHECK/%s", item.ID, key))) {
		return false
	}
	var b map[string]string
	if json.Unmarshal(ev.Basis, &b) != nil || len(b) != 3 || b["action"] != "CLOSE" || b["proof"] != item.ProofRef || b["edition"] != fmt.Sprint(item.Edition) {
		return false
	}
	raw, err := json.Marshal(b)
	return err == nil && sumText(raw) == ev.Digest
}

// closeCommand 对照正式受理摘要中的原案、修订、事项、版次、提交前并发版与受控引用。
func closeCommand(r *ent.HcmPerFollowup, ev *ent.HcmPerEvidence, cmd *ent.HcmCommand) bool {
	if cmd == nil || r.Version < 2 || cmd.BookID == nil || *cmd.BookID != r.BookID || cmd.ObjectKey != fmt.Sprintf("case:%d", r.CaseID) || cmd.ResultRef != fmt.Sprint(r.ID) {
		return false
	}
	user, ok := strings.CutSuffix(cmd.ActorKey, fmt.Sprintf(":m:%d:b:%d", ev.MemberID, ev.BindingID))
	id, err := strconv.ParseUint(strings.TrimPrefix(user, "u:"), 10, 32)
	if !ok || err != nil || id == 0 || user != fmt.Sprintf("u:%d", id) {
		return false
	}
	// 入口的三个所见版本字段均按原始十进制字符串参与摘要。
	raw, err := json.Marshal([]any{cmd.ActionCode, r.TenantID, r.BookID, r.CaseID, r.ID, r.RevisionID, fmt.Sprint(r.ID), fmt.Sprint(r.Edition), fmt.Sprint(r.Version - 1), r.ProofRef})
	return err == nil && sumText(raw) == cmd.RequestDigest
}
