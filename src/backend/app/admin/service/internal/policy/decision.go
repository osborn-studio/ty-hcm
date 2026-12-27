package policy

// 决策原因使用稳定字符串，供真实访问与授权模拟共同解释结果。
const (
	ReasonInvalidRequest  = "INVALID_REQUEST"   // 请求身份、对象或自然人信息无效
	ReasonSelfReview      = "SELF_REVIEW"       // 经办人与复核人为同一自然人
	ReasonExplicitDeny    = "EXPLICIT_DENY"     // 适用的显式拒绝命中
	ReasonNoCompleteGrant = "NO_COMPLETE_GRANT" // 没有单份授权完整覆盖请求
	ReasonAllowed         = "ALLOWED"           // 单份完整授权批准请求
)

// Decision 解释一笔请求的允许状态、原因及原授权切片下标。
type Decision struct {
	Allowed bool   // 是否允许办理
	Reason  string // 稳定决策原因
	Index   int    // 实际允许或拒绝的原切片下标，未命中为 -1
}

// Decide 独立核对每份授权，保留首个完整批准并确保显式拒绝优先。
func Decide(r Request, grants []Grant) Decision {
	// 无效请求不进入授权匹配，并进一步识别自然人自审。
	if !valid(r) {
		return invalidDecision(r)
	}
	return decideGrants(r, grants)
}

// QualifiesStep 仅在配置人事审批规则且尚无具体原单时核对候选资格，不能据此办理单据。
func QualifiesStep(r Request, grants []Grant) bool {
	if !validScope(r) || r.Menu != "personnel" || r.State != "PENDING" || r.Actor == "" || r.Maker != "" || r.Node == "" || len(r.Fields) == 0 {
		return false
	}
	if r.Flow != "approve" && r.Flow != "review" && r.Flow != "confirm" {
		return false
	}
	return decideGrants(r, grants).Allowed
}

// decideGrants 完整覆盖与显式拒绝在规则配置和实际办理时采用同一口径。
func decideGrants(r Request, grants []Grant) Decision {
	allowedIndex := -1
	for index, grant := range grants {
		// 单份授权独立判定，禁止把多份不完整授权拼接。
		decision, matched := grantDecision(r, grant, index)
		if !matched {
			continue
		}
		// 任意适用拒绝都覆盖此前或此后的完整批准。
		if !decision.Allowed {
			return decision
		}
		if allowedIndex < 0 {
			allowedIndex = index
		}
	}
	return completeDecision(allowedIndex)
}

// invalidDecision 区分请求格式无效与需要回避的自然人自审。
func invalidDecision(r Request) Decision {
	if selfReview(r) {
		return Decision{Reason: ReasonSelfReview, Index: -1}
	}
	return Decision{Reason: ReasonInvalidRequest, Index: -1}
}

// grantDecision 返回一份适用授权的决策及是否实际命中。
func grantDecision(r Request, grant Grant, index int) (Decision, bool) {
	// 上下文、动作、流程、状态与有效期必须同时匹配。
	if !grant.matches(r) {
		return Decision{}, false
	}
	// 拒绝按既有上限规则判定，个人对象范围为空不影响拒绝。
	if grant.Deny && grant.denies(r) {
		return Decision{Reason: ReasonExplicitDeny, Index: index}, true
	}
	// 批准必须由这一份授权覆盖菜单、字段与全部对象。
	if !grant.Deny && grant.covers(r) {
		return Decision{Allowed: true, Reason: ReasonAllowed, Index: index}, true
	}
	return Decision{}, false
}

// completeDecision 将首个完整批准下标转换为最终决策。
func completeDecision(index int) Decision {
	if index >= 0 {
		return Decision{Allowed: true, Reason: ReasonAllowed, Index: index}
	}
	return Decision{Reason: ReasonNoCompleteGrant, Index: -1}
}

// selfReview 仅识别复核类流程中非空且重复的自然人键。
func selfReview(r Request) bool {
	if r.Flow == "" || r.Flow == "submit" || r.Flow == "withdraw" {
		return false
	}
	return r.Actor != "" && r.Actor == r.Maker
}
