// 工作台和核实原工号专页共用可见行，防止计数与实际核对权分叉。
package directory

import (
	"fmt"
	"google.golang.org/protobuf/proto"
	"slices"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
)

// queue 按同一批公司读当前字段版。无案时不装载人员归并链。
func (s *oldStaffSession) queue(mine bool) ([]*ent.HcmPerDocket, error) {
	find := s.query()
	if mine {
		find.Where(d.OwnerBindingID(s.me.BindingID))
	} else {
		find.Where(d.Stage("PENDING"))
	}
	docs, err := find.Order(ent.Desc(d.FieldID)).All(s.ctx)
	if err != nil || len(docs) == 0 {
		return nil, err
	}
	// 批量装载，避免逐案读取字段权限。
	companies := make([]string, 0, len(docs))
	for _, doc := range docs {
		companies = append(companies, doc.CompanyKey)
	}
	return docs, s.loadFields(companies)
}

// oldStaffDesk 使用工作台已有人员锁及当前授权，附加合格核对人的独立待办。
func (w *workSession) oldStaffDesk(out *api.WorkDesk, q *api.DeskQuery) error {
	if w.me == nil {
		return nil
	}
	s := &oldStaffSession{OldStaffAccess: OldStaffAccess{SelfAccess: SelfAccess{User: w.subject}}, ctx: w.ctx, tx: w.Tx, team: w.team, me: w.me, now: w.Now}
	out.OpeningObjects = s.openingObjects()
	docs, err := s.queue(false)
	if err != nil {
		return err
	}
	// 有原册时复用本次载入的别名与原店范围。
	if len(docs) > 0 {
		if err = s.loadContext(); err != nil {
			return err
		}
		if err = s.addTasks(out, q, docs); err != nil {
			return err
		}
	}
	return w.reviewDesk(s, out, q)
}

// addTasks 直接返回核对定位，原册文件和说明仍须单独核权。
func (s *oldStaffSession) addTasks(out *api.WorkDesk, q *api.DeskQuery, docs []*ent.HcmPerDocket) error {
	for _, doc := range docs {
		x, err := s.decodeOldStaff(doc)
		if err != nil {
			return err
		}
		if !x.allowed(false) {
			continue
		}
		item := &api.WorkItem{Kind: "OLD_STAFF", RevisionId: fmt.Sprint(doc.RevisionID), CaseId: doc.CaseID, ResultRef: fmt.Sprint(doc.RevisionID), Version: doc.Version, Pending: true, Title: "核实原工号 " + x.form.Name + " " + x.form.Number, Business: "PER", State: doc.Stage, Actions: []string{"OLD_STAFF"}}
		// 仅在原有姓名、原号核准通过后才允许筛选。
		item.EmployeeName, item.StaffNo = proto.String(x.form.Name), proto.String(x.form.Number)
		item.RequiredAction, item.Content = proto.String("核实原工号"), proto.String("核对原册")
		item.SubmittedAt = proto.String(doc.UpdatedAt.UTC().Format(time.RFC3339))
		if m := s.team.Members[uint32(doc.OwnerMember)]; m != nil {
			item.Submitter = proto.String(m.Name)
		}
		if deskFilter(q, item, x.form.Target, "核实原工号") {
			addWork(out, q.Tab, item)
		}
	}
	return nil
}

// openingObjects 名单核对入口只交付本人获权的对象，实际批次由名单服务复验。
func (s *oldStaffSession) openingObjects() []string {
	loc, err := time.LoadLocation(s.team.Book.TimeZone)
	if err != nil {
		return nil
	}
	r := s.read(s.me)
	r.q.At = s.now.In(loc)
	r.q.Date = r.q.At.Format(time.DateOnly)
	// 与名单入口使用相同的账套授权日，核对权限不得跨日复用。
	var objects []string
	items := personnelItems(r.cat)
	for _, row := range s.me.Rows {
		it, ok := items[row.ItemID]
		if ok && it.Action == "enroll_check" && row.Kind == "STORE" && !r.proof.Denied(r.cat, it.ID, row.ObjectID) && personnelAllowed(r.q, it, row) {
			objects = append(objects, row.ObjectID)
		}
	}
	slices.Sort(objects)
	return slices.Compact(objects)
}
