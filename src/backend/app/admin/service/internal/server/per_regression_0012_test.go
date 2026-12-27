// PRD 6.12 的五列初值、必看项和职责上限经真实配置和名册路由核对。
package server_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0012P63Matrix 逐行按经办、审批、门店、到岗、本人顺序列出初值，横线为隐藏。
func TestPER0012P63Matrix(t *testing.T) {
	l := newFieldLab13(t)
	l.appoint13(t)
	l.initMatrix13(t)
	q := form13(t, l.reader, 4001)
	require.Len(t, q["data"], 5)
	// 逐项比较包括不可见项，不能把漏列、未知项当成隐藏。
	want := initial63()
	for i, duty := range []string{"handle", "approvalView", "storeView", "arrivalView", "selfView"} {
		cells := matrixCells13(q, duty)
		count := 0
		for pattern, keys := range want {
			for _, field := range strings.Fields(keys) {
				right := map[byte]string{'w': "write", 'r': "read", '-': "none"}[pattern[i]]
				require.Equal(t, right, cells[field], "%s %s", duty, field)
				count++
			}
		}
		require.Len(t, cells, count)
	}
}

// initial63 工资历史按工资金额，编制余额只读，本人看自己的结果及提示。
func initial63() map[string]string {
	return map[string]string{
		"wrrrw": "name phone",
		"wr-rw": "identity.kind identity.number identity.photo confirmation",
		"w---w": "bank.name bank.number bank.holder bank.photo",
		"wr--w": "registration materials",
		"wrrrr": "company department store position date supervisor relation",
		"rrr--": "staffNo status history.position balance",
		"----r": "entryResult fillHint",
		"wr--r": "salary",
		"wr---": "payGroup proxyReason exitReason exitExplanation changeProof",
		// 实办人可核对、本人可确认，办理细节与核验结论分别投影。
		"wrr--": "exemptReason handover",
		"rr---": "opinion confirmationDetail history.salary",
		"wrrr-": "verification",
		"rrrr-": "verified",
		"rrrw-": "arrivalDate absenceReason",
		"w----": "note",
	}
}

// TestPER0012P16Minimum 原16规定的经办、审批和到岗必看项在没有在途单据时也不能撤销。
func TestPER0012P16Minimum(t *testing.T) {
	l := newFieldLab13(t)
	l.appoint13(t)
	l.initMatrix13(t)
	for duty, fields := range map[string]string{
		"handle":       "name phone identity.kind identity.number identity.photo bank.name bank.number bank.holder bank.photo registration materials salary store company department position supervisor date relation",
		"approvalView": "name identity.number identity.photo salary",
		"arrivalView":  "name identity.kind identity.number identity.photo store position",
	} {
		for _, field := range strings.Fields(fields) {
			t.Run(duty+"/"+field, func(t *testing.T) { l.denyCell12(t, duty, field, "none") })
		}
	}
}

// denyCell12 只改一格，核对预览原因、保存失败、回读旧值、旧版与命令总数。
func (l *fieldLab13) denyCell12(t *testing.T, duty, field, right string) {
	t.Helper()
	q := form13(t, l.reader, 4001)
	cells := matrixCells13(q, duty)
	before := cells[field]
	require.NotEqual(t, before, right)
	cells[field] = right
	ctx, db := viewer.NewSystemViewerContext(t.Context()), l.db.Client
	count := db.HcmCommand.Query().CountX(ctx)
	require.Equal(t, true, preview13(t, l.reader, q)["mandatoryViolation"])
	fieldClosed(t, l.reader.call(t, fieldsPath13+"save", q, 400))
	// 不接受先做非法变更再回滚补写一版。
	fresh := form13(t, l.reader, 4001)
	require.Equal(t, before, matrixCells13(fresh, duty)[field])
	require.Equal(t, q["storeVersion"], fresh["storeVersion"])
	require.Equal(t, 1, db.HcmPerFieldPolicy.Query().CountX(ctx))
	require.Equal(t, count, db.HcmCommand.Query().CountX(ctx))
}

// TestPER0012P102Limits 姓名和手机独立，店长没有修改动作，本人必填及上传不能关。
func TestPER0012P102Limits(t *testing.T) {
	l := newFieldLab13(t)
	l.appoint13(t)
	l.initMatrix13(t)
	for _, field := range []string{"name", "phone"} {
		l.denyCell12(t, "storeView", field, "write")
	}
	l.denyCell12(t, "selfView", "opinion", "read")
	for _, field := range strings.Fields("name phone identity.kind identity.number identity.photo bank.name bank.number bank.holder bank.photo registration confirmation") {
		l.denyCell12(t, "selfView", field, "none")
	}
	// 接收只有固定的姓名、工号、日期和岗位，不能把接收人加作第六列。
	q := form13(t, l.reader, 4001)
	q["data"] = append(q["data"].([]any), object{"duty": "receive", "cells": matrixCells13(q, "handle")})
	fieldClosed(t, l.reader.call(t, fieldsPath13+"preview", q, 400))
	require.Len(t, form13(t, l.reader, 4001)["data"], 5)
}

// TestPER0012P102NoReviewer 原指定人失去资格，提交被拦且不发号，恢复后原草稿才可受理。
func TestPER0012P102NoReviewer(t *testing.T) {
	a := termsSetup(t)
	a.publishTerms(t)
	draft, d := termDocket0015(t, a)
	id := revokePoolApprover13(t, a.approvalEnv)
	fieldClosed(t, a.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 409))
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	row := db.HcmRevision.GetX(ctx, d.RevisionID)
	require.Equal(t, "DRAFT", row.ApprovalState)
	require.Nil(t, row.AcceptNo)
	require.Zero(t, db.HcmExecution.Query().Where(hcmexecution.RevisionID(row.ID)).CountX(ctx))
	// 复授原审批人，排除其他业务前置条件缺失造成的误判。
	perDirect(t, a.fixture, id, "term_approve")
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	require.Equal(t, "PENDING", sent["state"])
	require.NotNil(t, db.HcmRevision.GetX(ctx, row.ID).AcceptNo)
}

// TestPER0012P63Stores 二店 HR 在一店只有店长职责，不能跨店借用工资组筛选和明细。
func TestPER0012P63Stores(t *testing.T) {
	a := combinedStores(t)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	id := int64(a.account.(float64))
	old := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.roster"), hcmdirectgrant.UserID(id)).OnlyX(ctx)
	revoke := directRequest(t, a.fixture, a.account, "REVOKE")
	revoke["recordId"], revoke["recordVersion"] = old.ID, old.Version
	directCommit(t, a.fixture, revoke)
	// 单有二店经办权限不可见一店，兼任后可看但不能越权。
	q := directRequest(t, a.fixture, a.account, "GRANT")
	q["itemId"], q["objectId"] = "per.handle", "b"
	directCommit(t, a.fixture, q)
	day := accessFixtureDay(t, time.Now(), a.book.TimeZone)
	require.Zero(t, sizeOf(rosterQuery(t, a.checker, object{"day": day})["items"]))
	perDirect(t, a.fixture, a.account, "storeView")
	a.storeOnly63(t, day)
	perDirect(t, a.fixture, a.account, "handle")
	full := oneRoster(t, rosterQuery(t, a.checker, object{"day": day, "payGroup": "pay1"}))
	require.Equal(t, "pay1", full["payGroup"])
}

// storeOnly63 原始名册与详情同时核对隐藏列，旧协议下空字符串不视为原文。
func (a *approvalEnv) storeOnly63(t *testing.T, day string) {
	t.Helper()
	q := object{"day": day}
	page := rosterQuery(t, a.checker, q)
	row := oneRoster(t, page)
	require.Equal(t, "4001", row["store"])
	fieldStoreHidden(t, row)
	q["snapshot"] = page["snapshot"]
	detail := a.checker.call(t, rosterPath+"detail", object{"query": q, "key": row["key"]}, 200)
	require.Len(t, detail["items"], 1)
	a.hiddenPay63(t, day)
	// 详情、摘要、说明均不应携带这些原文或原件。
	for _, out := range []object{page, detail} {
		raw, err := json.Marshal(out)
		require.NoError(t, err)
		for _, part := range []string{"pay1", "identity.number", "identity.photo", "exitReason", "bank.number", "bank.photo"} {
			require.NotContains(t, string(raw), part)
		}
	}
}

// TestPER0012P102Phone 单独收起手机号不影响姓名，反向调整时也不联动。
func TestPER0012P102Phone(t *testing.T) {
	l := newFieldLab13(t)
	l.appoint13(t)
	l.initMatrix13(t)
	for _, hidden := range []string{"phone", "name"} {
		q := form13(t, l.reader, 4001)
		cells := matrixCells13(q, "storeView")
		cells["phone"], cells["name"] = "read", "read"
		cells[hidden] = "none"
		preview13(t, l.reader, q)
		save13(t, l.reader, q)
		// 从另一名负责人会话回读，查看两个开关独立持久化。
		fresh := matrixCells13(form13(t, l.checker, 4001), "storeView")
		require.Equal(t, cells["name"], fresh["name"])
		require.Equal(t, cells["phone"], fresh["phone"])
	}
}

// TestPER0012P16Specialists 在店长可查证件、工资和银行卡时，接收与专项核对仍只限本项。
func TestPER0012P16Specialists(t *testing.T) {
	l := newFieldLab13(t)
	l.appoint13(t)
	l.initMatrix13(t)
	q := form13(t, l.reader, 4002)
	for _, key := range strings.Fields("salary identity.kind identity.number identity.photo bank.name bank.number bank.holder bank.photo") {
		matrixCells13(q, "storeView")[key] = "read"
	}
	preview13(t, l.reader, q)
	save13(t, l.reader, q)
	// 从同一真实事务的当前门店版核对，避免拿初值代替现行设置。
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := l.db.Client.Tx(ctx)
	require.NoError(t, err)
	defer cleanup.Finish(tx.Rollback)
	versions, err := perstore.LoadFieldVersions(ctx, tx.Client(), 1, []string{"A"})
	require.NoError(t, err)
	v, ok := versions.Resolve("A", 4002)
	require.True(t, ok && v.Independent)
	require.True(t, v.Matrix.Allows("storeView", "bank.photo", false))
	require.True(t, v.Matrix.Allows("storeView", "identity.photo", false))
	checkSpecialists16(t, v)
}

// checkSpecialists16 逐一核对能看的依据，额外资料不跟随其他职责开放，核对权也不能改原文。
func checkSpecialists16(t *testing.T, v perstore.FieldVersion) {
	t.Helper()
	for action, fields := range map[string]string{
		"receive":   "name staffNo date position",
		"checkName": "name identity.kind identity.number identity.photo",
		"checkCard": "name bank.name bank.number bank.holder bank.photo",
	} {
		permitted := strings.Fields(fields)
		for field := range v.Matrix["handle"] {
			require.Equal(t, slices.Contains(permitted, field), v.Matrix.Allows(action, field, false), "%s 查看 %s", action, field)
			require.False(t, v.Matrix.Allows(action, field, true), "%s 修改 %s", action, field)
		}
	}
}

// hiddenPay63 二店有经办权故可以查询，不能把一店实有人数或工资组纳入结果。
func (a *approvalEnv) hiddenPay63(t *testing.T, day string) {
	t.Helper()
	for _, q := range []object{{"day": day, "payGroup": "pay1"}, {"day": day, "payGroup": "pay2"}, {"day": day, "orderBy": "payGroup"}} {
		out := rosterQuery(t, a.checker, q)
		require.Zero(t, sizeOf(out["items"]))
		for _, field := range []string{"people", "employments", "segments", "total"} {
			require.EqualValues(t, 0, out[field], field)
		}
	}
}
