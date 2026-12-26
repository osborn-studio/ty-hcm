// 政策择期和核准交接仅处理锁内取得的值副本，不负责查询、授权或发布。
package perstore

import (
	"encoding/json"
	"strings"

	// 复用业务日、半开期间和旧查询的错误分类。
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// policyScope 对应企业内政策排他键，具体适用范围由上游按配置核定。
type policyScope struct {
	tenantID int64  // 已授权企业
	kind     string // 受控政策分类
	key      string // 分类内规则号
}

// policyRef 绑定政策原号和不可替换的业务修订。
type policyRef struct {
	id       int64 // 政策原号
	revision int64 // 冻结修订号
}

// policyVersion 仅保留判定所需的版本事实，原始内容按不可变字符串传递。
type policyVersion struct {
	scope       policyScope     // 企业内政策范围
	ref         policyRef       // 本版原号与修订
	period      orgfacts.Period // 含生效日，不含首个失效日，空上界表示长期
	state       string          // 持久化政策状态
	closedBy    int64           // 唯一后继原号，零表示尚未收口
	maker       string          // 已归并别名的准备人自然人键
	checker     string          // 已归并别名的核准人自然人键
	spec        string          // 冻结的配置原文
	digest      string          // 原规范化对象摘要
	approvalRef string          // 原核准依据
}

// policySelection 旧读必须由服务端提供本次范围内已核准的精确引用。
type policySelection struct {
	scope        policyScope // 已授权的目标政策
	day          string      // 账套时区核定的业务日
	newWrite     bool        // 本次用于新写，禁止兼用旧读核准
	approvedRead policyRef   // 旧读许可绑定的原号及冻结版，新写留空
}

// policyReview 各项均取自独立核准事件及锁内重查结果。
type policyReview struct {
	checker     string // 当前有权复核的自然人键
	priorUnused bool   // 已核实前版从未被采用
	canVoid     bool   // 已按权核准同日作废
}

// policyChange 供同一事务先处理前版、再确认后版，失败时两版均为空。
type policyChange struct {
	prior policyVersion // 收口、保留或作废后的前版
	next  policyVersion // 核准后的待发布版本
}

// valid 只接受原政策分类和已映射的企业规则号。
func (s policyScope) valid() bool {
	// 不扩充原有分类，拒绝未知值。
	switch s.kind {
	case "APPROVAL", "NUMBER", "MATCH", "TEMPLATE":
		return s.tenantID > 0 && keys(s.key)
	default:
		return false
	}
}

// valid 核对已存半开期间，不能再给失效日加一天。
func (v policyVersion) valid() bool {
	// 校验业务版号和两个日历边界。
	_, _, err := per.BusinessDates(v.period, true)
	return err == nil && v.ref.id > 0 && v.ref.revision > 0 && v.scope.valid()
}

// hasEvidence 沿用旧查询的规范化摘要和核准依据检查。
func (v policyVersion) hasEvidence() bool {
	// 拒绝损坏的配置和空依据，不能用新计算的摘要补写原值。
	raw := []byte(v.spec)
	if strings.TrimSpace(v.approvalRef) == "" || !json.Valid(raw) {
		return false
	}
	// 按原查询的对象规范化方式校验内容。
	body, err := normalizedSpec(raw)
	return err == nil && string(body) != "null" && string(body) != "{}" && digest(body) == v.digest
}

// independent 核准身份按去重后的自然人比较，不能只看操作账号。
func (v policyVersion) independent() bool {
	return keys(v.maker, v.checker) && v.maker != v.checker
}

// matches 只计入同一企业规则下参与期间排他的两种状态。
func (q policySelection) matches(v policyVersion) (bool, error) {
	// 其他范围不参与当前规则的择期。
	if v.scope != q.scope {
		return false, nil
	}
	// 待核和已退出的版本不占用期间，未知状态拒绝。
	switch v.state {
	case "REQUESTED", "DECLINED", "VOIDED":
		return false, nil
	case "LEGACY", "CONFIRMED":
		// 校验合法期间再比较规范化业务日。
		if !v.valid() {
			return false, roles.ErrInvalid
		}
		return v.period.From <= q.day && (v.period.Until == "" || q.day < v.period.Until), nil
	default:
		return false, roles.ErrInvalid
	}
}

// selectVersion 先判定唯一覆盖，再验用途，避免旧读授权掩盖重叠。
func (q policySelection) selectVersion(rows []policyVersion) (policyVersion, error) {
	// 查询日按账套自然日校验。
	if _, err := per.BusinessPeriod(q.day, ""); err != nil || !q.scope.valid() {
		return policyVersion{}, roles.ErrInvalid
	}
	var hit policyVersion
	// 扫描全部同键候选，不按返回顺序取第一条。
	for _, row := range rows {
		// 畸形版本或双命中时丢弃已选结果。
		match, err := q.matches(row)
		if err != nil || (match && hit.ref.id != 0) {
			return policyVersion{}, roles.ErrConflict
		}
		// 恰好命中的版本保留原号和修订。
		if match {
			hit = row
		}
	}
	return q.authorize(hit)
}

// authorize 新写只采用已核版，历史引用不得追认成最新版本。
func (q policySelection) authorize(v policyVersion) (policyVersion, error) {
	// 断档时不向前或向后找最近一版。
	if v.ref.id == 0 {
		return policyVersion{}, roles.ErrNotFound
	}
	// 新写与按原号旧读互斥，旧读必须有本版的核准许可。
	if q.newWrite && (v.state != "CONFIRMED" || q.approvedRead != (policyRef{})) {
		return policyVersion{}, roles.ErrForbidden
	}
	// 旧读采用精确原号和版号，不得仅凭旧版状态放行。
	if !q.newWrite && q.approvedRead != v.ref {
		return policyVersion{}, roles.ErrForbidden
	}
	// 旧版不补造准备人和复核人，仍须验原始依据和摘要。
	if !v.hasEvidence() || (v.state == "CONFIRMED" && !v.independent()) {
		return policyVersion{}, roles.ErrConflict
	}
	return v, nil
}

// canFollow 两端必须为同一政策的不同修订，先前已交接的行不得再次参与。
func (next policyVersion) canFollow(prior policyVersion) bool {
	// 已核版的批准事实必须完整，后版须仍处于待核状态。
	if prior.state != "CONFIRMED" || next.state != "REQUESTED" || next.checker != "" {
		return false
	}
	// 原号不可复用，后继不能倒退到原修订或跨企业、跨规则。
	if prior.scope != next.scope || prior.ref.id == next.ref.id || prior.ref.revision >= next.ref.revision {
		return false
	}
	// 两版须有独立依据，旧版签认、原文及摘要均保持不变。
	return prior.closedBy == 0 && next.closedBy == 0 && prior.valid() && next.valid() &&
		prior.independent() && prior.hasEvidence() && next.hasEvidence()
}

// handover 只在副本上改动被本次核准允许的前版字段。
func (prior policyVersion) handover(next policyVersion, review policyReview) (policyVersion, error) {
	// 退回更早起日会改写已生效的历史。
	switch from := next.period.From; {
	case from < prior.period.From:
		return policyVersion{}, roles.ErrConflict
	case from == prior.period.From:
		// 同日起效须证实前版未采用，且已核准作废。
		if !review.priorUnused || !review.canVoid {
			return policyVersion{}, roles.ErrForbidden
		}
		prior.state = "VOIDED"
	case prior.period.Until == "":
		// 开放前版只收口一次，首个失效日正好是后版起日。
		prior.period.Until, prior.closedBy = from, next.ref.id
	case prior.period.Until != from:
		// 有限期必须原本相接，禁止延长填空或缩短消除重叠。
		return policyVersion{}, roles.ErrConflict
	}
	return prior, nil
}

// planPolicyHandover 只给出原子交接所需的值，锁、权限、依赖重验和发布由同一事务承担。
func planPolicyHandover(prior, next policyVersion, review policyReview) (policyChange, error) {
	// 核准前核实冻结版本及状态。
	if !next.canFollow(prior) {
		return policyChange{}, roles.ErrConflict
	}
	// 复核人由本次核准事件提供，禁止同人复核。
	next.checker = review.checker
	if !next.independent() {
		return policyChange{}, roles.ErrForbidden
	}
	// 先确认旧版能够无缝交接，再给出新核准结果。
	previous, err := prior.handover(next, review)
	if err != nil {
		return policyChange{}, err
	}
	// 前版校验已完成，保留新版本内容并确认状态。
	next.state = "CONFIRMED"
	return policyChange{prior: previous, next: next}, nil
}
