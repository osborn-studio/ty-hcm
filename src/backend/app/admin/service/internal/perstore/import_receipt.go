// 文件原行到业务账套的关联只在受信服务端组装，不能代替身份和授权核实。
package perstore

import (
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ImportRoute 文件位置和原业务键同时留存，修正行仍指前件。
type ImportRoute struct {
	Row    int    // 原文件物理行
	Book   int64  // 本行业务账套
	Origin string // 登记号或公司原号的企业内摘要
	Prior  int64  // 改错对应的上一条 import_line
}

// ImportGroup 一次提交只含一个人组，全部行共用真实受理账套。
type ImportGroup struct {
	Tenant int64         // 企业
	Book   int64         // 原批和组所在账套，必须有真实业务行
	Key    string        // 跨批稳定组键
	Digest string        // 核实内容摘要
	Prior  string        // 上次尝试
	Hire   bool          // 新人用本次草稿，名单用核对修订
	Lines  []ImportRoute // 其余账套由本行回指镜像
}

// ImportRef 原批、组、主体及同一次核对的固定关联。
type ImportRef struct {
	Tenant  int64  // 企业
	Book    int64  // 受理组真实账套
	Batch   int64  // 所属批次
	Group   int64  // 本账套组
	Attempt string // 各业务账套共用的尝试
	Key     string // 原组键
	Digest  string // 原组核实内容
}

// ImportAttempt 从已选组和原批的 item 重建，不从回执本身推断。
type ImportAttempt struct {
	Ref   ImportRef     // 原尝试
	Unit  ImportGroup   // 冻结的已选人组
	Items map[int]int64 // 物理行对应的原 item
}

// ImportMirror 由同一读事务联查业务账套子命令和对应修订。
type ImportMirror struct {
	Attempt      string // 子命令对应尝试
	Command      int64  // 子命令
	CommandBook  int64  // 子命令的账套
	CommandCase  int64  // 子命令的原单
	Revision     int64  // 本账套镜像修订
	RevisionBook int64  // 修订的账套
	RevisionCase int64  // 修订所属原单
	Use          string // 原受理用途，DRAFT 为本次草稿，REVIEW 为本次待核
}

// ImportLink 一条核实后的 import_line 联查结果。
type ImportLink struct {
	Ref    ImportRef    // 原文件所属批次、组和本次尝试
	Item   int64        // 原批文件项
	Route  ImportRoute  // 复核物理行、业务账套和前件
	Mirror ImportMirror // 本账套命令、修订
}

// ImportReceipt 批量回查到的原组结果。受理与采用须分别保留。
type ImportReceipt struct {
	Ref      ImportRef    // 查询归属
	State    string       // 已收、已采用或已证实未受理
	Case     int64        // 原组本账套真实原单
	Revision int64        // 原组本账套真实修订
	Lines    []ImportLink // 全组原件对应信息
}

// valid 防止空组、仅接收无业务行的组、错批及重用旧尝试。
func (a ImportAttempt) valid() bool {
	u, r := a.Unit, a.Ref
	if r.Tenant < 1 || r.Book < 1 || r.Batch < 1 || r.Group < 1 || r.Attempt == "" || r.Attempt == u.Prior {
		return false
	}
	if u.Tenant != r.Tenant || u.Book != r.Book || u.Key != r.Key || u.Digest != r.Digest {
		return false
	}
	return a.validRows()
}

// validRows 核实同一尝试中的业务行数量、原组键和逐行来源。
func (a ImportAttempt) validRows() bool {
	u, r := a.Unit, a.Ref
	// 同号新人只有本次一行，名单允许跨账套。
	n := len(u.Lines)
	if n == 0 || n > perfile.MaxRows || n != len(a.Items) || u.Hire && n != 1 {
		return false
	}
	return batchDigest.MatchString(r.Key) && batchDigest.MatchString(r.Digest) && a.routesValid()
}

// routesValid 原文件、业务键和前件都必须逐行唯一。
func (a ImportAttempt) routesValid() bool {
	used, previous := map[int64]bool{}, map[int64]bool{}
	keys := map[string]bool{}
	local := false
	for _, v := range a.Unit.Lines {
		id := a.Items[v.Row]
		if v.Row < 2 || v.Book < 1 || id < 1 || used[id] || keys[v.Origin] || !batchDigest.MatchString(v.Origin) {
			return false
		}
		// 修正整组每行都须回指原尝试的一条前件。
		if !v.priorValid(a.Unit.Prior, previous) {
			return false
		}
		used[id], keys[v.Origin], previous[v.Prior] = true, true, true
		local = local || v.Book == a.Unit.Book
	}
	return local
}

// priorValid 新组不得借前件，退组重报不得重复引用前件。
func (v ImportRoute) priorValid(attempt string, used map[int64]bool) bool {
	if attempt == "" {
		return v.Prior == 0
	}
	return v.Prior > 0 && !used[v.Prior]
}

// Match 核实全组已收凭据。不能以某一行或整批已结替代其他账套回执。
func (a ImportAttempt) Match(r ImportReceipt) error {
	if !a.valid() || r.Ref != a.Ref || r.State != "ACCEPTED" && r.State != "APPLIED" || len(r.Lines) != len(a.Items) {
		return roles.ErrConflict
	}
	routes := make(map[int64]ImportRoute, len(a.Items))
	for _, v := range a.Unit.Lines {
		routes[a.Items[v.Row]] = v
	}
	// 按 item 对应原行，允许联查换序，不允许漏行。
	mirrors := map[int64]ImportMirror{}
	for _, v := range r.Lines {
		if v.Ref != a.Ref || routes[v.Item] != v.Route || !v.paired(a.Unit.Hire, mirrors) {
			return roles.ErrConflict
		}
		delete(routes, v.Item)
	}
	return r.matchLocal(mirrors)
}

// paired 每个业务账套只接受一份对应本尝试及原单的子命令和镜像。
func (v ImportLink) paired(hire bool, mirrors map[int64]ImportMirror) bool {
	m, b := v.Mirror, v.Route.Book
	if b < 1 || m.Command < 1 || m.Revision < 1 || m.CommandCase < 1 || m.CommandCase != m.RevisionCase {
		return false
	}
	if m.CommandBook != b || m.RevisionBook != b || m.Attempt != v.Ref.Attempt {
		return false
	}
	// 用途按首次受理事实校验，不能用后续修订补齐缺口。
	if hire && m.Use != "DRAFT" || !hire && m.Use != "REVIEW" {
		return false
	}
	if old, ok := mirrors[b]; ok && old != m {
		return false
	}
	mirrors[b] = m
	return true
}

// matchLocal 原组只挂本账套真实修订，不能跨账套复用子命令或镜像。
func (r ImportReceipt) matchLocal(mirrors map[int64]ImportMirror) error {
	own := mirrors[r.Ref.Book]
	if own.Revision < 1 || own.Revision != r.Revision || own.RevisionCase != r.Case {
		return roles.ErrConflict
	}
	commands, revisions := map[int64]bool{}, map[int64]bool{}
	for _, m := range mirrors {
		if commands[m.Command] || revisions[m.Revision] {
			return roles.ErrConflict
		}
		commands[m.Command], revisions[m.Revision] = true, true
	}
	return nil
}
