// 仅返回对原主岗的补齐方案。权限、兼岗和支援必须另行核准，封闭材料不能复用。
package perstore

import (
	"time"

	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// exitPending 随更正同时成立的新批准，来源由同一写入中的原确认、受理和更正串联。
type exitPending struct {
	issue       exitIssue      // 本次另立的受理身份。
	source      exitSource     // 后续确认只认本次提交人和新的有效安排。
	approver    flow.Actor     // 独立批准人和原绑定。
	approvalRef string         // 直接沿用本次批准依据。
	revision    flow.Revision  // 新单的已批准冻结修订。
	execution   flow.Execution // 新确认的独立指令。
}

// exitRestoreUse 仅在实际恢复时重核现值用途，不生成权限授权或材料解封。
type exitRestoreUse struct {
	card             string    // 沿用时只取已核实的最新卡引用。
	from             time.Time // 现卡用途最早从实际办理时刻起算。
	supplement       bool      // 已封闭资料恢复后另走补件。
	recheckEntry     bool      // 他司未送审入职重新确认资料。
	invalidateReview bool      // 他司未完成的旧范围核卡作废。
}

// exitRestoreWrite 原确认不变，新单与本次更正唯一关联，不向调用方提供分步办理动作。
type exitRestoreWrite struct {
	original   exitConfirmed   // 沿用首次原因和既有交接链的来源。
	correction exitIssue       // 实际生效的更正受理。
	state      string          // 更正的执行结果。
	mode       string          // 只补历史、恢复主岗或恢复并回待确认。
	primary    string          // 唯一要补的主岗来源。
	period     orgfacts.Period // 补回在册和主岗的实际历史。
	capacity   orgfacts.Period // 应补的实际编制及待确认保留范围，免占时为空。
	clearFrom  string          // 仅补历史时更新清除起算日。
	pending    *exitPending    // 仅延后到今天或以后时另立。
	use        exitRestoreUse  // 恢复后的资料用途和他司重核建议。
}

// plan 各阶段先核实逐日补额，只有执行才分配待确认单。
func (q exitCorrection) plan(v exitRestoreView, from string) exitRestoreDecision {
	w := exitRestoreWrite{original: q.original, correction: q.change, primary: v.primary.Segment, state: "APPLIED"}
	if !w.cover(q, v, from) {
		return exitRestoreDecision{action: v.unavailable()}
	}
	if v.stage == "SUBMIT" || v.stage == "APPROVE" {
		return exitRestoreDecision{action: v.stage}
	}
	// 历史不开放任何现值用途。恢复不重建旧授权和其他任职段。
	if !v.basis.includesRecovery {
		w.mode, w.clearFrom = "HISTORY", w.period.Until
	} else {
		w.mode, w.use = "RESTORE", v.uses()
		if !q.revoke && !w.issue(q, v) {
			return exitRestoreDecision{action: "REJECT"}
		}
	}
	return exitRestoreDecision{action: "APPLY", write: &w}
}

// cover 补齐从原失效日开始的主岗和原有实占。未确认不能在新末日一过就把编制另给他人。
func (w *exitRestoreWrite) cover(q exitCorrection, v exitRestoreView, from string) bool {
	w.period = orgfacts.Period{From: from, Until: v.dates.Until}
	if !q.revoke {
		last, err := per.BusinessPeriod(q.last, q.last)
		if err != nil {
			return false
		}
		w.period.Until = last.Until
	}
	// 原自然止日已到时不能写入零天的恢复记录。
	if _, _, err := per.BusinessDates(w.period, true); err != nil {
		return false
	}
	// 实占只补差额，保留范围由编制接口在锁内核清。
	if v.occupancy == "EXEMPT" {
		return v.capacity == (orgfacts.Period{})
	}
	w.capacity = w.period
	if v.basis.includesRecovery {
		w.capacity.Until = v.dates.Until
	}
	return v.occupancy == "OCCUPIED" && v.capacity == w.capacity
}

// uses 甲恢复后仅能按新范围重核乙的现卡，补回历史不追补资料查看权。
func (v exitRestoreView) uses() exitRestoreUse {
	u := exitRestoreUse{card: v.basis.card, supplement: v.sealed, invalidateReview: v.otherCardReview}
	if u.card != "" {
		u.from = v.at
	}
	u.recheckEntry = v.impactsEntry && (v.otherEntry == "DRAFT" || v.otherEntry == "RETURNED")
	return u
}

// issue 新修订不得复用任何一份旧受理或执行，生成失败时整组判定作废。
func (w *exitRestoreWrite) issue(q exitCorrection, v exitRestoreView) bool {
	n := v.fresh
	if !n.valid() || !n.separate(q.original.issue) || !n.separate(q.change) {
		return false
	}
	s := q.original.source
	// 只沿用原离职工作和原因，责任与执行均改为本次批准。
	s.submitter, s.principal, s.effect, s.basisDigest = q.submitter.actor, q.submitter.principal, n.effect, n.effect.InputDigest
	a := &s.arrangement
	a.State, a.LastDay, a.RevisionID, a.CutoffEpoch, a.SubmitBindingID = "PENDING", q.last, n.revisionID, 1, s.submitter.BindingID
	st, err := a.At(v.at)
	if err != nil || st.OffRoster {
		return false
	}
	// 直接采用本次批准，没有二审节点和二次派发。
	basis := q.rule
	basis.Digest, basis.EffectiveAt = n.effect.InputDigest, st.Cutoff
	r := flow.Revision{Number: 1, Version: 1, State: "APPROVED", Owner: s.submitter, Submitter: s.submitter, Frozen: basis}
	e := flow.Execution{Identity: n.effect, State: "READY", Version: 1, DueAt: st.Cutoff, InitiatorKey: s.submitter.PersonKey}
	w.mode = "PENDING"
	w.pending = &exitPending{issue: n, source: s, approver: q.approver.actor, approvalRef: q.approvalRef, revision: r, execution: e}
	return true
}
