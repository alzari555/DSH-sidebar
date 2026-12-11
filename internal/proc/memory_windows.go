//go:build windows

package proc

import (
	"syscall"
	"unsafe"
)

var (
	psapi                 = syscall.NewLazyDLL("psapi.dll")
	procGetProcessMemInfo = psapi.NewProc("GetProcessMemoryInfo")
)

type processMemoryCounters struct {
	CB                         uint32
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
}

type jobObjectBasicProcessIdListData struct {
	NumberOfAssignedProcesses uint32
	NumberOfProcessIdsInList  uint32
	ProcessIdList             [64]uintptr
}

func processWorkingSetBytes(handle uintptr) (uint64, bool) {
	var counters processMemoryCounters
	counters.CB = uint32(unsafe.Sizeof(counters))
	ok, _, _ := procGetProcessMemInfo.Call(
		handle,
		uintptr(unsafe.Pointer(&counters)),
		uintptr(counters.CB),
	)
	if ok == 0 {
		return 0, false
	}
	return uint64(counters.WorkingSetSize), true
}

func SelfWorkingSetMB() float64 {
	h, _, _ := procGetCurrentProcess.Call()
	if h == 0 {
		return 0
	}
	bytes, ok := processWorkingSetBytes(h)
	if !ok {
		return 0
	}
	return float64(bytes) / (1024 * 1024)
}

func (j *Job) ProcessIDs() []int {
	handle := j.Handle()
	if handle == 0 {
		return nil
	}
	var list jobObjectBasicProcessIdListData
	var retLen uint32
	ok, _, _ := procQueryInformationJobObj.Call(
		uintptr(handle),
		uintptr(jobObjectBasicProcessIdList),
		uintptr(unsafe.Pointer(&list)),
		unsafe.Sizeof(list),
		uintptr(unsafe.Pointer(&retLen)),
	)
	if ok == 0 && list.NumberOfProcessIdsInList == 0 {
		return nil
	}
	count := int(list.NumberOfProcessIdsInList)
	if count > len(list.ProcessIdList) {
		count = len(list.ProcessIdList)
	}
	pids := make([]int, 0, count)
	for i := 0; i < count; i++ {
		if list.ProcessIdList[i] != 0 {
			pids = append(pids, int(list.ProcessIdList[i]))
		}
	}
	return pids
}

func (j *Job) WorkingSetMB() (float64, int) {
	pids := j.ProcessIDs()
	if len(pids) == 0 {
		return 0, 0
	}
	var totalBytes uint64
	alive := 0
	for _, pid := range pids {
		h, _, _ := procOpenProcess.Call(uintptr(processQueryLimitedInfo|processVMRead), 0, uintptr(uint32(pid)))
		if h == 0 {
			continue
		}
		bytes, ok := processWorkingSetBytes(h)
		procCloseHandle.Call(h)
		if ok {
			totalBytes += bytes
			alive++
		}
	}
	return float64(totalBytes) / (1024 * 1024), alive
}
