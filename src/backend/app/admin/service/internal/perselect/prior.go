// 核对跨批的原组、原尝试和逐行前件，未知结果从不视为可重办。
package perselect

// LineHistory 从同一组原命令与已收、采用凭据批量查出。
type LineHistory struct {
	Group   string // 人组键
	Digest  string // 受理内容摘要
	Attempt string // 本次原尝试
	State   string // 原组状态
	Count   int    // 原组真实行数
	Empty   bool   // 已查明未受理或已退回，且未采用
}

// PriorLine 由原业务键定位，完整查询后的无前件使用显式零值。
type PriorLine struct {
	ID     int64       // 原 import_line
	Record LineHistory // 原组资料
}

// Disposition 回读原组或携前件重报，均不撤销原组。
type Disposition struct {
	State    string           // 合格或原受理状态
	Changed  bool             // 原组已收但提交内容改变
	Attempt  string           // 原尝试，重报时不能再次使用
	Previous map[string]int64 // 业务键对应前件
}

// Prior 要求全组来自同一原尝试或全部确认无前件。
func Prior(group, digest string, keys []string, index map[string]PriorLine) (Disposition, error) {
	if !validDigest(group) || !validDigest(digest) || len(keys) == 0 || len(keys) > maxChoiceGroups {
		return Disposition{}, errInvalidReplay
	}
	record := index[keys[0]].Record
	links, err := record.links(keys, index)
	if err != nil {
		return Disposition{}, err
	}
	// 无前件也须逐行得到查询结论。
	if record == (LineHistory{}) {
		return Disposition{State: "ELIGIBLE"}, nil
	}
	if record.Group != group || record.Count != len(keys) || record.Attempt == "" {
		return Disposition{}, errInvalidReplay
	}
	return record.resolve(digest, links)
}

// links 不允许用同一原件重复占位，禁止无结论、混组和拆组。
func (h LineHistory) links(keys []string, index map[string]PriorLine) (map[string]int64, error) {
	used := map[int64]bool{}
	links := make(map[string]int64, len(keys))
	for _, key := range keys {
		row, ok := index[key]
		_, duplicate := links[key]
		if !validDigest(key) || !ok || duplicate || row.Record != h {
			return nil, errInvalidReplay
		}
		// 明确零结果不得附带孤立的原行号。
		if !row.validID(used) {
			return nil, errInvalidReplay
		}
		used[row.ID] = true
		links[key] = row.ID
	}
	return links, nil
}

// validID 有原组必须一行对应一个前件，无原组必须没有前件。
func (v PriorLine) validID(used map[int64]bool) bool {
	if v.Record == (LineHistory{}) {
		return v.ID == 0
	}
	return v.ID > 0 && !used[v.ID]
}

// resolve 只有已证实未采用的退回或失败组允许另开尝试。
func (h LineHistory) resolve(digest string, links map[string]int64) (Disposition, error) {
	if !validDigest(h.Digest) {
		return Disposition{}, errInvalidReplay
	}
	if (h.State == "FAILED" || h.State == "RETURNED") && h.Empty {
		return Disposition{State: "ELIGIBLE", Attempt: h.Attempt, Previous: links}, nil
	}
	if h.Empty || h.State != "ACCEPTED" && h.State != "APPLIED" && h.State != "SELECTED" {
		return Disposition{}, errInvalidReplay
	}
	// 换内容只指回原单，绝不重新提交。
	_, err := Replay(h.Digest, digest, h.State)
	return Disposition{State: h.State, Attempt: h.Attempt, Changed: err != nil}, nil
}
