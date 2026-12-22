//go:build windows

package tray

import (
	"os/exec"
	"runtime"
	"syscall"
	"unsafe"
)

const (
	wmDestroy     = 0x0002
	wmCommand     = 0x0111
	wmUser        = 0x0400
	wmTrayIcon    = wmUser + 1
	wmLButtonUp   = 0x0202
	wmRButtonUp   = 0x0205
	nimAdd        = 0x00000000
	nimDelete     = 0x00000002
	nifMessage    = 0x00000001
	nifIcon       = 0x00000002
	nifTip        = 0x00000004
	mfString      = 0x00000000
	mfSeparator   = 0x00000800
	tpmBottomAlign = 0x0020
	tpmRightAlign = 0x0008
	idiApplication = 32512

	idMenuOpen = 1001
	idMenuQuit = 1002
)

var (
	user32               = syscall.NewLazyDLL("user32.dll")
	shell32              = syscall.NewLazyDLL("shell32.dll")
	kernel32             = syscall.NewLazyDLL("kernel32.dll")
	procRegisterClassExW = user32.NewProc("RegisterClassExW")
	procCreateWindowExW  = user32.NewProc("CreateWindowExW")
	procDefWindowProcW   = user32.NewProc("DefWindowProcW")
	procGetMessageW      = user32.NewProc("GetMessageW")
	procTranslateMessage = user32.NewProc("TranslateMessage")
	procDispatchMessageW = user32.NewProc("DispatchMessageW")
	procPostQuitMessage  = user32.NewProc("PostQuitMessage")
	procLoadIconW        = user32.NewProc("LoadIconW")
	procCreatePopupMenu  = user32.NewProc("CreatePopupMenu")
	procAppendMenuW      = user32.NewProc("AppendMenuW")
	procTrackPopupMenu   = user32.NewProc("TrackPopupMenu")
	procDestroyMenu      = user32.NewProc("DestroyMenu")
	procGetCursorPos     = user32.NewProc("GetCursorPos")
	procSetForegroundWnd = user32.NewProc("SetForegroundWindow")
	procShellNotifyIconW = shell32.NewProc("Shell_NotifyIconW")
	procGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
)

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type point struct {
	x, y int32
}

type msg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      point
}

type notifyIconDataW struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
}

// Start launches a lightweight native Windows system tray icon with Open Studio and Quit actions.
func Start(studioURL string, onQuit func()) {
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		hInst, _, _ := procGetModuleHandleW.Call(0)
		className, _ := syscall.UTF16PtrFromString("LlamaMeshTrayWndClass")
		var nid notifyIconDataW

		wndProc := syscall.NewCallback(func(hwnd uintptr, umsg uint32, wParam, lParam uintptr) uintptr {
			switch umsg {
			case wmTrayIcon:
				if lParam == wmRButtonUp || lParam == wmLButtonUp {
					hMenu, _, _ := procCreatePopupMenu.Call()
					openTxt, _ := syscall.UTF16PtrFromString("Open LlamaMesh Studio")
					quitTxt, _ := syscall.UTF16PtrFromString("Quit LlamaMesh (Stop All Engines)")
					procAppendMenuW.Call(hMenu, mfString, idMenuOpen, uintptr(unsafe.Pointer(openTxt)))
					procAppendMenuW.Call(hMenu, mfSeparator, 0, 0)
					procAppendMenuW.Call(hMenu, mfString, idMenuQuit, uintptr(unsafe.Pointer(quitTxt)))
					var pt point
					procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
					procSetForegroundWnd.Call(hwnd)
					procTrackPopupMenu.Call(hMenu, tpmBottomAlign|tpmRightAlign, uintptr(pt.x), uintptr(pt.y), 0, hwnd, 0)
					procDestroyMenu.Call(hMenu)
					return 0
				}
			case wmCommand:
				switch wParam & 0xffff {
				case idMenuOpen:
					_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", studioURL).Start()
				case idMenuQuit:
					procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
					procPostQuitMessage.Call(0)
					if onQuit != nil {
						go onQuit()
					}
				}
				return 0
			case wmDestroy:
				procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
				procPostQuitMessage.Call(0)
				return 0
			}
			ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(umsg), wParam, lParam)
			return ret
		})

		wc := wndClassExW{
			cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			lpfnWndProc:   wndProc,
			hInstance:     hInst,
			lpszClassName: className,
		}
		procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

		title, _ := syscall.UTF16PtrFromString("LlamaMesh")
		hwnd, _, _ := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(title)), 0, 0, 0, 0, 0, 0, 0, hInst, 0)
		if hwnd == 0 {
			return
		}

		hIcon, _, _ := procLoadIconW.Call(0, idiApplication)
		nid = notifyIconDataW{
			cbSize:           uint32(unsafe.Sizeof(notifyIconDataW{})),
			hWnd:             hwnd,
			uID:              1,
			uFlags:           nifMessage | nifIcon | nifTip,
			uCallbackMessage: wmTrayIcon,
			hIcon:            hIcon,
		}
		tipUTF16, _ := syscall.UTF16FromString("LlamaMesh Studio — Click to Open or Quit")
		copy(nid.szTip[:], tipUTF16)
		procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))

		var m msg
		for {
			r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(r) <= 0 {
				break
			}
			procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}
	}()
}
