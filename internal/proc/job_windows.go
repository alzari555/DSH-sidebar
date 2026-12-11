//go:build windows

package proc

import (
	"fmt"
	"sync"
	"syscall"
	"unsafe"
)

var (
	kernel32                    = syscall.NewLazyDLL("kernel32.dll")
	procCreateJobObjectW        = kernel32.NewProc("CreateJobObjectW")
	procSetInformationJobObject = kernel32.NewProc("SetInformationJobObject")
	procAssignProcessToJobObj   = kernel32.NewProc("AssignProcessToJobObject")
	procTerminateJobObject      = kernel32.NewProc("TerminateJobObject")
	procQueryInformationJobObj  = kernel32.NewProc("QueryInformationJobObject")
	procOpenProcess             = kernel32.NewProc("OpenProcess")
	procCloseHandle             = kernel32.NewProc("CloseHandle")
	procGetCurrentProcess       = kernel32.NewProc("GetCurrentProcess")
)

const (
	jobObjectBasicProcessIdList       = 3
	jobObjectExtendedLimitInformation = 9
	jobObjectLimitKillOnJobClose      = 0x00002000
	processAllAccess                  = 0x001FFFFF
	processQueryLimitedInfo           = 0x1000
	processVMRead                     = 0x0010
)

type jobObjectBasicLimitInformation struct {
	PerProcessUserTimeLimit int64
	PerJobUserTimeLimit     int64
	LimitFlags              uint32
	MinimumWorkingSetSize   uintptr
	MaximumWorkingSetSize   uintptr
	ActiveProcessLimit      uint32
	Affinity                uintptr
	PriorityClass           uint32
	SchedulingClass         uint32
}

type ioCounters struct {
	ReadOperationCount  uint64
	WriteOperationCount uint64
	OtherOperationCount uint64
	ReadTransferCount   uint64
	WriteTransferCount  uint64
	OtherTransferCount  uint64
}

type jobObjectExtendedLimitInformationData struct {
	BasicLimitInformation jobObjectBasicLimitInformation
	IoInfo                ioCounters
	ProcessMemoryLimit    uintptr
	JobMemoryLimit        uintptr
	PeakProcessMemoryUsed uintptr
	PeakJobMemoryUsed     uintptr
}

type Job struct {
	mu     sync.Mutex
	handle syscall.Handle
}

func CreateKillOnCloseJob() (*Job, error) {
	r1, _, err := procCreateJobObjectW.Call(0, 0)
	if r1 == 0 {
		return nil, fmt.Errorf("CreateJobObjectW failed: %w", err)
	}
	handle := syscall.Handle(r1)

	var info jobObjectExtendedLimitInformationData
	info.BasicLimitInformation.LimitFlags = jobObjectLimitKillOnJobClose

	ok, _, setErr := procSetInformationJobObject.Call(
		uintptr(handle),
		uintptr(jobObjectExtendedLimitInformation),
		uintptr(unsafe.Pointer(&info)),
		unsafe.Sizeof(info),
	)
	if ok == 0 {
		procCloseHandle.Call(uintptr(handle))
		return nil, fmt.Errorf("SetInformationJobObject failed: %w", setErr)
	}

	return &Job{handle: handle}, nil
}

func (j *Job) AssignPID(pid int) error {
	if j == nil {
		return nil
	}
	j.mu.Lock()
	handle := j.handle
	j.mu.Unlock()
	if handle == 0 {
		return fmt.Errorf("job closed")
	}

	pHandle, _, err := procOpenProcess.Call(uintptr(processAllAccess), 0, uintptr(uint32(pid)))
	if pHandle == 0 {
		return fmt.Errorf("OpenProcess(%d) failed: %w", pid, err)
	}
	defer procCloseHandle.Call(pHandle)

	ok, _, assignErr := procAssignProcessToJobObj.Call(uintptr(handle), pHandle)
	if ok == 0 {
		return fmt.Errorf("AssignProcessToJobObject(%d) failed: %w", pid, assignErr)
	}
	return nil
}

func (j *Job) TerminateAndClose() error {
	if j == nil {
		return nil
	}
	j.mu.Lock()
	handle := j.handle
	j.handle = 0
	j.mu.Unlock()
	if handle == 0 {
		return nil
	}

	ok, _, err := procTerminateJobObject.Call(uintptr(handle), 1)
	procCloseHandle.Call(uintptr(handle))
	if ok == 0 {
		return fmt.Errorf("TerminateJobObject failed: %w", err)
	}
	return nil
}

func (j *Job) Handle() syscall.Handle {
	if j == nil {
		return 0
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.handle
}
