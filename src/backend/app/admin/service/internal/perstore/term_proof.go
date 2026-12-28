// 异动采用经批准且摘要一致的原件，锁期与后续安排从独立核对记录读取。
package perstore

import (
	"context"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"time"
)

// TermProof 只保存目标和版本引用。
type TermProof struct {
	Resolution      *ResolutionProof `json:"resolution,omitempty"`      // 仅供身份更正原件
	Items           []ExitItem       `json:"items,omitempty"`           // 离职核准清单
	Last            string           `json:"last,omitempty"`            // 离职最后工作日，或兼岗、支援最后业务日
	Segment         string           `json:"segment,omitempty"`         // 提前结束的原兼岗或支援段
	Submitted       string           `json:"submitted,omitempty"`       // 提前结束的实际首次提交日
	NaturalLast     string           `json:"naturalLast,omitempty"`     // 提前结束前的自然止日
	ParentSegment   string           `json:"parentSegment,omitempty"`   // 核准派出段
	ParentOccupancy string           `json:"parentOccupancy,omitempty"` // 原额引用
	Share           string           `json:"share,omitempty"`           // 额外任职的批准份额
	Amount          string           `json:"amount,omitempty"`          // 核准精确数量
	// 原始批准行与实际雇佣
	Target  *TransferTarget `json:"target,omitempty"` // 接收依据仅供调动
	Book    string          `json:"bookId"`           // 账套
	Company string          `json:"company"`          // 雇主
	Job     string          `json:"employmentNo"`     // 雇佣号
	Store   string          `json:"store"`            // 任职门店
	Axis    string          `json:"axis"`             // 属性轴
	Day     string          `json:"effectiveOn"`      // 生效首日
	// 未正式核准的调薪只产生交接。
	Value     string `json:"value"`     // 正式版本
	Proof     string `json:"approval"`  // 待遇批准号
	Service   string `json:"service"`   // 被核准的服务
	Authority string `json:"authority"` // 本地处理
	Owner     string `json:"owner"`     // 交接接收方
}

// termPeriod 按雇佣单独核对，缺少确认一律不覆盖。
type termPeriod struct {
	Book      string `json:"bookId"`        // 适用账套
	Company   string `json:"company"`       // 雇主
	Job       string `json:"employmentNo"`  // 目标雇佣
	Locked    string `json:"lockedThrough"` // 已锁最后一日
	Scheduled string `json:"scheduledFrom"` // 已有后续调整
	Reviewed  bool   `json:"reviewed"`      // 明确核过
}

// TermOrigin 在生效日查唯一有效批准行，正文不得混入额外字段。
func (q Lookup) TermOrigin(ctx context.Context, db *ent.Client, axis string) (TermProof, *ent.HcmPerPolicy, error) {
	var t TermProof
	_, service := termSourceKind(axis)
	row, err := q.policy(ctx, db, "APPROVAL", TermPolicyKey(axis, q.Key))
	if err != nil {
		return t, nil, err
	}
	if decode(row.Spec, &t) != nil || row.RevisionNo != q.Version || t.Axis != axis || t.Book != fmt.Sprint(q.Book) || t.Store != q.Store || t.Day != q.Day.Format(time.DateOnly) {
		return TermProof{}, nil, roles.ErrConflict
	}
	// 旧批准不能覆盖另一个目标或其他执行方。
	if t.Service != service || !t.assignmentFields() || t.Authority != "LOCAL" || !per.TermReference(t.Job) || !per.TermReference(t.Owner) || !per.TermReference(t.Company) {
		return TermProof{}, nil, roles.ErrConflict
	}
	if t.Axis != "PAY_BASIS" && t.Proof != "" {
		return TermProof{}, nil, roles.ErrConflict
	}
	return t, row, nil
}

// TermPolicyKey 锁前发现和锁内读取使用同一核准来源键。
func TermPolicyKey(axis, key string) string { prefix, _ := termSourceKind(axis); return prefix + key }

// termSourceKind 调动必须由独立接收来源批准。
func termSourceKind(axis string) (string, string) {
	if axis == "RESOLUTION" {
		return "resolution-", "PER_RESOLUTION"
	}
	if axis == "EXIT" {
		return "exit-", "PER_EXIT"
	}
	// 其余异动仍按原业务入口区分。
	if axis == "SECONDMENT" || axis == "PART_TIME" {
		return "additional-", "PER_ADDITIONAL"
	}
	if axis == "TRANSFER" {
		return "transfer-", "PER_TRANSFER"
	}
	return "term-", "PER_TERM"
}

// TermPeriod 在每次重新送审和执行前复核独立锁期依据。
func (q Lookup) TermPeriod(ctx context.Context, db *ent.Client, t TermProof) (string, error) {
	row, err := q.policy(ctx, db, "APPROVAL", "term-period-"+t.Job)
	if err != nil {
		return "", err
	}
	var v termPeriod
	if decode(row.Spec, &v) != nil || !v.Reviewed || v.Book != t.Book || v.Job != t.Job || v.Company != t.Company {
		return "", roles.ErrConflict
	}
	// 不使用宿主机日期，不以空值推断已解锁。
	if v.Locked != "" {
		if _, err = per.BusinessPeriod(v.Locked, v.Locked); err != nil || t.Day <= v.Locked {
			return "", roles.ErrConflict
		}
	}
	if v.Scheduled != "" {
		return "", roles.ErrConflict
	}
	return row.Digest, nil
}
