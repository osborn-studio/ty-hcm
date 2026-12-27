// P50 用同企业、同门店、不同员工的两份真实登记，核对本人入口不会泄露另一份单据。
package server_test

import (
	"bytes"
	"errors"
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/roles"
)

// otherDraft0035 第二份合成来源单独核准相同岗位和一份预占要求。
func (v *intake0035) otherDraft0035(t *testing.T) object {
	t.Helper()
	secondOrigin(t, v.approvalEnv, "co1")
	day := time.Now().UTC().Format(time.DateOnly)
	q := draftCreate()
	q["sourceKey"], q["updateMask"] = "row-b", "staffNo,arrivalDate,employerKey,relation,worksiteKey,positionKey,payGroup,quotaKey,occupancyKey"
	q["data"] = object{"staffNo": "0008", "arrivalDate": day, "employerKey": "co1", "relation": "full", "worksiteKey": "S1", "positionKey": "post1", "payGroup": "pay1", "quotaKey": "quota1", "occupancyKey": "occ2"}
	saved := v.reader.call(t, draftPath+"create", q, 200)
	// 同一公司、门店和岗位，登记及单据的占用键不同。
	v.policy(t, "APPROVAL", "occ2", object{"bookId": fmt.Sprint(v.book.ID), "company": "co1", "store": v.approvalEnv.store, "sourceKey": "row-b", "sourceVersion": "1",
		"segmentNo": saved["segmentNo"], "arrivalDate": day, "quota": "quota1", "unit": "unit2", "share": "share1", "amount": "1", "reserve": true})
	file := draftFile(saved, draftImage(t))
	file["target"].(object)["sourceKey"] = "row-b"
	return v.reader.call(t, draftPath+"upload", file, 200)
}

// otherIntake0035 发起另一人的原单，两人共用企业资料库，账号、原单和写入人均独立。
func (v *intake0035) otherIntake0035(t *testing.T) *intake0035 {
	t.Helper()
	ctx, db := v.ctx, v.db.Client
	draft := v.otherDraft0035(t)
	row := db.HcmRevision.Query().Where(r.CaseID(perContentionCaseID(t, draft))).OnlyX(ctx)
	f := issueInput(t, v.approvalEnv, row)
	f.subject = "other-applicant"
	ensure(t, f.personIssue0034(ctx, true))
	o := &originals21{approvalEnv: v.approvalEnv, d: db.HcmPerDocket.Query().Where(d.CaseID(row.CaseID)).OnlyX(ctx)}
	self := selfLogin0035(t, v.approvalEnv, o.d, "employee-other")
	// 只取新登记的本人标识，写入清单沿用同一版岗位要求。
	writer := fmt.Sprintf("registration:%d:user:%d", self.Access.RegistrationID, self.Access.UserID)
	o.d = db.HcmPerDocket.UpdateOne(o.d).SetWriterRef(writer).SetFillMode("SELF").SetEffectiveOn(*v.d.EffectiveOn).
		SetAllowedFields(v.d.AllowedFields).AddVersion(1).SaveX(ctx)
	self.Page.Version = o.d.Version
	o.store = v.store
	o.store.Session = self.Actor
	return &intake0035{o, self, draft, ctx}
}

// TestPER0035OtherCase 替换为真实他单和不存在的单号得到相同拒绝，实际单据和上传记录不变。
func TestPER0035OtherCase(t *testing.T) {
	v := start0035(t)
	other := v.otherIntake0035(t)
	form := v.form0035(t)
	plan := data.UploadPlan{Command: v.command(t, "PER_ASSET").ID, Category: "ID_BOTH", Sequence: 1, Edition: 2}
	before := other.materialState0035(t)
	v.rejectOther0035(t, other, form, plan)
	if other.materialState0035(t) != before {
		t.Fatal("越权尝试改变了他人材料或版本")
	}
	v.afterSubmit0035(t, form, plan)
}

// afterSubmit0035 切入核验后，重放旧页面及按当前登记开启新页面都无权重写。
func (v *intake0035) afterSubmit0035(t *testing.T, form data.EntryCapture, plan data.UploadPlan) {
	t.Helper()
	ensure(t, v.capture0035(form))
	after := v.materialState0035(t)
	if v.capture0035(form) == nil {
		t.Fatal("重放旧页重复提交")
	}
	v.self.Page.Version, v.self.Page.FillEpoch = v.d.Version, v.d.FillEpoch
	if v.capture0035(form) == nil || v.materialState0035(t) != after {
		t.Fatal("提交后仍能改写已核验内容")
	}
	if _, err := v.self.Photos(v.store, v.d, plan); err == nil {
		t.Fatal("提交后仍可上传")
	}
}

// rejectOther0035 保留自己的真实会员、绑定和入口，替换完整的他单页面定位。
func (v *intake0035) rejectOther0035(t *testing.T, other *intake0035, form data.EntryCapture, plan data.UploadPlan) {
	t.Helper()
	for _, doc := range []*ent.HcmPerDocket{other.d, nil} {
		q := v.self
		q.Page = other.self.Page
		if doc == nil {
			q.Page.Case += 1000000
		}
		err := v.deniedCapture0035(q, doc, form)
		// 两种定位各自返回同一类错误，不产生上传票或提交结果。
		if !errors.Is(err, roles.ErrForbidden) {
			t.Fatal("本人材料提交越界", err)
		}
		if _, err := q.Photos(v.store, doc, plan); !errors.Is(err, roles.ErrForbidden) {
			t.Fatal("本人上传越界", err)
		}
		if _, err := q.Offer(v.ctx, v.store); !errors.Is(err, roles.ErrNotFound) {
			t.Fatal("本人安排越界", err)
		}
	}
}

// materialState0035 只比较持久化对象和各类写入数量，错误信息不带正文。
func (v *intake0035) materialState0035(t *testing.T) string {
	t.Helper()
	db, ctx := v.db.Client, v.ctx
	row := db.HcmPerDocket.GetX(ctx, v.d.ID)
	if !bytes.Equal(row.Form, v.d.Form) || row.Version != v.d.Version || row.FillEpoch != v.d.FillEpoch {
		t.Fatal("原单内容或填写版本发生变化")
	}
	_, digest := digestSpec(t, object{
		"document": row, "uploads": db.HcmPerUpload.Query().Order(ent.Asc("id")).AllX(ctx),
		"assets":  db.HcmPerAsset.Query().Order(ent.Asc("id")).AllX(ctx),
		"secrets": db.HcmPerSecret.Query().CountX(ctx), "views": db.HcmPerViewLog.Query().CountX(ctx),
	})
	return digest
}

// deniedCapture0035 查询与不存在同错，再核整单提交被拒，失败时让外层事务直接回滚。
func (v *intake0035) deniedCapture0035(q data.EntryReader, doc *ent.HcmPerDocket, form data.EntryCapture) error {
	return roles.AttemptTransaction(v.ctx, v.db.Client, func(tx *ent.Tx) error {
		_, err := q.Read(v.ctx, tx, data.SelfDetails{})
		if !errors.Is(err, roles.ErrNotFound) {
			return errors.New("本人阅读透露了其他单据的存在")
		}
		_, err = form.Seal(v.ctx, tx, doc)
		return err
	}).Err
}
