//go:build !infin_router

package main

import (
	"golang.org/x/sys/windows"
	"os/exec"
	"unsafe"
)

func limitScript() bool {
	job, e := windows.CreateJobObject(nil, nil)
	if e != nil {
		return false
	}
	defer windows.CloseHandle(job)
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_PROCESS_MEMORY | windows.JOB_OBJECT_LIMIT_ACTIVE_PROCESS
	info.BasicLimitInformation.ActiveProcessLimit = 1
	info.ProcessMemoryLimit = 128<<20 + scriptShadowBytes
	_, e = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)))
	if e != nil {
		return false
	}
	return windows.AssignProcessToJobObject(job, windows.CurrentProcess()) == nil
}
func quietLab(cmd *exec.Cmd) { cmd.SysProcAttr.CreationFlags = windows.CREATE_NO_WINDOW }
