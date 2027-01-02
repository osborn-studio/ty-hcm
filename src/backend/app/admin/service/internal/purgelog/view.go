// 逐行重放得到当前水位和有效事件。规则只在这里实现一次，写入前也先过同一套规则。
package purgelog

import (
	"bytes"
	"errors"
	"os"
	"slices"
)

// 事件的四种状态。
const (
	pending = "PENDING" // 数据库是否提交还没有结论
	kept    = "KEPT"    // 已提交
	void    = "VOID"    // 已回滚，水位退回
	undone  = "UNDONE"  // 恢复旧库后作废，水位不退
)

// entry 一条事件及其当前状态。
type entry struct {
	Event
	state string // 当前状态
}

// view 重放到某一行时的全部结论。
type view struct {
	tenant  int64    // 企业
	mark    string   // 本份记录的编号
	no      int64    // 最后行号
	sum     string   // 最后校验值
	sums    []string // 各行校验值，用来核对尾标
	water   int64    // 当前水位
	entries []entry  // 全部事件，按写入次序
}

// replay 从首行开始核对整份内容。末尾没有换行就是半条。
func replay(tenant int64, raw []byte) (*view, error) {
	v := &view{tenant: tenant}
	for len(raw) > 0 {
		end := bytes.IndexByte(raw, '\n')
		if end < 0 {
			return v, ErrTorn
		}
		// 先核本行自身，再核与前一行的衔接。
		l, err := parse(raw[:end+1])
		if err != nil {
			return v, err
		}
		if err = v.apply(l); err != nil {
			return v, ErrBroken
		}
		raw = raw[end+1:]
	}
	// 空文件不是合法的首次启用。
	if v.no == 0 {
		return v, ErrLost
	}
	return v, nil
}

// apply 行号、企业和前后校验值先核，再按用途改变状态。
func (v *view) apply(l line) error {
	if l.No != v.no+1 || l.Tenant != v.tenant || l.Prev != v.sum || (l.No == 1) != (l.Kind == kindOpen) {
		return ErrEvent
	}
	if err := v.change(l); err != nil {
		return err
	}
	v.no, v.sum, v.sums = l.No, l.Sum, append(v.sums, l.Sum)
	return nil
}

// change 每种行只允许携带自己的内容。
func (v *view) change(l line) error {
	if (l.Mark != "") != (l.Kind == kindOpen) || (l.Event != nil) != (l.Kind == kindEvent) || (len(l.Waters) > 0) != (l.Kind == kindUndo) {
		return ErrEvent
	}
	// 其余规则由各自的方法核对。
	switch l.Kind {
	case kindOpen:
		v.mark, v.water = l.Mark, 1
		return nil
	case kindEvent:
		return v.add(*l.Event)
	// 结论行不带内容，只作用于还没有结论的事件。
	case kindKeep:
		return v.settle(kept)
	case kindVoid:
		return v.settle(void)
	case kindUndo:
		return v.undo(l.Waters)
	}
	return ErrEvent
}

// add 新事件的水位必须恰好加一。
func (v *view) add(e Event) error {
	if !e.valid() || e.Through != v.water+1 {
		return ErrEvent
	}
	v.water = e.Through
	v.entries = append(v.entries, entry{Event: e, state: pending})
	return nil
}

// settle 未定事件都来自同一个数据库事务，只能一起生效或一起退回。
func (v *view) settle(state string) error {
	start := len(v.entries) - len(v.pick(pending))
	if start == len(v.entries) {
		return ErrEvent
	}
	for i := start; i < len(v.entries); i++ {
		v.entries[i].state = state
	}
	// 退回的水位由下一件接着使用。
	if state == void {
		v.water -= int64(len(v.entries) - start)
	}
	return nil
}

// undo 只能作废已经生效的事件，有未定事件时先要有结论。
func (v *view) undo(waters []int64) error {
	if len(v.pick(pending)) != 0 || !slices.IsSorted(waters) || len(slices.Compact(slices.Clone(waters))) != len(waters) {
		return ErrEvent
	}
	var found []int
	for i, e := range v.entries {
		if e.state == kept && slices.Contains(waters, e.Through) {
			found = append(found, i)
		}
	}
	// 任何一个水位找不到都整行拒绝。
	if len(found) != len(waters) {
		return ErrEvent
	}
	for _, i := range found {
		v.entries[i].state = undone
	}
	return nil
}

// covers 尾标可以落后，不能超前或指向另一份内容。
func (v *view) covers(h head, err error) error {
	if errors.Is(err, os.ErrNotExist) {
		return ErrLost
	}
	if err != nil {
		return err
	}
	if h.No > v.no || v.sums[h.No-1] != h.Sum {
		return ErrLost
	}
	return nil
}

// clone 副本只用于试算，原结论在落盘前不变。
func (v *view) clone() *view {
	out := *v
	out.entries, out.sums = slices.Clone(v.entries), slices.Clip(v.sums)
	return &out
}

// pick 按状态取事件，保持写入次序。
func (v *view) pick(states ...string) []Event {
	var out []Event
	for _, e := range v.entries {
		if slices.Contains(states, e.state) {
			e.Revoked = slices.Clone(e.Revoked)
			out = append(out, e.Event)
		}
	}
	return out
}
