package data

import (
	"go-wind-admin/app/admin/service/internal/data/ent/subject"
)

// journeyOrder 旅程状态推进序(总 PRD §4.2 十态;声明序即 rank 序,CLOSED 为旁路终态排最后)。
// 状态推进唯一依据:AdvanceJourney 按"目标态 rank 更高才推进"的条件 UPDATE 实现 max 语义(SR-5),
// 乱序事件(检测先于问卷)与重复推进天然幂等,禁止任何调用方直写 journey_status 列。
var journeyOrder = []subject.JourneyStatus{
	subject.JourneyStatusRegistered,
	subject.JourneyStatusSurveyed,
	subject.JourneyStatusTesting,
	subject.JourneyStatusTested,
	subject.JourneyStatusReported,
	subject.JourneyStatusPendingFollowUp,
	subject.JourneyStatusReserved,
	subject.JourneyStatusVerified,
	subject.JourneyStatusPurchased,
	subject.JourneyStatusClosed,
}

// journeyRankMap 状态→rank 查找表(init 时由 journeyOrder 构建)。
var journeyRankMap = func() map[subject.JourneyStatus]int {
	m := make(map[subject.JourneyStatus]int, len(journeyOrder))
	// 按声明序赋 rank
	for i, s := range journeyOrder {
		m[s] = i
	}
	return m
}()

// JourneyRank 返回状态 rank(未知状态返回 -1,调用方视为非法)。
func JourneyRank(s subject.JourneyStatus) int {
	// 查表:未知状态(脏数据)返回 -1
	if r, ok := journeyRankMap[s]; ok {
		return r
	}
	return -1
}

// JourneyStatesBelow 返回 rank 严格低于 target 的全部状态(条件推进的 WHERE IN 集合)。
// target 非法时返回空集(条件 UPDATE 命中 0 行,天然安全)。
func JourneyStatesBelow(target subject.JourneyStatus) []subject.JourneyStatus {
	tr := JourneyRank(target)
	// 非法目标:空集,推进 no-op
	if tr < 0 {
		return nil
	}
	below := make([]subject.JourneyStatus, 0, tr)
	// 收集全部更低 rank 状态
	for _, s := range journeyOrder[:tr] {
		below = append(below, s)
	}
	return below
}
