package client

import (
	"context"
	"fmt"
	"syscall"
	"unsafe"
)

var (
	user    = syscall.NewLazyDLL("user32.dll")
	kernel  = syscall.NewLazyDLL("kernel32.dll")
	dialogs = syscall.NewLazyDLL("comdlg32.dll")
	shell   = syscall.NewLazyDLL("shell32.dll")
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
	promptProc    uintptr
	promptHandler func(uintptr, uint32, uintptr, uintptr) uintptr
}

func wide(text string) *uint16 {
	value, _ := syscall.UTF16PtrFromString(text)
	return value
}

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
		case 0x0233: // WM_DROPFILES
			app.drop(droppedWindows(wp))
			return 0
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
	if atom, _, err := user.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&class))); atom == 0 {
		return fmt.Errorf("注册窗口失败: %w", err)
	}
	create := user.NewProc("CreateWindowExW")
	handle, _, err := create.Call(0, uintptr(unsafe.Pointer(class.ClassName)), uintptr(unsafe.Pointer(wide(title))), 0x00CA0000,
		0x80000000, 0x80000000, 540, 374, 0, 0, instance, 0)
	if handle == 0 {
		return fmt.Errorf("创建窗口失败: %w", err)
	}
	w.handle = handle
	app.window = w
	shell.NewProc("DragAcceptFiles").Call(handle, 1)
	font, _, _ := syscall.NewLazyDLL("gdi32.dll").NewProc("GetStockObject").Call(17)
	add := func(kind, text string, y, height, style, id uintptr) uintptr {
		control, _, _ := create.Call(0, uintptr(unsafe.Pointer(wide(kind))), uintptr(unsafe.Pointer(wide(text))), 0x50000000|style,
			24, y, 475, height, handle, id, instance, 0)
		user.NewProc("SendMessageW").Call(control, 0x0030, font, 1)
		return control
	}
	add("STATIC", "AES-256-GCM · 本地文件加密", 18, 24, 0, 0)
	for i, name := range buttons {
		w.controls = append(w.controls, add("BUTTON", name, uintptr(53+i*42), 34, 0x10000, uintptr(100+i)))
	}
	w.label = add("STATIC", "选择或生成密钥，也可将文件拖入窗口。", 270, 55, 0, 0)
	w.enableControls(true)
	user.NewProc("SetTimer").Call(handle, 1, 70, 0)
	user.NewProc("ShowWindow").Call(handle, 5)
	var message winMessage
	getMessage := user.NewProc("GetMessageW")
	translate := user.NewProc("TranslateMessage")
	dispatch := user.NewProc("DispatchMessageW")
	for {
		result, _, err := getMessage.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0)
		switch int32(result) {
		case 0:
			return nil
		case -1:
			return fmt.Errorf("消息循环失败: %w", err)
		}
		translate.Call(uintptr(unsafe.Pointer(&message)))
		dispatch.Call(uintptr(unsafe.Pointer(&message)))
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
	if ok, _, _ := dialogs.NewProc(proc).Call(uintptr(unsafe.Pointer(&options))); ok == 0 {
		return ""
	}
	return syscall.UTF16ToString(buffer)
}

func (w *winWindow) pick(title string) string       { return w.choose(title, "", false) }
func (w *winWindow) save(title, name string) string { return w.choose(title, name, true) }
func (w *winWindow) status(text string) {
	user.NewProc("SetWindowTextW").Call(w.label, uintptr(unsafe.Pointer(wide(text))))
}
func (w *winWindow) enableControls(enabled bool) {
	for index, control := range w.controls {
		var value uintptr
		if enabled != (index == cancelButton) {
			value = 1
		}
		user.NewProc("EnableWindow").Call(control, value)
	}
}

func (w *winWindow) secret(title string) ([]byte, error) {
	instance, _, _ := kernel.NewProc("GetModuleHandleW").Call(0)
	className := wide("EncryptionAssistantPassphrase")
	var accepted, finished bool
	var edit uintptr
	var secret []byte
	defWindow := user.NewProc("DefWindowProcW")
	destroy := user.NewProc("DestroyWindow")
	if w.promptProc == 0 {
		w.promptProc = syscall.NewCallback(func(handle uintptr, msg uint32, wp, lp uintptr) uintptr {
			if w.promptHandler != nil {
				return w.promptHandler(handle, msg, wp, lp)
			}
			result, _, _ := defWindow.Call(handle, uintptr(msg), wp, lp)
			return result
		})
	}
	w.promptHandler = func(handle uintptr, msg uint32, wp, lp uintptr) uintptr {
		switch msg {
		case 0x0111: // WM_COMMAND
			switch wp & 0xffff {
			case 1:
				getLength := user.NewProc("GetWindowTextLengthW")
				length, _, _ := getLength.Call(edit)
				if length > 1024 {
					return 0
				}
				value := make([]uint16, length+1)
				user.NewProc("GetWindowTextW").Call(edit, uintptr(unsafe.Pointer(&value[0])), length+1)
				secret = []byte(syscall.UTF16ToString(value))
				clear(value)
				user.NewProc("SetWindowTextW").Call(edit, uintptr(unsafe.Pointer(wide(""))))
				accepted = true
				destroy.Call(handle)
				return 0
			case 2:
				destroy.Call(handle)
				return 0
			}
		case 0x0002: // WM_DESTROY
			finished = true
			return 0
		}
		result, _, _ := defWindow.Call(handle, uintptr(msg), wp, lp)
		return result
	}
	defer func() { w.promptHandler = nil }()
	class := winClass{Proc: w.promptProc, Instance: instance, Background: 16, ClassName: className}
	class.Size = uint32(unsafe.Sizeof(class))
	if atom, _, err := user.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&class))); atom == 0 {
		return nil, fmt.Errorf("注册口令窗口失败: %w", err)
	}
	defer user.NewProc("UnregisterClassW").Call(uintptr(unsafe.Pointer(className)), instance)
	create := user.NewProc("CreateWindowExW")
	dialog, _, err := create.Call(0x00010000, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(wide(title))),
		0x00C80000, 0x80000000, 0x80000000, 410, 145, w.handle, 0, instance, 0)
	if dialog == 0 {
		return nil, fmt.Errorf("创建口令窗口失败: %w", err)
	}
	defer func() {
		if !finished {
			destroy.Call(dialog)
		}
	}()
	edit, _, err = create.Call(0x200, uintptr(unsafe.Pointer(wide("EDIT"))), 0,
		0x500100A0, 18, 14, 357, 26, dialog, 10, instance, 0)
	if edit == 0 {
		return nil, fmt.Errorf("无法创建口令输入框: %w", err)
	}
	user.NewProc("SendMessageW").Call(edit, 0x00C5, 1024, 0)
	for i, label := range []string{"确定", "取消"} {
		create.Call(0, uintptr(unsafe.Pointer(wide("BUTTON"))), uintptr(unsafe.Pointer(wide(label))),
			0x50010000|uintptr(1-i), uintptr(182+i*99), 56, 94, 29, dialog, uintptr(i+1), instance, 0)
	}
	enable := user.NewProc("EnableWindow")
	enable.Call(w.handle, 0)
	defer func() {
		enable.Call(w.handle, 1)
		user.NewProc("SetActiveWindow").Call(w.handle)
	}()
	user.NewProc("ShowWindow").Call(dialog, 5)
	user.NewProc("SetFocus").Call(edit)
	getMessage := user.NewProc("GetMessageW")
	dialogMessage := user.NewProc("IsDialogMessageW")
	translate := user.NewProc("TranslateMessage")
	dispatch := user.NewProc("DispatchMessageW")
	var message winMessage
	for !finished {
		result, _, err := getMessage.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0)
		switch int32(result) {
		case 0:
			user.NewProc("PostQuitMessage").Call(message.WParam)
			return nil, context.Canceled
		case -1:
			return nil, fmt.Errorf("口令消息循环失败: %w", err)
		}
		if handled, _, _ := dialogMessage.Call(dialog, uintptr(unsafe.Pointer(&message))); handled == 0 {
			translate.Call(uintptr(unsafe.Pointer(&message)))
			dispatch.Call(uintptr(unsafe.Pointer(&message)))
		}
	}
	if !accepted {
		return nil, context.Canceled
	}
	return secret, nil
}

func droppedWindows(drop uintptr) []string {
	defer shell.NewProc("DragFinish").Call(drop)
	query := shell.NewProc("DragQueryFileW")
	count, _, _ := query.Call(drop, 0xffffffff, 0, 0)
	if count < 1 || count > 32 {
		return nil
	}
	paths := make([]string, 0, count)
	for index := uintptr(0); index < count; index++ {
		size, _, _ := query.Call(drop, index, 0, 0)
		if size == 0 || size > 32767 {
			return nil
		}
		value := make([]uint16, size+1)
		read, _, _ := query.Call(drop, index, uintptr(unsafe.Pointer(&value[0])), size+1)
		if read != size {
			return nil
		}
		paths = append(paths, syscall.UTF16ToString(value))
	}
	return paths
}
