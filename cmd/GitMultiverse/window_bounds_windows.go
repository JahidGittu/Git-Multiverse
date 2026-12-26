//go:build windows

package main

import (
	"context"
	"os"
	"sync"
	"syscall"
	"unsafe"

	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

var (
	winBoundsUser32DLL   = syscall.NewLazyDLL("user32.dll")
	winBoundsShcoreDLL   = syscall.NewLazyDLL("shcore.dll")
	winBoundsDwmapiDLL   = syscall.NewLazyDLL("dwmapi.dll")
	procBndGetCursorPos  = winBoundsUser32DLL.NewProc("GetCursorPos")
	procBndMonFromRect   = winBoundsUser32DLL.NewProc("MonitorFromRect")
	procBndMonFromWindow = winBoundsUser32DLL.NewProc("MonitorFromWindow")
	procBndGetMonInfoW   = winBoundsUser32DLL.NewProc("GetMonitorInfoW")
	procBndGetDpiForWnd  = winBoundsUser32DLL.NewProc("GetDpiForWindow")
	procBndGetDpiForMon  = winBoundsShcoreDLL.NewProc("GetDpiForMonitor")
	procBndEnumWindows   = winBoundsUser32DLL.NewProc("EnumWindows")
	procBndGetWndPID     = winBoundsUser32DLL.NewProc("GetWindowThreadProcessId")
	procBndGetWindow     = winBoundsUser32DLL.NewProc("GetWindow")
	procBndGetWndTextW   = winBoundsUser32DLL.NewProc("GetWindowTextW")
	procBndIsWndVisible  = winBoundsUser32DLL.NewProc("IsWindowVisible")
	procBndSetWindowPos  = winBoundsUser32DLL.NewProc("SetWindowPos")
	procBndSysParamsW    = winBoundsUser32DLL.NewProc("SystemParametersInfoW")
	procBndDwmSetAttr    = winBoundsDwmapiDLL.NewProc("DwmSetWindowAttribute")
)

const (
	winMonitorDefaultToPrimary  = 1
	winMonitorDefaultToNearest  = 2
	winMDTEffectiveDPI          = 0
	winGWOwner                  = 4
	winSWPNoZOrder              = 0x0004
	winSWPNoActivate            = 0x0010
	winSWPFrameChanged          = 0x0020
	winSPIGetWorkArea           = 0x0030
	winDWMWAWindowCornerPref    = 33
	winDWMWCPDefault            = 0
	winDWMWCPRound              = 2
	winDWMWABorderColor         = 34
	winColorNone             uint32 = 0xFFFFFFFE
)

type winBndRECT struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type winBndPOINT struct {
	X int32
	Y int32
}

type winBndMONITORINFO struct {
	CbSize    uint32
	RcMonitor winBndRECT
	RcWork    winBndRECT
	DwFlags   uint32
}

var (
	bndEnumMu         sync.Mutex
	bndEnumCallback   uintptr
	bndEnumOnce       sync.Once
	bndEnumTargetPID  uint32
	bndEnumTargetText string
	bndEnumExactHWND  uintptr
	bndEnumVisHWND    uintptr
	bndEnumAnyHWND    uintptr
)

func initBndEnumCallback() {
	bndEnumOnce.Do(func() {
		bndEnumCallback = syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
			var pid uint32
			_, _, _ = procBndGetWndPID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
			if pid != bndEnumTargetPID {
				return 1
			}
			owner, _, _ := procBndGetWindow.Call(hwnd, winGWOwner)
			if owner != 0 {
				return 1
			}
			vis, _, _ := procBndIsWndVisible.Call(hwnd)
			buf := make([]uint16, 256)
			n, _, _ := procBndGetWndTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
			text := syscall.UTF16ToString(buf[:n])
			if bndEnumTargetText != "" && text == bndEnumTargetText {
				bndEnumExactHWND = hwnd
				return 0
			}
			if vis != 0 && bndEnumVisHWND == 0 {
				bndEnumVisHWND = hwnd
			}
			if bndEnumAnyHWND == 0 && text != "" {
				bndEnumAnyHWND = hwnd
			}
			return 1
		})
	})
}

func platformFindProcessWindow(preferredTitle string) uintptr {
	initBndEnumCallback()
	bndEnumMu.Lock()
	defer bndEnumMu.Unlock()

	bndEnumTargetPID = uint32(os.Getpid())
	bndEnumTargetText = preferredTitle
	bndEnumExactHWND = 0
	bndEnumVisHWND = 0
	bndEnumAnyHWND = 0

	_, _, _ = procBndEnumWindows.Call(bndEnumCallback, 0)
	if bndEnumExactHWND != 0 {
		return bndEnumExactHWND
	}
	if bndEnumVisHWND != 0 {
		return bndEnumVisHWND
	}
	return bndEnumAnyHWND
}

func winScalePhysToLogical(val int, dpi uint32) int {
	if dpi == 0 {
		dpi = 96
	}
	return (val * 96) / int(dpi)
}

func winScaleLogicalToPhys(val int, dpi uint32) int {
	if dpi == 0 {
		dpi = 96
	}
	return (val*int(dpi) + 48) / 96
}

func winMonitorWorkAreaAndDPI(hwnd uintptr) (winBndRECT, uint32, bool) {
	var hMon uintptr
	if hwnd != 0 {
		hMon, _, _ = procBndMonFromWindow.Call(hwnd, winMonitorDefaultToNearest)
	} else {
		var pt winBndPOINT
		r, _, _ := procBndGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
		if r != 0 {
			rc := winBndRECT{Left: pt.X, Top: pt.Y, Right: pt.X + 1, Bottom: pt.Y + 1}
			hMon, _, _ = procBndMonFromRect.Call(uintptr(unsafe.Pointer(&rc)), winMonitorDefaultToNearest)
		}
		if hMon == 0 {
			hMon, _, _ = procBndMonFromWindow.Call(0, winMonitorDefaultToPrimary)
		}
	}

	var mi winBndMONITORINFO
	mi.CbSize = uint32(unsafe.Sizeof(mi))
	var work winBndRECT
	hasWork := false
	if hMon != 0 {
		ok, _, _ := procBndGetMonInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi)))
		if ok != 0 {
			work = mi.RcWork
			hasWork = true
		}
	}
	if !hasWork {
		ok, _, _ := procBndSysParamsW.Call(winSPIGetWorkArea, 0, uintptr(unsafe.Pointer(&work)), 0)
		if ok == 0 {
			return winBndRECT{}, 96, false
		}
	}

	var dpi uint32 = 96
	if hMon != 0 && procBndGetDpiForMon.Find() == nil {
		var dpiX, dpiY uint32
		hr, _, _ := procBndGetDpiForMon.Call(hMon, winMDTEffectiveDPI, uintptr(unsafe.Pointer(&dpiX)), uintptr(unsafe.Pointer(&dpiY)))
		if hr == 0 && dpiX >= 96 {
			dpi = dpiX
		}
	}
	if dpi == 96 && hwnd != 0 && procBndGetDpiForWnd.Find() == nil {
		r, _, _ := procBndGetDpiForWnd.Call(hwnd)
		if uint32(r) >= 96 {
			dpi = uint32(r)
		}
	}
	return work, dpi, true
}

func platformEnableRoundedCorners(hwnd uintptr, rounded bool) {
	if hwnd == 0 || procBndDwmSetAttr.Find() != nil {
		return
	}
	var pref uint32 = winDWMWCPDefault
	if rounded {
		pref = winDWMWCPRound
	}
	_, _, _ = procBndDwmSetAttr.Call(
		hwnd,
		winDWMWAWindowCornerPref,
		uintptr(unsafe.Pointer(&pref)),
		unsafe.Sizeof(pref),
	)
	// Subtle Win11-native hairline border around light/dark frameless shells without harsh color seams
	if !rounded {
		c := winColorNone
		_, _, _ = procBndDwmSetAttr.Call(hwnd, winDWMWABorderColor, uintptr(unsafe.Pointer(&c)), unsafe.Sizeof(c))
	}
}

func platformComputeStartupBounds(desiredW, desiredH, minW, minH, maxW, maxH, margin int) WindowBoundsPlan {
	work, dpi, ok := winMonitorWorkAreaAndDPI(0)
	if !ok {
		return FitWindowBoundsToWorkArea(desiredW, desiredH, minW, minH, maxW, maxH, 0, 0, 0, 0, margin)
	}
	workX := winScalePhysToLogical(int(work.Left), dpi)
	workY := winScalePhysToLogical(int(work.Top), dpi)
	workW := winScalePhysToLogical(int(work.Right-work.Left), dpi)
	workH := winScalePhysToLogical(int(work.Bottom-work.Top), dpi)
	return FitWindowBoundsToWorkArea(desiredW, desiredH, minW, minH, maxW, maxH, workX, workY, workW, workH, margin)
}

func platformApplyWindowBoundsAndCenter(
	ctx context.Context,
	title string,
	desiredW, desiredH, minW, minH, maxW, maxH, margin int,
	maximized bool,
) {
	hwnd := platformFindProcessWindow(title)
	platformEnableRoundedCorners(hwnd, !maximized)

	work, dpi, ok := winMonitorWorkAreaAndDPI(hwnd)
	if !ok {
		if ctx != nil {
			wailsRuntime.WindowSetMaxSize(ctx, maxW, maxH)
			wailsRuntime.WindowSetMinSize(ctx, minW, minH)
			if maximized {
				wailsRuntime.WindowMaximise(ctx)
			} else {
				wailsRuntime.WindowSetSize(ctx, desiredW, desiredH)
				wailsRuntime.WindowCenter(ctx)
			}
		}
		return
	}

	workW := winScalePhysToLogical(int(work.Right-work.Left), dpi)
	workH := winScalePhysToLogical(int(work.Bottom-work.Top), dpi)
	workX := winScalePhysToLogical(int(work.Left), dpi)
	workY := winScalePhysToLogical(int(work.Top), dpi)

	plan := FitWindowBoundsToWorkArea(desiredW, desiredH, minW, minH, maxW, maxH, workX, workY, workW, workH, margin)

	if ctx != nil {
		wailsRuntime.WindowSetMaxSize(ctx, plan.MaxWidth, plan.MaxHeight)
		wailsRuntime.WindowSetMinSize(ctx, plan.MinWidth, plan.MinHeight)
		if maximized {
			wailsRuntime.WindowMaximise(ctx)
			return
		}
		wailsRuntime.WindowSetSize(ctx, plan.Width, plan.Height)
	}

	if hwnd != 0 && !maximized {
		physWorkW := int(work.Right - work.Left)
		physWorkH := int(work.Bottom - work.Top)
		physW := winScaleLogicalToPhys(plan.Width, dpi)
		physH := winScaleLogicalToPhys(plan.Height, dpi)
		if physW > physWorkW {
			physW = physWorkW
		}
		if physH > physWorkH {
			physH = physWorkH
		}
		posX, posY := CenterOriginInWorkArea(physW, physH, int(work.Left), int(work.Top), physWorkW, physWorkH)
		_, _, _ = procBndSetWindowPos.Call(
			hwnd,
			0,
			uintptr(posX),
			uintptr(posY),
			uintptr(physW),
			uintptr(physH),
			winSWPNoZOrder|winSWPNoActivate|winSWPFrameChanged,
		)
	} else if ctx != nil && !maximized {
		wailsRuntime.WindowCenter(ctx)
	}
}
