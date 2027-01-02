// 除五种 resolution 目标外，资料版本与使用关系另存证据，禁止向原履历回写。
package directory

// ResolutionTrace 单项原表和原用途的前后引用，不携带原文或文件地址。
type ResolutionTrace struct {
	Table   string // 受控记录类别
	Record  int64  // 原记录
	Version int64  // 核准版
	Owner   int64  // 原归属人
	Root    int64  // 本次目标根
	Usage   string // 原用途
	Before  int64  // 前引用
	After   int64  // 新引用
	Closed  bool   // 已清或封闭
}

// traceKey 原记录可有多种独立用途。
type traceKey struct {
	table  string // 原表
	record int64  // 原行号
	usage  string // 原用途
}

// traceIndex 不允许同一用途被二次分配。
func traceIndex(rows []ResolutionTrace) map[traceKey]ResolutionTrace {
	index := map[traceKey]ResolutionTrace{}
	for _, r := range rows {
		switch r.Table {
		case "CARD", "MARKER", "PROFILE", "USE":
		default:
			return nil
		}
		// 每份用途只能对应一条受控去向。
		key := traceKey{r.Table, r.Record, r.Usage}
		if r.Record <= 0 || r.Version <= 0 || r.Usage == "" || r.Before <= 0 || r.After <= 0 || r.Before == r.After || index[key].Record != 0 {
			return nil
		}
		index[key] = r
	}
	return index
}

// traceable 逐项核对已有现卡的版本引用和拆回前后去向。
func (k ResolutionReview) traceable(card int64) bool {
	old, next := traceIndex(k.Original), traceIndex(k.Traces)
	if !k.complete(old, next) {
		return false
	}
	// 当前在用卡必须有未封闭的原版记录。合并后换的新卡没有原版，已另按核准的换卡单核对。
	present := card == 0 || k.Changed
	for key, r := range next {
		if r.Owner != k.From.ID && r.Owner != k.To.ID {
			return false
		}
		if k.Kind == "MERGE" && r.Root != k.To.ID || k.Kind == "SPLIT" && !r.reverses(old[key], k.From.ID) {
			return false
		}
		if r.Table == "CARD" && r.Record == card && !r.Closed {
			present = true
		}
	}
	return present
}

// complete 合并无前次清单，拆回须与原清单数量完全相同。
func (k ResolutionReview) complete(old, next map[traceKey]ResolutionTrace) bool {
	if old == nil || next == nil {
		return false
	}
	return k.Kind == "MERGE" && len(old) == 0 || k.Kind == "SPLIT" && len(old) == len(next)
}

// reverses 只解除原变更，合并后已清的一律继续关闭。
func (r ResolutionTrace) reverses(prior ResolutionTrace, root int64) bool {
	return r.Root == r.Owner && prior.Owner == r.Owner && prior.Root == root && r.Version == prior.Version &&
		r.Before == prior.After && (!prior.Closed || r.Closed)
}
