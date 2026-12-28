// 企业查重先冻结全集，核对页只能获得当前双方获权的结果。
package perstore

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"

	"go-wind-admin/app/admin/service/internal/per"
)

// Candidate 仅供持锁计算，候选原号和归并后的现根分别参与版本核对。
type Candidate struct {
	ID          int64        // 命中的原档
	Root        int64        // 现根
	Version     int64        // 原档版本
	RootVersion int64        // 根版本
	Person      string       // 原自然人
	Owner       string       // 现根自然人
	Strong      bool         // 经核定的证件归属
	Visible     bool         // 当前身份对该候选的可见性
	Photo       string       // 合法原件用途状态
	History     []NamePeriod `json:"-"` // 仅本次核对人可读的雇佣期间，不改变共同候选摘要
	Works       []int64      // 本对候选应核范围，服务按稳定顺序装入
}

// CandidateSet 从原单、人员和接手记录重建，不对外返回。
type CandidateSet struct {
	Tenant     int64             // 企业
	Book       int64             // 原单账套
	Revision   int64             // 修订
	Epoch      int64             // 同名组代
	Binding    int64             // 当前经办绑定
	Basis      string            // 证件、姓名、归属及原单依据版本摘要
	Subject    string            // 本人
	Handlers   []string          // 历次经办及其委托方
	Roster     []string          // 同组名单
	Aliases    map[string]string // 归并映射
	Rows       []Candidate       // 未按可见性裁剪的候选
	Unresolved bool              // 在办登记、旧号或归属冲突
}

// MatchProjection 唯一可信命中仅供授权服务沿用，其余不携带根号。
type MatchProjection struct {
	State string // 匹配状态
	Root  int64  // 可见且唯一的根
}

// Project 不可见、资料矛盾、无法判定统一转交。
func (s CandidateSet) Project() MatchProjection {
	pending := MatchProjection{State: "PENDING"}
	if !s.valid() {
		return pending
	}
	var strong, weak []int64
	// 有一位不可见即停止整组投影。
	for _, r := range s.Rows {
		if !r.Visible {
			return pending
		}
		weak = append(weak, r.Root)
		if r.Strong {
			strong = append(strong, r.Root)
		}
	}
	return projectRoots(strong, weak)
}

// projectRoots 同一根的多个原号仍是同人，多根冲突统一转交。
func projectRoots(strong, weak []int64) MatchProjection {
	state, ids := per.ClassifyMatch(strong, weak)
	if state == "UNIQUE" {
		return MatchProjection{State: state, Root: ids[0]}
	}
	if state == "CONFLICT" {
		return MatchProjection{State: "PENDING"}
	}
	return MatchProjection{State: state}
}

// valid 错根、漏版本或重复候选均不能按新人继续。
func (s CandidateSet) valid() bool {
	if s.Unresolved || s.Tenant <= 0 || s.Book <= 0 || s.Revision <= 0 || s.Epoch <= 0 || s.Binding <= 0 || s.Basis == "" || s.Subject == "" || len(s.Handlers) == 0 {
		return false
	}
	seen := map[int64]bool{}
	for _, r := range s.Rows {
		if !r.identified() || seen[r.ID] {
			return false
		}
		seen[r.ID] = true
	}
	return true
}

// identified 只有原档和当前根均已核准时才可进入本轮核对。
func (r Candidate) identified() bool {
	return r.ID > 0 && r.Root > 0 && r.Version > 0 && r.RootVersion > 0 && r.Person != "" && r.Owner != ""
}

// Digest 绑定同代全集。权限按人重验，不以某次可见结果作为整组依据。
func (s CandidateSet) Digest() string {
	if !s.valid() {
		return ""
	}
	s.Rows = slices.Clone(s.Rows)
	slices.SortFunc(s.Rows, func(a, b Candidate) int { return cmp.Compare(a.ID, b.ID) })
	// 核对人不同不应改变被冻结的身份集合。
	for i := range s.Rows {
		s.Rows[i].Visible = false
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// NamePeriod 由业务授权限定到主职期间，记录本次实际核准的工作和任职版本。
type NamePeriod struct {
	Work    int64  // 工作
	Segment int64  // 主职段
	Version int64  // 主职版次
	From    string // 可见首日
	Until   string // 首个不可见日
}

// CheckWorks 在职工作不能被历史资格替换。无现职时仅用有独立授权的历史工作。
func (c Candidate) CheckWorks() []int64 {
	if len(c.Works) > 0 || c.Photo != "NEVER" && c.Photo != "PURGED" {
		return c.Works
	}
	var ids []int64
	for _, p := range c.History {
		if p.Segment > 0 && p.Version > 0 && p.From != "" && p.Until > p.From {
			ids = append(ids, p.Work)
		}
	}
	return ids
}
