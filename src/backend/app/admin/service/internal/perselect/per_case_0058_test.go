// 跨批回查只按原业务键和服务端凭据，不从上传行自行推断。
package perselect

import (
	"strings"
	"testing"
)

// priorTestGroup 同一人两条历史行，位置已互换。
func priorTestGroup(state string) (LineHistory, []string) {
	h := LineHistory{Group: strings.Repeat("a", 64), Digest: strings.Repeat("b", 64), Attempt: "原尝试", State: state, Count: 2}
	return h, []string{strings.Repeat("e", 64), strings.Repeat("f", 64)}
}

// TestPER0058Adopt 受理后换序回读，改内容只能提示查看原单。
func TestPER0058Adopt(t *testing.T) {
	h, keys := priorTestGroup("ACCEPTED")
	index := map[string]PriorLine{keys[1]: {Record: h, ID: 11}, keys[0]: {Record: h, ID: 12}}
	for _, d := range []string{h.Digest, strings.Repeat("c", 64)} {
		result, err := Prior(h.Group, d, keys, index)
		if err != nil || result.State != "ACCEPTED" || result.Changed != (d != h.Digest) || result.Attempt != h.Attempt {
			t.Fatal("误开新单", err)
		}
	}
	// 某一前件未查到，整组不能重领。
	delete(index, keys[0])
	if _, err := Prior(h.Group, h.Digest, keys, index); err == nil {
		t.Fatal("漏前件")
	}
}

// addPriorPair 两次回查保留完全相同的行号。
func addPriorPair(index map[string]PriorLine, keys []string, h LineHistory) {
	for i, k := range keys {
		index[k] = PriorLine{Record: h, ID: int64(i + 10)}
	}
}

// TestPER0058Repair 退回前件均已查明未采用才允许改错。
func TestPER0058Repair(t *testing.T) {
	h, keys := priorTestGroup("FAILED")
	index := map[string]PriorLine{}
	addPriorPair(index, keys, h)
	if _, err := Prior(h.Group, h.Digest, keys, index); err == nil {
		t.Fatal("未查证即改错")
	}
	h.Empty = true
	addPriorPair(index, keys, h)
	// 按原业务键逐行带回前件。
	result, err := Prior(h.Group, strings.Repeat("d", 64), []string{keys[1], keys[0]}, index)
	if err != nil || result.State != "ELIGIBLE" || result.Attempt != h.Attempt || result.Previous[keys[0]] != 10 || result.Previous[keys[1]] != 11 {
		t.Fatal("改错丢前件", err)
	}
	if _, err = Prior(h.Group, h.Digest, keys[:1], index); err == nil {
		t.Fatal("拆前件")
	}
}

// TestPER0058NoHistory 空结果也要明确完成查证，重复或跨组回指拒绝。
func TestPER0058NoHistory(t *testing.T) {
	h, keys := priorTestGroup("APPLIED")
	index := map[string]PriorLine{keys[0]: {}, keys[1]: {}}
	result, err := Prior(h.Group, h.Digest, keys, index)
	if err != nil || result.State != "ELIGIBLE" || result.Attempt != "" {
		t.Fatal("已有完整无前件结论", err)
	}
	if _, err = Prior(h.Group, h.Digest, []string{keys[0], keys[0]}, index); err == nil {
		t.Fatal("重复键")
	}
	// 已采用的身份不能被另一个人组使用。
	index[keys[0]] = PriorLine{Record: h, ID: 10}
	index[keys[1]] = PriorLine{Record: h, ID: 11}
	if _, err = Prior(strings.Repeat("c", 64), h.Digest, keys, index); err == nil {
		t.Fatal("跨组")
	}
}
