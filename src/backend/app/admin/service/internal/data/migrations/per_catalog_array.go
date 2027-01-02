// PostgreSQL 17 恢复枚举常量时可能把整个数组的文本转换分配到每个元素。
package migrations

import (
	"regexp"
	"strings"
)

// 只识别系统目录中由枚举字面量组成的完整数组，大小写都认，不改表达式、函数体或任意类型转换。
const perCheckElement = "'[A-Za-z0-9_]+'::character varying::text"
const perIndexElement = "\\('[A-Za-z0-9_]+'::character varying\\)::text"

// 两种反解格式分别来自约束和索引的系统目录函数。
var perCheckArray = regexp.MustCompile("ARRAY\\[" + perCheckElement + "(, " + perCheckElement + ")*\\]")
var perIndexArray = regexp.MustCompile("ARRAY\\[" + perIndexElement + "(, " + perIndexElement + ")*\\]")

// perCatalogText 按目录类型归一核准的函数体行尾或枚举数组，保留其他定义。
func perCatalogText(item string) string {
	if strings.HasPrefix(item, "function|") {
		return perCatalogFunction(item)
	}
	if strings.HasPrefix(item, "constraint|") {
		return perCheckArray.ReplaceAllStringFunc(item, func(part string) string {
			return strings.ReplaceAll(part, "::text", "") + "::text[]"
		})
	}
	// 索引的枚举数组按元素统一表示，其他索引条件原样参与指纹。
	if strings.HasPrefix(item, "index|") {
		return perIndexArray.ReplaceAllStringFunc(item, func(part string) string {
			raw := strings.NewReplacer("('", "'", ")::text", "").Replace(part)
			return "(" + raw + ")::text[]"
		})
	}
	return item
}
