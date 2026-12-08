package procinfo

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// Parent reads the kernel's parent PID, including shell launchers between an
// Assistant and its MCP server. No executable name or claimed session is trusted.
func Parent(pid int) (int, error) {
	if pid <= 0 {
		return 0, ErrUnknown
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(h)
	var info windows.PROCESS_BASIC_INFORMATION
	if err := windows.NtQueryInformationProcess(h, windows.ProcessBasicInformation, unsafe.Pointer(&info),
		uint32(unsafe.Sizeof(info)), nil); err != nil {
		return 0, err
	}
	return int(info.InheritedFromUniqueProcessId), nil
}
