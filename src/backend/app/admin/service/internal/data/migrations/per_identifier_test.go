// 工号按公司排他，其他来源号仅在获准的编号域内使用。
package migrations

import "testing"

// perInsertID 每个号码引用人事人员及经办修订。
const perInsertID = `INSERT INTO hcm_per_identifier
 (id,tenant_id,origin_book_id,revision_id,person_id,kind,namespace,source_key,value_key,proof_ref,valid_from,valid_until) VALUES `

// TestPERPersonStoreStaff 编号区间按公司和首个失效日交接，不按导入渠道分裂。
func TestPERPersonStoreStaff(t *testing.T) {
	db := perPeople(t)
	mustExec(t, db, perInsertID+`
     (1,1,1,1,11,'STAFF','C1','manual','0007','A','2028-01-01','2028-02-16'),
     (2,1,2,2,12,'STAFF','C2','manual','0007','B','2028-01-01',NULL),
     (3,1,2,2,12,'STAFF','C1','feed','0007','C','2028-02-16',NULL)`)
	// 2 月 15 日仍属原人，16 日已经交给下一人。换来源、账套也不能重叠。
	expectState(t, db, perInsertID+`(4,1,2,2,12,'STAFF','C1','feed','0007','D','2028-02-15','2028-02-16')`, "23P01")
	const lookup = `SELECT person_id FROM hcm_per_identifier WHERE tenant_id=1 AND kind='STAFF'
      AND namespace='C1' AND value_key='0007' AND replaced_by IS NULL
      AND daterange(valid_from,valid_until,'[)') @> $1::date`
	var old, now int64
	checkOK(t, db.QueryRowContext(t.Context(), lookup, "2028-02-15").Scan(&old))
	checkOK(t, db.QueryRowContext(t.Context(), lookup, "2028-02-16").Scan(&now))
	if old != 11 || now != 12 {
		t.Fatalf("历史归属错误 %d 到 %d", old, now)
	}
}
