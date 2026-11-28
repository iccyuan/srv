//go:build windows

package platform

import (
	"syscall"
	"time"
	"unsafe"
)

// windowsPrompter displays a native Windows Yes/No warning dialog via
// user32.dll MessageBoxTimeoutW (falling back to MessageBoxW if the
// timeout export isn't available). Zero external process startup, full
// UTF-16 Unicode support, default button set to No (MB_DEFBUTTON2) so
// an accidental Enter never approves a high-risk operation, and bounded
// by timeout so unattended sessions never hang the MCP loop.
type windowsPrompter struct{}

var (
	user32DLL                    = syscall.NewLazyDLL("user32.dll")
	procMessageBoxTimeoutW       = user32DLL.NewProc("MessageBoxTimeoutW")
	procMessageBoxW              = user32DLL.NewProc("MessageBoxW")
	procGetProcessWindowStation  = user32DLL.NewProc("GetProcessWindowStation")
	procGetUserObjectInformation = user32DLL.NewProc("GetUserObjectInformationW")
)

func (windowsPrompter) Confirm(title, body string, timeout time.Duration) (allow bool, asked bool) {
	if !hasInteractiveDesktop() {
		return false, false
	}
	titlePtr, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		return false, false
	}
	bodyPtr, err := syscall.UTF16PtrFromString(body)
	if err != nil {
		return false, false
	}

	const (
		mbYesNo         = 0x00000004
		mbIconWarning   = 0x00000030
		mbDefButton2    = 0x00000100
		mbTaskModal     = 0x00002000
		mbSetForeground = 0x00010000
		mbTopMost       = 0x00040000

		idCancel  = 2
		idYes     = 6
		idNo      = 7
		idTimeout = 32000
	)
	flags := uintptr(mbYesNo | mbIconWarning | mbDefButton2 | mbTaskModal | mbSetForeground | mbTopMost)

	var ret uintptr
	if timeout > 0 && procMessageBoxTimeoutW.Find() == nil {
		ms := uint32(timeout.Milliseconds())
		if ms == 0 {
			ms = 1
		}
		ret, _, _ = procMessageBoxTimeoutW.Call(
			0,
			uintptr(unsafe.Pointer(bodyPtr)),
			uintptr(unsafe.Pointer(titlePtr)),
			flags,
			0,
			uintptr(ms),
		)
	} else {
		ret, _, _ = procMessageBoxW.Call(
			0,
			uintptr(unsafe.Pointer(bodyPtr)),
			uintptr(unsafe.Pointer(titlePtr)),
			flags,
		)
	}

	switch ret {
	case idYes:
		return true, true
	case idNo, idCancel:
		return false, true
	case idTimeout, 0:
		return false, false
	default:
		return false, false
	}
}

// hasInteractiveDesktop checks WSF_VISIBLE on the current process's
// window station so Windows services / non-interactive CI runners
// degrade cleanly to asked=false instead of blocking on a hidden dialog.
func hasInteractiveDesktop() bool {
	if procGetProcessWindowStation.Find() != nil || procGetUserObjectInformation.Find() != nil {
		return true
	}
	hWinSta, _, _ := procGetProcessWindowStation.Call()
	if hWinSta == 0 {
		return false
	}
	const (
		uoiFlags   = 1
		wsfVisible = 0x0001
	)
	type userObjectFlags struct {
		inherit  int32
		reserved int32
		flags    uint32
	}
	var uof userObjectFlags
	var needed uint32
	r1, _, _ := procGetUserObjectInformation.Call(
		hWinSta,
		uoiFlags,
		uintptr(unsafe.Pointer(&uof)),
		unsafe.Sizeof(uof),
		uintptr(unsafe.Pointer(&needed)),
	)
	if r1 == 0 {
		return false
	}
	return (uof.flags & wsfVisible) != 0
}
