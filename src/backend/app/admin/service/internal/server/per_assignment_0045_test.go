// 正式异动在空库按具体动作和工作建立原单，不能使用旧来源代替权限。
package server_test

import (
	"crypto/rand"
	"testing"
)

const postChange45 = "enterprise-personnel/assignments/create"

// TestPER0045FormalGate 启动时停用旧入口，配置准备人没有另行取得兼岗或支援授权。
func TestPER0045FormalGate(t *testing.T) {
	x := startFormal0037(t)
	for _, kind := range []string{"PART_TIME", "SECONDMENT"} {
		t.Run(kind, func(t *testing.T) {
			path, in := x.intent45(kind)
			x.reader.call(t, path, in, 403)
		})
	}
	// 权限不足不泄露工作是否存在，不留下原单、审批或预占。
	db := x.db.Client
	if db.HcmPerEmployment.Query().ExistX(x.ctx) || db.HcmPerDocket.Query().ExistX(x.ctx) || db.HcmPerSeat.Query().ExistX(x.ctx) {
		t.Fatal("无正式工作仍登记了异动")
	}
}

// intent45 原店和目标店取目录对象，名额、工资额及批准件不能由请求提供。
func (x *formal0037) intent45(kind string) (string, object) {
	q := object{"requestId": rand.Text(), "objectId": "a", "employmentNo": "formal-job", "expectedVersion": "1", "effectiveOn": x.day, "reason": "调整实际工作安排"}
	q["kind"], q["targetObjectId"], q["positionKey"], q["departmentId"], q["payGroup"] = kind, "a", "post1", "4001", "pay2"
	if kind == "SECONDMENT" {
		q["parentSegment"], q["lastDay"] = "formal-main", x.day
	} else {
		q["fte"], q["occupy"] = "0.25", true
	}
	return postChange45, q
}
