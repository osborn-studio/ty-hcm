// 名额预占按批准单位和期间互斥，两事务并发争用同一份 HELD 时仅一方成功。
package migrations

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"testing"

	"go-wind-admin/app/admin/service/internal/cleanup"
)

// perInsertSeat 以绑定参数为指定修订预留一段名额占用，预占阶段实占段为空。
const perInsertSeat = `INSERT INTO hcm_per_seat
 (id,tenant_id,origin_book_id,revision_id,segment_no,quota_key,unit_key,occupancy_key,
 share_key,amount,state,valid_from,valid_until) VALUES
 ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`

// 两份预占共同争用同一个批准名额、可占单位和半开期间。
const (
	// perSeatQuota 是被争用的批准名额。
	perSeatQuota = "Q1"
	// perSeatUnit 是该名额下被争用的可占单位。
	perSeatUnit = "U1"
	// perSeatFrom 是争用期间的首个生效日。
	perSeatFrom = "2028-03-01"
	// perSeatUntil 是争用期间的首个失效日。
	perSeatUntil = "2028-04-01"
)

// perSeatClaim 是一份合成 HELD 预占的输入。
type perSeatClaim struct {
	// id 是合成占用记录的主键。
	id int64
	// segmentNo 是服务端预留的任职段号。
	segmentNo string
	// occupancyKey 是本事务自己的占用凭据。
	occupancyKey string
	// shareKey 是本事务自己的核准份额。
	shareKey string
}

// perSeatClaims 是两份争用同一名额单位的预占，段号、凭据和份额互不相同。
var perSeatClaims = [2]perSeatClaim{
	{id: 51, segmentNo: "S1", occupancyKey: "O1", shareKey: "A"},
	{id: 52, segmentNo: "S2", occupancyKey: "O2", shareKey: "B"},
}

// perSeatResult 在并发协程间传回一次预占事务的结局，避免在协程内操作测试对象。
type perSeatResult struct {
	// segmentNo 是本事务争用的预留段号。
	segmentNo string
	// err 是写入或提交的失败原因，成功时为空。
	err error
}

// TestPEREmploymentStoreSeatRace 两个事务争用同一名额、批准单位和期间的 HELD 预占，仅一方成功。
func TestPEREmploymentStoreSeatRace(t *testing.T) {
	ctx := t.Context()
	db := perPeople(t)
	// 栅栏确保两个事务都已开启后才写入，未提交的预占在库内真实交叠。
	var barrier sync.WaitGroup
	barrier.Add(2)
	results := make(chan perSeatResult, 2)
	for _, claim := range perSeatClaims {
		go func() { results <- holdPERSeat(ctx, db, claim, &barrier) }()
	}
	// 两份结局都取回后再判定，任何一方失败都不影响另一方收尾。
	first, second := <-results, <-results
	checkPERSeatOutcome(t, first, second)
	checkPERSeatRows(t, db)
}

// holdPERSeat 开启独立事务写入 HELD 预占并提交，返回该事务的最终结局。
func holdPERSeat(ctx context.Context, db *sql.DB, claim perSeatClaim, barrier *sync.WaitGroup) perSeatResult {
	tx, err := db.BeginTx(ctx, nil)
	// 开启失败时放行另一方并直接返回，不参与争用。
	if err != nil {
		barrier.Done()
		return perSeatResult{segmentNo: claim.segmentNo, err: err}
	}
	defer cleanup.Finish(tx.Rollback)
	// 等待另一事务也开启后同时写入。
	barrier.Done()
	barrier.Wait()
	// 写入被拒不提交，提交被拒同样作为该事务的结局。
	if _, err = tx.ExecContext(ctx, perInsertSeat, perSeatArgs(claim)...); err != nil {
		return perSeatResult{segmentNo: claim.segmentNo, err: err}
	}
	return perSeatResult{segmentNo: claim.segmentNo, err: tx.Commit()}
}

// perSeatArgs 把合成预占展开为绑定参数：企业 1、原账套 1、修订 1，同名额、单位、占量和期间。
func perSeatArgs(claim perSeatClaim) []any {
	return []any{claim.id, 1, 1, 1, claim.segmentNo, perSeatQuota, perSeatUnit,
		claim.occupancyKey, claim.shareKey, "1", "HELD", perSeatFrom, perSeatUntil}
}

// perSeatOutcome 把一次事务结局归一为可比较的状态，不回显错误原文。
func perSeatOutcome(result perSeatResult) string {
	var state interface{ SQLState() string }
	switch {
	// 成功提交的事务记为 OK。
	case result.err == nil:
		return "OK"
	// 数据库拒绝以 SQLSTATE 标识。
	case errors.As(result.err, &state):
		return state.SQLState()
	// 连接或上下文等故障不带状态码，只保留类型名。
	default:
		return "无SQLSTATE:" + fmt.Sprintf("%T", result.err)
	}
}

// checkPERSeatOutcome 要求恰好一方成功，另一方以名额排他错误 SQLSTATE 23P01 结束。
func checkPERSeatOutcome(t *testing.T, first, second perSeatResult) {
	t.Helper()
	const conflict = "23P01"
	// 不依赖哪个事务先取得名额，两种先后顺序都算互斥成立。
	a, b := perSeatOutcome(first), perSeatOutcome(second)
	// 两个成功说明名额没有互斥，其他状态码属于约束缺失、被别的约束拒绝或技术故障。
	oneWinner := (a == "OK" && b == conflict) || (b == "OK" && a == conflict)
	if !oneWinner {
		t.Fatalf("并发预占结局 %s=%s、%s=%s，期望一方 OK、另一方 %s",
			first.segmentNo, a, second.segmentNo, b, conflict)
	}
}

// checkPERSeatRows 回读该名额单位必须只剩一条 HELD 预占，失败事务不得留下任何占用。
func checkPERSeatRows(t *testing.T, db *sql.DB) {
	t.Helper()
	var total, held int
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT count(*),count(*) FILTER (WHERE state='HELD'
	 AND segment_id IS NULL AND revision_id=1 AND origin_book_id=1 AND valid_from=$3 AND valid_until=$4
	 AND segment_no IN ($5,$6)) FROM hcm_per_seat WHERE tenant_id=$1 AND quota_key=$2 AND unit_key=$7`,
		1, perSeatQuota, perSeatFrom, perSeatUntil, perSeatClaims[0].segmentNo,
		perSeatClaims[1].segmentNo, perSeatUnit).Scan(&total, &held))
	// 同一名额单位的同一期间只允许一份预占存在。
	if total != 1 || held != 1 {
		t.Fatalf("回读预占共 %d 条，其中合格 HELD %d 条，期望各为 1 条", total, held)
	}
}
