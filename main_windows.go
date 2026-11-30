//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

var user = syscall.NewLazyDLL("user32.dll")
var kernel = syscall.NewLazyDLL("kernel32.dll")
var gdi = syscall.NewLazyDLL("gdi32.dll")

func wide(s string) *uint16 { return syscall.StringToUTF16Ptr(s) }

//go:uintptrescapes
func ui(name string, args ...uintptr) uintptr { v, _, _ := user.NewProc(name).Call(args...); return v }

type class struct {
	size, style                                          uint32
	proc                                                 uintptr
	extraClass, extraWindow                              int32
	instance, icon, cursor, brush, menu, name, iconSmall uintptr
}
type msg struct {
	hwnd    uintptr
	message uint32
	w, l    uintptr
	time    uint32
	x, y    int32
	private uint32
}

var window, instance, status, play, prepare, accounts uintptr
var scale = 96

var completed = make(chan string, 1)
var busy bool
var fonts []uintptr

func px(n int) uintptr { return uintptr(n * scale / 96) }
func control(kind, label string, flags uintptr, x, y, w, h, id, pt, weight int) uintptr {
	child := ui("CreateWindowExW", 0, uintptr(unsafe.Pointer(wide(kind))), uintptr(unsafe.Pointer(wide(label))), 0x50000000|flags, px(x), px(y), px(w), px(h), window, uintptr(id), instance, 0)
	font, _, _ := gdi.NewProc("CreateFontW").Call(uintptr(-pt*scale/72), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(wide("Segoe UI"))))
	fonts = append(fonts, font)
	ui("SendMessageW", child, 0x30, font, 1)
	return child
}

// Compare executable paths so a separate personal Prism installation can stay open.
func checkPrismClosed(prism string) error {
	snapshot, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(snapshot)
	var entry syscall.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	err = syscall.Process32First(snapshot, &entry)
	for err == nil {
		if strings.EqualFold(syscall.UTF16ToString(entry.ExeFile[:]), filepath.Base(prism)) {
			h, openErr := syscall.OpenProcess(0x1000, false, entry.ProcessID)
			if openErr == nil {
				buffer := make([]uint16, 32768)
				n := uint32(len(buffer))
				ok, _, _ := kernel.NewProc("QueryFullProcessImageNameW").Call(uintptr(h), 0, uintptr(unsafe.Pointer(&buffer[0])), uintptr(unsafe.Pointer(&n)))
				syscall.CloseHandle(h)
				if ok != 0 && strings.EqualFold(filepath.Clean(syscall.UTF16ToString(buffer[:n])), filepath.Clean(prism)) {
					return fmt.Errorf("Zamknij grę i okno Prism tego launchera, a następnie kliknij ponownie. Instancja wymaga aktualizacji.")
				}
			}
		}
		err = syscall.Process32Next(snapshot, &entry)
	}
	if err != syscall.ERROR_NO_MORE_FILES {
		return err
	}
	return nil
}

func progress(message string) {
	ui("SendMessageW", status, 0x000c, 0, uintptr(unsafe.Pointer(wide(message))))
}

func wndproc(hwnd uintptr, message uint32, w, l uintptr) uintptr {
	return handleWindow(hwnd, message, w, l)
}
func main() {
	if len(os.Args) == 3 && os.Args[1] == "--licenses" {
		if err := os.WriteFile(os.Args[2], licenseNotices, 0644); err != nil {
			ui("MessageBoxW", 0, uintptr(unsafe.Pointer(wide(err.Error()))), uintptr(unsafe.Pointer(wide("Licencje CobbleThrone"))), 0x10)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--wrap-java" {
		os.Exit(wrapJava(os.Args[2:]))
		return
	}
	if len(os.Args) == 3 && os.Args[1] == "--apply-update" {
		os.Exit(applyUpdate(os.Args[2]))
		return
	}
	if err := initializeApp(); err != nil {
		ui("MessageBoxW", 0, uintptr(unsafe.Pointer(wide(err.Error()))), uintptr(unsafe.Pointer(wide(profileName))), 0x10)
		return
	}
	runtime.LockOSThread()
	mutex, _, last := kernel.NewProc("CreateMutexW").Call(0, 0, uintptr(unsafe.Pointer(wide("Local\\AnyTryRPGLauncher"))))
	if mutex == 0 {
		return
	}
	defer syscall.CloseHandle(syscall.Handle(mutex))
	if last == syscall.ERROR_ALREADY_EXISTS {
		other := ui("FindWindowW", uintptr(unsafe.Pointer(wide("AnyTryRPGLauncher"))), 0)
		if other != 0 {
			ui("ShowWindow", other, 1)
			ui("SetForegroundWindow", other)
		}
		return
	}
	var err error
	err = validateEmbedded()
	if err != nil {
		ui("MessageBoxW", 0, uintptr(unsafe.Pointer(wide(err.Error()))), uintptr(unsafe.Pointer(wide(profileName))), 0x10)
		return
	}
	initialBrand := embeddedBrand()
	initialImages, err := installBrand(appRoot, initialBrand, builtinBranding)
	if err != nil {
		ui("MessageBoxW", 0, uintptr(unsafe.Pointer(wide(err.Error()))), uintptr(unsafe.Pointer(wide(profileName))), 0x10)
		return
	}
	ui("SetProcessDPIAware")
	syscall.NewLazyDLL("comctl32.dll").NewProc("InitCommonControls").Call()
	dc := ui("GetDC", 0)
	dpi, _, _ := gdi.NewProc("GetDeviceCaps").Call(dc, 88)
	ui("ReleaseDC", 0, dc)
	if dpi > 0 {
		scale = int(dpi)
	}
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	name := wide("AnyTryRPGLauncher")
	// rsrc embeds the provided ICO as group 1. Windows picks the best size for DPI.
	largeIcon := ui("LoadImageW", instance, 1, 1, ui("GetSystemMetrics", 11), ui("GetSystemMetrics", 12), 0x8000)
	smallIcon := ui("LoadImageW", instance, 1, 1, ui("GetSystemMetrics", 49), ui("GetSystemMetrics", 50), 0x8000)
	c := class{proc: syscall.NewCallback(wndproc), instance: instance, icon: largeIcon, iconSmall: smallIcon, brush: 16, cursor: ui("LoadCursorW", 0, 32512), name: uintptr(unsafe.Pointer(name))}
	c.size = uint32(unsafe.Sizeof(c))
	if ui("RegisterClassExW", uintptr(unsafe.Pointer(&c))) == 0 {
		return
	}
	window = ui("CreateWindowExW", 0, c.name, uintptr(unsafe.Pointer(wide(initialBrand.Name+" · Launcher"))), 0x00ca0000, 0x80000000, 0x80000000, px(610), px(560), 0, 0, instance, 0)
	runtime.KeepAlive(name)
	if window == 0 {
		return
	}
	heading = control("STATIC", initialBrand.Name, 1, 24, 80, 540, 45, 0, 23, 700)
	subtitle = control("STATIC", "Przygotowywanie gry", 1, 24, 208, 540, 25, 0, 11, 400)
	profileBox = control("COMBOBOX", "", 0x00210003, 24, 250, 330, 160, 6, 11, 400)
	accounts = control("BUTTON", "Konta Prism", 0x10000, 370, 248, 190, 30, 3, 11, 400)
	play = control("BUTTON", "Uruchom / ponów", 0x10001, 24, 295, 220, 38, 1, 12, 600)
	quarantineButton = control("BUTTON", "Odłóż dodatkowe mody", 0x10000, 260, 295, 300, 38, 4, 11, 400)
	status = control("STATIC", "Sprawdzanie aktualizacji…", 0, 26, 350, 530, 90, 0, 11, 400)
	progressBar = control("msctls_progress32", "", 0x08, 26, 445, 530, 12, 0, 10, 400)
	logButton = control("BUTTON", "Otwórz log", 0x10000, 24, 475, 160, 28, 5, 10, 400)
	applyBrand(initialBrand, initialImages)
	ui("ShowWindow", window, 1)
	ui("UpdateWindow", window)
	finishUI()
	var m msg
	for {
		r := ui("GetMessageW", uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		if ui("IsDialogMessageW", window, uintptr(unsafe.Pointer(&m))) == 0 {
			ui("TranslateMessage", uintptr(unsafe.Pointer(&m)))
			ui("DispatchMessageW", uintptr(unsafe.Pointer(&m)))
		}
	}
	for _, f := range fonts {
		gdi.NewProc("DeleteObject").Call(f)
	}
}
