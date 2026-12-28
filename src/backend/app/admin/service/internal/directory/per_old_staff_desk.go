// 工作台和核实原工号专页共用可见行，防止计数与实际核对权分叉。
package directory

import (
	"fmt"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/perstore"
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
	companies := make([]string, 0, len(docs))
	for _, doc := range docs {
		companies = append(companies, doc.CompanyKey)
	}
	return docs, s.loadFields(companies)
}

// oldStaffDesk 使用工作台已有人员锁及当前授权，附加合格核对人的独立待办。
func (w *workSession) oldStaffDesk(out *api.WorkDesk, tab string) error {
	if w.me == nil {
		return nil
	}
	s := &oldStaffSession{OldStaffAccess: OldStaffAccess{SelfAccess: SelfAccess{User: w.subject}}, ctx: w.ctx, tx: w.Tx, team: w.team, me: w.me, now: w.Now}
	docs, err := s.queue(false)
	if err != nil || len(docs) == 0 {
		return err
	}
	loc, err := time.LoadLocation(w.team.Book.TimeZone)
	if err != nil {
		return err
	}
	s.day = w.Now.In(loc).Format(time.DateOnly)
	s.aliases, err = perstore.PersonnelAliases(w.ctx, w.Tx, int64(w.Actor.TenantID))
	if err != nil {
		return err
	}
	return s.addTasks(out, tab, docs)
}

// addTasks 直接返回核对定位，原册文件和说明仍须单独核权。
func (s *oldStaffSession) addTasks(out *api.WorkDesk, tab string, docs []*ent.HcmPerDocket) error {
	for _, doc := range docs {
		x, err := s.decodeOldStaff(doc)
		if err != nil {
			return err
		}
		if !x.allowed(false) {
			continue
		}
		item := &api.WorkItem{CaseId: doc.CaseID, ResultRef: fmt.Sprint(doc.RevisionID), Version: doc.Version, Pending: true,
			Title: "核实原工号 " + x.form.Name + " " + x.form.Number, Business: "PER", State: doc.Stage, Actions: []string{"OLD_STAFF"}}
		addWork(out, tab, item)
	}
	return nil
}
