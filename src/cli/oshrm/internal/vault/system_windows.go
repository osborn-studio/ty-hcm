package vault

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"

	"oshrm/internal/reply"
)

// Windows 凭据管理器的固定取值，来自系统头文件 wincred.h。
const (
	credGeneric  = 1    // 普通凭据
	credMachine  = 2    // 只留在这台电脑，不随账号漫游
	credNotFound = 1168 // 没有这一条
)

// 凭据管理器的四个系统调用。
var (
	advapi     = syscall.NewLazyDLL("advapi32.dll")
	credRead   = advapi.NewProc("CredReadW")
	credWrite  = advapi.NewProc("CredWriteW")
	credDelete = advapi.NewProc("CredDeleteW")
	credFree   = advapi.NewProc("CredFree")
)

// credential 与系统的 CREDENTIALW 逐项对应，顺序和类型都不能改。
type credential struct {
	flags       uint32           // 标记，不用
	kind        uint32           // 种类
	target      *uint16          // 条目名
	comment     *uint16          // 备注，不用
	written     syscall.Filetime // 写入时间，由系统填写
	size        uint32           // 内容长度
	blob        *byte            // 内容
	persist     uint32           // 保存范围
	attrCount   uint32           // 附加项个数，不用
	attributes  uintptr          // 附加项，不用
	targetAlias *uint16          // 别名，不用
	user        *uint16          // 账号名
}

// winStore 用 Windows 凭据管理器保存，不落文件。
type winStore struct{}

// systemStore Windows 一律用凭据管理器，因为文件权限没法用同样的办法核对。
func systemStore() Store {
	return winStore{}
}

// owned Windows 不用文件保存，遇到就拒绝。
func owned(os.FileInfo) bool {
	return false
}

// credName 条目名。
func credName() *uint16 {
	return syscall.StringToUTF16Ptr(service + "/" + account)
}

// credFault 把系统错误变成给人看的说明，不带内容。
func credFault(err error) error {
	code, _ := err.(syscall.Errno)
	// 本来就没有，不算出错。
	if code == credNotFound {
		return nil
	}
	return reply.NewFault(reply.Internal, fmt.Sprintf("Windows 凭据管理器拒绝了请求（代码 %d）", uint32(code)), "请重新登录 Windows 后再试一次")
}

// Load 读出后复制一份，再交还系统分配的内存。
func (winStore) Load() ([]byte, error) {
	var found *credential
	ok, _, err := credRead.Call(uintptr(unsafe.Pointer(credName())), credGeneric, 0, uintptr(unsafe.Pointer(&found)))
	if ok == 0 {
		return nil, credFault(err)
	}
	defer credFree.Call(uintptr(unsafe.Pointer(found)))
	return append([]byte(nil), unsafe.Slice(found.blob, found.size)...), nil
}

// Save 覆盖保存。内容直接交给系统，不经过进程参数。
func (winStore) Save(data []byte) error {
	if len(data) == 0 || len(data) > sizeLimit {
		return reply.NewFault(reply.Internal, "登录信息的大小不对，没有保存", "请联系系统管理员")
	}
	entry := credential{kind: credGeneric, target: credName(), size: uint32(len(data)), blob: &data[0],
		persist: credMachine, user: syscall.StringToUTF16Ptr(account)}
	ok, _, err := credWrite.Call(uintptr(unsafe.Pointer(&entry)), 0)
	if ok == 0 {
		return credFault(err)
	}
	return nil
}

// Clear 删除这一条，本来就没有也算成功。
func (winStore) Clear() error {
	ok, _, err := credDelete.Call(uintptr(unsafe.Pointer(credName())), credGeneric, 0)
	if ok == 0 {
		return credFault(err)
	}
	return nil
}
