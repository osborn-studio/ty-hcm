// 已封闭证件只恢复原归属，合并后不得借拆回换卡或复原旧用途。
package directory

import (
	"github.com/stretchr/testify/require"
	"testing"
)

// splitFiles 两方原始归属和交接号已获批准。
func splitFiles() ResolutionReview {
	k := resolutionSample()
	k.Kind, k.Maker.Action, k.Approver.Action = "SPLIT", "SPLIT", "APPROVE_SPLIT"
	k.Submission = submittedPair("SPLIT")
	k.From, k.To = k.To, k.From
	k.Aliases = map[string]string{"current": "former"}
	k.Prior, k.History = k.History, resolutionRows("SPLIT", 11, 12)
	k.Selected = 0
	k.Original = []ResolutionTrace{{Table: "CARD", Record: 51, Version: 1, Owner: 12, Root: 11, Usage: "work", Before: 4, After: 5},
		{Table: "MARKER", Record: 9, Version: 1, Owner: 12, Root: 11, Usage: "match", Before: 7, After: 8}}
	k.Traces = []ResolutionTrace{{Table: "MARKER", Record: 9, Version: 1, Owner: 12, Root: 12, Usage: "match", Before: 8, After: 10, Closed: true},
		{Table: "CARD", Record: 51, Version: 1, Owner: 12, Root: 12, Usage: "work", Before: 5, After: 11}}
	return k
}

// TestPER0029NoCardTrace 现卡归根必须留原版引用。
func TestPER0029NoCardTrace(t *testing.T) {
	k := resolutionSample()
	k.Traces = nil
	require.Equal(t, "BLOCKED", k.Review().State)
}

// TestPER0029Trace 清单不得遗漏、重复占用、篡改归属、变相换卡或重新开放已清用途。
func TestPER0029Trace(t *testing.T) {
	require.Equal(t, "READY", splitFiles().Review().State)
	for _, edit := range []func(*ResolutionReview){
		func(k *ResolutionReview) { k.Traces = k.Traces[:1] },
		func(k *ResolutionReview) { k.Traces[1] = k.Traces[0] },
		func(k *ResolutionReview) { k.Traces[0].Root = 11 },
		func(k *ResolutionReview) { k.Traces[1].Version++ },
		func(k *ResolutionReview) { k.Traces[1].Before = 90 },
		func(k *ResolutionReview) { k.To.Card = 52 },
		func(k *ResolutionReview) { k.Original[0].Closed = true },
	} {
		// 分别验证每种错误都不会放行。
		k := splitFiles()
		edit(&k)
		require.Equal(t, "BLOCKED", k.Review().State)
	}
}
