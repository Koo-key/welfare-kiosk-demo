//go:build windows

package main

import (
	"os/exec"
	"syscall"
	"unsafe"
)

// 검은 창이 뜨지 않게
func hideWindow(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}

var (
	k32                      = syscall.NewLazyDLL("kernel32.dll")
	pCreateJobObject         = k32.NewProc("CreateJobObjectW")
	pSetInformationJobObject = k32.NewProc("SetInformationJobObject")
	pAssignProcessToJob      = k32.NewProc("AssignProcessToJobObject")
	pOpenProcess             = k32.NewProc("OpenProcess")
	job                      uintptr
)

// 중계 프로그램이 꺼지면(작업 관리자에서 끄거나 다시 설치할 때) 음성 인식도 같이 꺼지게
func killWithParent(c *exec.Cmd) {
	if job == 0 {
		h, _, _ := pCreateJobObject.Call(0, 0)
		if h == 0 {
			return
		}
		// JOBOBJECT_EXTENDED_LIMIT_INFORMATION (64비트: 144바이트), LimitFlags 는 16바이트 뒤
		var info [144]byte
		*(*uint32)(unsafe.Pointer(&info[16])) = 0x2000 // JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
		r, _, _ := pSetInformationJobObject.Call(h, 9, uintptr(unsafe.Pointer(&info[0])), uintptr(len(info)))
		if r == 0 {
			return
		}
		job = h
	}
	ph, _, _ := pOpenProcess.Call(0x0001|0x0100, 0, uintptr(c.Process.Pid)) // PROCESS_TERMINATE | PROCESS_SET_QUOTA
	if ph == 0 {
		return
	}
	pAssignProcessToJob.Call(job, ph)
	syscall.CloseHandle(syscall.Handle(ph))
}
