// 测试只对未完成的释放动作记录失败，正常重复回滚没有错误。
package cleanup

import (
	"database/sql"
	"errors"
	"testing"
)

// TestRelease 确保无论是否已提交，回滚闭包只执行一次。
func TestRelease(t *testing.T) {
	var calls int
	expected := errors.New("测试释放异常")
	for _, err := range []error{nil, sql.ErrTxDone, expected} {
		got := release(func() error { calls++; return err })
		if (got != nil) != (err == expected) {
			t.Fatal("清理结果不一致")
		}
	}
	if calls != 3 {
		t.Fatal("未逐项执行清理")
	}
}
