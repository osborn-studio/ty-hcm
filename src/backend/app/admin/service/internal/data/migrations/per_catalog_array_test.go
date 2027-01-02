// 备份恢复只改变枚举数组的写法，结构摘要不能跟着变。
package migrations

import "testing"

// TestPERCatalogArray 新装和恢复后的两种写法归一成同一条目录，大写和小写的枚举值都一样。
func TestPERCatalogArray(t *testing.T) {
	rows := map[string][2]string{
		// 约束：恢复后类型转换落到每个元素上。
		"大写约束": {
			"constraint|ck|CHECK (state::text = ANY (ARRAY['OPEN'::character varying, 'DONE'::character varying]::text[]))",
			"constraint|ck|CHECK (state::text = ANY (ARRAY['OPEN'::character varying::text, 'DONE'::character varying::text]))",
		},
		"小写约束": {
			"constraint|ck|CHECK (channel::text = ANY (ARRAY['cli'::character varying, 'mcp'::character varying]::text[]))",
			"constraint|ck|CHECK (channel::text = ANY (ARRAY['cli'::character varying::text, 'mcp'::character varying::text]))",
		},
		// 索引：系统目录给的括号与约束不同。
		"小写索引": {
			"index|ix|WHERE ((channel)::text = ANY ((ARRAY['cli'::character varying, 'mcp'::character varying])::text[]))",
			"index|ix|WHERE ((channel)::text = ANY (ARRAY[('cli'::character varying)::text, ('mcp'::character varying)::text]))",
		},
	}
	for name, row := range rows {
		t.Run(name, func(t *testing.T) {
			fresh, restored := perCatalogText(row[0]), perCatalogText(row[1])
			if fresh != row[0] || restored != fresh {
				t.Fatalf("恢复前后不一致\n新装 %s\n恢复 %s", fresh, restored)
			}
		})
	}
}

// TestPERCatalogArrayKeepsOthers 枚举值真的不同，或者不是完整枚举数组时，原样参与摘要。
func TestPERCatalogArrayKeepsOthers(t *testing.T) {
	a := perCatalogText("constraint|ck|ANY (ARRAY['cli'::character varying::text])")
	b := perCatalogText("constraint|ck|ANY (ARRAY['web'::character varying::text])")
	if a == b {
		t.Fatal("不同的枚举值被当成一样")
	}
	// 带空格或符号的文字不是枚举，混入其他类型的数组也不归一。
	for _, item := range []string{
		"constraint|ck|ANY (ARRAY['a b'::character varying::text])",
		"constraint|ck|ANY (ARRAY['cli'::character varying::text, 1::text])",
		"column|t|c|'cli'::character varying::text",
	} {
		if got := perCatalogText(item); got != item {
			t.Fatalf("不该改写 %s，得到 %s", item, got)
		}
	}
}
