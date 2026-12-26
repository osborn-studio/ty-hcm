// 同名核验逐候选复查经办回避、授权来源和证据，整组回原步骤。
package perstore

import "go-wind-admin/app/admin/service/internal/per"

// NameCheck 证据标志来自当前修订、任务池和逐件核看记录，不接收页面布尔值。
type NameCheck struct {
	Candidate    int64            // 被核对的原档
	Version      int64            // 候选版本
	Set          string           // 核对时整组摘要
	Grant        per.ProfileGrant // 当前重新核准的资格
	Bound        int64            // 核对时绑定
	Source       string           // 核对时权限及代理版本
	Proof        int64            // 同修订证据
	Reason       int64            // 说明引用
	Verdict      string           // 当面核对意见
	NewID        bool             // 已查本人新证
	Allowed      bool             // 对现有原件有权
	Viewed       bool             // 已核对候选原件
	MissingProof bool             // 未收取或已清除依据
	Marker       bool             // 已核对标记
	Register     bool             // 已核对原名册
	History      bool             // 已核对工号经历
}

// nameGroup 同代候选集合只构建一次，任何候选均参与回避。
type nameGroup struct {
	digest   string              // 有序全组依据
	index    map[int64]Candidate // 原号到待核项
	excluded []string            // 历次参与人和全组自然人
	aliases  map[string]string   // 现归属别名
}

// group 只允许弱匹配进入同名核对。
func (s CandidateSet) group() nameGroup {
	g := nameGroup{digest: s.Digest(), aliases: s.Aliases, index: map[int64]Candidate{}}
	g.excluded = append([]string{s.Subject}, s.Handlers...)
	g.excluded = append(g.excluded, s.Roster...)
	for _, row := range s.Rows {
		if row.Strong {
			return nameGroup{}
		}
		g.index[row.ID] = row
		g.excluded = append(g.excluded, row.Person, row.Owner)
	}
	return g
}

// Check 入池和核实前以相同全集判断，不能用另一候选的凭据。
func (s CandidateSet) Check(k NameCheck) string {
	return s.group().check(k)
}

// check 当前版本不符时废旧组，个别来源失权时只转交。
func (g nameGroup) check(k NameCheck) string {
	r, ok := g.index[k.Candidate]
	if !ok || g.digest == "" || g.digest != k.Set || k.Version != r.Version {
		return "STALE"
	}
	if !r.Visible || !k.Grant.Covers("checkName", r.Works) || !k.Grant.Independent(g.aliases, g.excluded) {
		return "TRANSFER"
	}
	if k.Bound != k.Grant.Binding || k.Source != k.Grant.Authority || r.Photo == "AVAILABLE" && !k.Allowed {
		return "TRANSFER"
	}
	return k.prove(r.Photo)
}

// prove 未收和已清必须有凭据，未知用途不能借用。
func (k NameCheck) prove(photo string) string {
	switch photo {
	case "AVAILABLE":
		if !k.Viewed {
			return "SUPPLEMENT"
		}
	// 例外情形须证明未收或到期清除。
	case "NEVER", "PURGED":
		if !k.MissingProof || !k.Marker || !k.Register || !k.History {
			return "SUPPLEMENT"
		}
	default:
		return "VERIFY"
	}
	if !k.NewID || k.Reason <= 0 || k.Proof <= 0 || k.Verdict != "SAME" && k.Verdict != "DIFFERENT" {
		return "SUPPLEMENT"
	}
	return k.Verdict
}

// Resume 逐人对齐，同人核证，全部异人才沿原步骤，不重置审批或取代查验。
func (s CandidateSet) Resume(checks []NameCheck, step string) string {
	g := s.group()
	if g.digest == "" || len(checks) == 0 || len(checks) != len(g.index) {
		return "REVIEW"
	}
	// 每位候选恰好核对一次。
	for _, k := range checks {
		switch result := g.check(k); result {
		case "SAME":
			return "VERIFY_ID"
		case "STALE":
			return "REVIEW"
		case "DIFFERENT":
			delete(g.index, k.Candidate)
		default:
			return result
		}
	}
	return resumeNameStep(step)
}

// resumeNameStep 只沿用原单当前步骤，未知状态不放行。
func resumeNameStep(step string) string {
	switch step {
	case "VERIFY", "PENDING_ARRIVAL", "BLOCKED", "APPROVED":
		return step
	default:
		return "REVIEW"
	}
}
