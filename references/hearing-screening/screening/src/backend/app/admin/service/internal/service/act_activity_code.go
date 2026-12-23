package service

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// activityCodeSeqKey 生成当日序号的 Redis key
func activityCodeSeqKey(now time.Time) string {
	return "activity:seq:" + now.Format("20060102")
}

// generateActivityCode 生成活动编码 ACT-yyyyMMdd-NN（2~3 位当日序号，正则 ^ACT-[0-9]{8}-[0-9]{2,3}$）。
// Redis INCR 原子取号 + 48h TTL；序号上限 999（>999 报错）。DB 唯一索引兜底由 repo.Create 承接。
// ACT-R24/§6.1。
func generateActivityCode(ctx context.Context, rdb *redis.Client, now time.Time) (string, error) {
	dateStr := now.Format("20060102")
	key := activityCodeSeqKey(now)
	// 原子自增
	seq, err := rdb.Incr(ctx, key).Result()
	if err != nil {
		return "", fmt.Errorf("生成活动序号失败: %w", err)
	}
	// 首次设置 TTL（48h，覆盖当日 + 缓冲）
	if seq == 1 {
		if err := rdb.Expire(ctx, key, 48*time.Hour).Err(); err != nil {
			return "", fmt.Errorf("设置序号TTL失败: %w", err)
		}
	}
	// 上限 999（2~3 位）
	if seq > 999 {
		return "", fmt.Errorf("当日活动序号超上限 999")
	}
	return fmt.Sprintf("ACT-%s-%02d", dateStr, seq), nil
}
