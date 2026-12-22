// 检验迁移前置条件，禁止空连接冒充迁移成功。
package migrations

import (
	"testing"
)

// TestApplyNeedsDatabase 尚未建立数据库连接时明确失败。
func TestApplyNeedsDatabase(t *testing.T) {
	if err := Apply(t.Context(), nil); err == nil {
		t.Fatal("缺少 PostgreSQL 连接不应通过迁移")
	}
}
