package client

import (
	"fmt"
	"syscall"
	"unsafe"
)

var (
	user    = syscall.NewLazyDLL("user32.dll")
	kernel  = syscall.NewLazyDLL("kernel32.dll")
	dialogs = syscall.NewLazyDLL("comdlg32.dll")
)

type winClass struct {
	Size, Style                        uint32
	Proc                               uintptr
	ClassExtra, WindowExtra            int32
	Instance, Icon, Cursor, Background uintptr
	MenuName, ClassName                *uint16
	SmallIcon                          uintptr
}

type winMessage struct {
	Window         uintptr
	Message        uint32
	WParam, LParam uintptr
	Time           uint32
	X, Y           int32
	Private        uint32
}

type openFileName struct {
	Size                         uint32
	Owner, Instance              uintptr
	Filter, CustomFilter         *uint16
	MaxCustomFilter, FilterIndex uint32
	File                         *uint16
	MaxFile                      uint32
	FileTitle                    *uint16
	MaxFileTitle                 uint32
	InitialDir, Title            *uint16
	Flags                        uint32
	FileOffset, FileExtension    uint16
	DefaultExtension             *uint16
	CustomData, Hook             uintptr
	TemplateName                 *uint16
	Reserved                     uintptr
	ReservedFlags, ExtendedFlags uint32
}

type winWindow struct {
	handle, label uintptr
	controls      []uintptr
}

func wide(text string) *uint16 {
	value, _ := syscall.UTF16PtrFromString(text)
	return value
}

func ptr[T any](p *T) uintptr { return uintptr(unsafe.Pointer(p)) }

func runWindow(app *workflow) error {
	instance, _, _ := kernel.NewProc("GetModuleHandleW").Call(0)
	cursor, _, _ := user.NewProc("LoadCursorW").Call(0, 32512)
	defWindow := user.NewProc("DefWindowProcW")
	w := &winWindow{}
	callback := syscall.NewCallback(func(handle uintptr, msg uint32, wp, lp uintptr) uintptr {
		switch msg {
		case 0x0111: // WM_COMMAND
			id := int(wp & 0xffff)
			if id >= 100 && id < 100+len(buttons) {
				app.action(id - 100)
				return 0
			}
		case 0x0113: // WM_TIMER
			app.poll()
		case 0x0010: // WM_CLOSE
			if app.done != nil {
				return 0
			}
		case 0x0002: // WM_DESTROY
			user.NewProc("PostQuitMessage").Call(0)
			return 0
		}
		result, _, _ := defWindow.Call(handle, uintptr(msg), wp, lp)
		return result
	})
	class := winClass{Proc: callback, Instance: instance, Cursor: cursor, Background: 16, ClassName: wide("EncryptionAssistantWindow")}
	class.Size = uint32(unsafe.Sizeof(class))
	if atom, _, err := user.NewProc("RegisterClassExW").Call(ptr(&class)); atom == 0 {
		return fmt.Errorf("注册窗口失败: %w", err)
	}
	create := user.NewProc("CreateWindowExW")
	handle, _, err := create.Call(0, ptr(class.ClassName), ptr(wide(title)), 0x00CA0000,
		0x80000000, 0x80000000, 540, 332, 0, 0, instance, 0)
	if handle == 0 {
		return fmt.Errorf("创建窗口失败: %w", err)
	}
	w.handle = handle
	app.window = w
	font, _, _ := syscall.NewLazyDLL("gdi32.dll").NewProc("GetStockObject").Call(17)
	add := func(kind, text string, y, height, style, id uintptr) uintptr {
		control, _, _ := create.Call(0, ptr(wide(kind)), ptr(wide(text)), 0x50000000|style,
			24, y, 475, height, handle, id, instance, 0)
		user.NewProc("SendMessageW").Call(control, 0x0030, font, 1)
		return control
	}
	add("STATIC", "AES-256-GCM · 本地文件加密", 18, 24, 0, 0)
	for i, name := range buttons {
		w.controls = append(w.controls, add("BUTTON", name, uintptr(53+i*42), 34, 0x10000, uintptr(100+i)))
	}
	w.label = add("STATIC", "请选择或生成密钥。", 228, 55, 0, 0)
	user.NewProc("SetTimer").Call(handle, 1, 70, 0)
	user.NewProc("ShowWindow").Call(handle, 5)
	var message winMessage
	getMessage := user.NewProc("GetMessageW")
	translate := user.NewProc("TranslateMessage")
	dispatch := user.NewProc("DispatchMessageW")
	for {
		result, _, err := getMessage.Call(ptr(&message), 0, 0, 0)
		switch int32(result) {
		case 0:
			return nil
		case -1:
			return fmt.Errorf("消息循环失败: %w", err)
		}
		translate.Call(ptr(&message))
		dispatch.Call(ptr(&message))
	}
}

func (w *winWindow) choose(title, name string, save bool) string {
	buffer := make([]uint16, 32768)
	initial, _ := syscall.UTF16FromString(name)
	copy(buffer, initial)
	options := openFileName{
		Owner: w.handle, File: &buffer[0], MaxFile: uint32(len(buffer)),
		Title: wide(title), Flags: 0x80000 | 0x800 | 0x8,
	}
	options.Size = uint32(unsafe.Sizeof(options))
	proc := "GetOpenFileNameW"
	if save {
		proc = "GetSaveFileNameW"
	} else {
		options.Flags |= 0x1000
	}
	if ok, _, _ := dialogs.NewProc(proc).Call(ptr(&options)); ok == 0 {
		return ""
	}
	return syscall.UTF16ToString(buffer)
}

func (w *winWindow) pick(title string) string       { return w.choose(title, "", false) }
func (w *winWindow) save(title, name string) string { return w.choose(title, name, true) }
func (w *winWindow) status(text string) {
	user.NewProc("SetWindowTextW").Call(w.label, ptr(wide(text)))
}
func (w *winWindow) enableControls(enabled bool) {
	var value uintptr
	if enabled {
		value = 1
	}
	for _, control := range w.controls {
		user.NewProc("EnableWindow").Call(control, value)
	}
}
