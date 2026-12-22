// 调动和调薪分开核准，操作用途由当前节点决定。
package directory

import (
	"go-wind-admin/app/admin/service/internal/policy"
)

// transferFields 同一许可必须覆盖调动的组织、岗位、工资组和名额。
func transferFields(q *policy.Request, form string) {
	q.Fields = map[string]string{"employmentNo": "read", "effectiveOn": "read", "assignment": "read"}
	if q.Action == "entry" {
		q.Action = form
		q.Fields["assignment"] = "write"
		return
	}
	q.Action = form + "_" + q.Action
}
