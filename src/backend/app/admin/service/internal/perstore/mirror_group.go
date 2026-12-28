// 跨账套独立核对只消费已有镜像，资格齐备后才形成一组决定。
package perstore

import (
	"context"
	"slices"
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/roles"
)

// MirrorRevision 用登记组和预期版本定位一份真实镜像修订。
type MirrorRevision struct {
	Tenant   int64 `json:"tenant"`   // 企业
	Group    int64 `json:"group"`    // 登记组
	Book     int64 `json:"book"`     // 业务账套
	Case     int64 `json:"case"`     // 原单
	Revision int64 `json:"revision"` // 镜像修订
	Expected int64 `json:"expected"` // 修订和待核事项的期望版本
}

// MirrorArea 是一份授权必须独立覆盖的公司、账套和门店。
type MirrorArea struct {
	Book    int64  `json:"book"`    // 业务账套
	Company string `json:"company"` // 公司
	Store   int64  `json:"store"`   // 门店
}

// MirrorLine 是调用方从冻结 item 解出并在企业锁内核实的一条明细范围。
type MirrorLine struct {
	Line   int64        `json:"line"`   // import_line 标识
	Item   int64        `json:"item"`   // 冻结 item 标识
	Digest string       `json:"digest"` // 冻结 item 摘要
	Areas  []MirrorArea `json:"areas"`  // 本条明细的全部门店，调动含接收店
}

// MirrorAuthority 保存权限层已核实的一份授权及实际身份。
type MirrorAuthority struct {
	Action    string       // 已核准动作
	Basis     string       // 授权和委托版本凭据
	Actor     string       // 实际自然人根键
	Principal string       // 被代理人根键
	Member    int64        // 实际成员
	Binding   int64        // 当前绑定
	Command   int64        // 本账套办理命令
	Areas     []MirrorArea // 同一授权覆盖的完整范围
}

// MirrorReview 每个镜像分别提供办理、核对和全组回避依据。
type MirrorReview struct {
	Revision MirrorRevision  // 真实镜像
	Lines    []MirrorLine    // 从冻结原件逐行解出的全量门店
	Maker    MirrorAuthority // 原办理来源
	Checker  MirrorAuthority // 独立核对来源
	Excluded []string        // 历次经办、本人及代理双方根键
}

// mirrorLoaded 是同一事务中回读并验证的一份镜像。
type mirrorLoaded struct {
	input    MirrorReview            // 锁内核权输入
	docket   *ent.HcmPerDocket       // 真实办理范围
	revision *ent.HcmRevision        // 冻结修订
	review   *ent.HcmPerReview       // 本账套待核事项
	lines    []*ent.HcmPerImportLine // 本修订全量明细
}

// DecideMirrorGroup 在统一企业锁内核对已有镜像。调用方须在同一锁内从冻结原件解出全部门店，
// 核实每方单份授权后传入，发生任何错误均须回滚调用事务。
func DecideMirrorGroup(ctx context.Context, tx *ent.Tx, actor roles.Actor, rows []MirrorReview) (string, error) {
	return mirrorVerdict{state: "APPROVED"}.decide(ctx, tx, actor, rows)
}

// mirrorVerdict 只从已验明的名单核对入口选择退回，普通镜像仍只能批准。
type mirrorVerdict struct {
	state  string // 全部镜像的统一决定
	reason string // 退回原修订的核实原因
}

// decide 独立核对及退回共用企业锁、实名和所有镜像的完整性检查。
func (v mirrorVerdict) decide(ctx context.Context, tx *ent.Tx, actor roles.Actor, rows []MirrorReview) (string, error) {
	if tx == nil || len(rows) == 0 {
		return "", flow.ErrInvalid
	}
	// 镜像必须属于本次持锁的企业，不能借用别家企业的锁和核权时刻。
	if int64(actor.TenantID) != rows[0].Revision.Tenant {
		return "", flow.ErrForbidden
	}
	if _, err := roles.LockPersonnel(ctx, tx, actor, roles.AccountOperation{}); err != nil {
		return "", err
	}
	// 企业锁后只取一次数据库时间，门店有效期和落库决定共用。
	now, err := roles.CurrentTime(ctx, tx, actor.TenantID)
	if err != nil {
		return "", err
	}
	return v.decideMirrors(ctx, tx, rows, now)
}

// decideMirrors 先核齐全组事实，再写入同一时刻的决定。
func (v mirrorVerdict) decideMirrors(ctx context.Context, tx *ent.Tx, rows []MirrorReview, now time.Time) (string, error) {
	group, err := loadMirrorGroup(ctx, tx, rows, now)
	if err != nil {
		return "", err
	}
	group.verdict = v
	return group.commit(ctx, tx)
}

// validLines 仅接收本账套、具有真实原件标识和完整范围的明细。
func (r MirrorReview) validLines() bool {
	if len(r.Lines) == 0 {
		return false
	}
	// 调动时调用方须在锁内从原件解出两侧门店。
	for _, line := range r.Lines {
		if line.Line <= 0 || line.Item <= 0 || !digestText.MatchString(line.Digest) || len(line.Areas) == 0 {
			return false
		}
		for _, a := range line.Areas {
			if a.Book != r.Revision.Book || a.Store <= 0 || strings.TrimSpace(a.Company) == "" {
				return false
			}
		}
	}
	return true
}

// validRef 同组只能有一个企业和登记组，每账套恰一份镜像。
func (r MirrorRevision) validRef(tenant, group int64) bool {
	return r.Tenant > 0 && r.Tenant == tenant && r.Group > 0 && r.Group == group && r.Book > 0 && r.Case > 0 && r.Revision > 0 && r.Expected > 0
}

// covers 同一来源必须完整覆盖镜像的每侧范围，不能拼接不同账套授权。
func (a MirrorAuthority) covers(areas []MirrorArea) bool {
	if a.Action == "" || a.Basis == "" || strings.TrimSpace(a.Actor) == "" || a.Actor == a.Principal || a.Member <= 0 || a.Binding <= 0 || a.Command <= 0 || len(areas) == 0 {
		return false
	}
	allowed := make(map[MirrorArea]bool, len(a.Areas))
	for _, area := range a.Areas {
		allowed[area] = true
	}
	return !slices.ContainsFunc(areas, func(area MirrorArea) bool { return !allowed[area] })
}

// independent 实际人与被代理人均须回避，且办理与核对不得为同一自然人。
func (a MirrorAuthority) independent(excluded []string, other MirrorAuthority) bool {
	if slices.Contains(excluded, a.Actor) || a.Principal != "" && slices.Contains(excluded, a.Principal) {
		return false
	}
	own := []string{a.Actor, a.Principal}
	return !slices.Contains(own, other.Actor) && (other.Principal == "" || !slices.Contains(own, other.Principal))
}
