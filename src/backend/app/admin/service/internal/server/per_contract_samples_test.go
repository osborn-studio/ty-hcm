//go:build perlive && darwin

// 交接示例直接与实服批次使用的合成操作表比对，不重复执行业务请求。
package server_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPER0072Samples 防止示例字段、状态和原因码与逐口实测样本脱节。
func TestPER0072Samples(t *testing.T) {
	dir := filepath.Dir(filepath.Join(perRoutesRoot(t), perRoutesDocFile))
	raw, err := os.ReadFile(filepath.Join(dir, "PER-entry-contract.md"))
	ensure(t, err)
	table := contractTable72(t, string(raw))
	specs := movement0070()
	// 先检测四组的路径互斥，再核每项真实请求。
	for _, group := range []map[string]acceptanceSpec{roster0070(), other0070(t, false), other0070(t, true)} {
		count := len(specs) + len(group)
		maps.Copy(specs, group)
		require.Len(t, specs, count)
	}
	require.Len(t, specs, len(table))
	for _, op := range operations0070(t, specs) {
		t.Run(op.row.rpc, func(t *testing.T) { op.documented(t, table[op.row.rpc]) })
	}
}

// documented 核对 JSON 类型及空值，不能用样本中的数字替代原本的字符串。
func (op operation0070) documented(t *testing.T, cells []string) {
	require.Len(t, cells, 6)
	if op.spec.body != "" {
		sample := strings.Trim(cells[4], "`")
		require.True(t, json.Valid([]byte(sample)))
		require.JSONEq(t, op.spec.body, sample)
	}
	// 200 只能是授权过滤后的空集合。
	want := fmt.Sprintf("%d `%s`", op.spec.want, op.spec.reason)
	if op.spec.kind == acceptanceKindEmpty {
		want = "200 空集合"
	}
	require.Equal(t, want, cells[5])
}
