// 已核实的结构化入职字段与证卡共用逐份期限，但不能互借清除资格。
package data

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestPER0043StructuredScope 不把未知资料或跨人混件归入普通字段。
func TestPER0043StructuredScope(t *testing.T) {
	a, b := "one", "two"
	rows := []*ent.HcmPerRetention{{SubjectKey: &a}, {SubjectKey: &b}}
	for _, item := range []string{"OFFER", "NAME", "PHONE", "PROFILE"} {
		k := SecretLink{Item: item}
		scope, ok := readScope(k, rows[:1], nil)
		require.True(t, ok)
		require.False(t, scope.Covers(item) || scope.Certificate || scope.Ready())
		_, ok = readScope(k, rows, nil)
		require.False(t, ok)
		_, ok = readScope(k, nil, nil)
		require.False(t, ok)
		_, ok = readScope(k, rows[:1], &ent.HcmPerAsset{})
		require.False(t, ok)
	}
	// 未核内容分类的说明、报告和附件仍停办。
	for _, item := range []string{"REASON", "REPORT", "ASSET", "UNKNOWN"} {
		_, ok := readScope(SecretLink{Item: item}, rows[:1], nil)
		require.False(t, ok)
	}
}
