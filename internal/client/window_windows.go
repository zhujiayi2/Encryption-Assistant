package client

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"
)

var (
	user     = syscall.NewLazyDLL("user32.dll")
	kernel   = syscall.NewLazyDLL("kernel32.dll")
	gdi      = syscall.NewLazyDLL("gdi32.dll")
	dialogs  = syscall.NewLazyDLL("comdlg32.dll")
	shell    = syscall.NewLazyDLL("shell32.dll")
	ole      = syscall.NewLazyDLL("ole32.dll")
	comctl   = syscall.NewLazyDLL("comctl32.dll")
	procSend = user.NewProc("SendMessageW")
)

const (
	wsChild, wsVisible, wsTabStop  = 0x40000000, 0x10000000, 0x00010000
	ssNoPrefix, ssEndEllipsis      = 0x80, 0x4000
	ssPathEllipsis                 = 0x8000
	bsDefault, bsCheckbox, bsOwner = 0x1, 0x3, 0xB

	wmDestroy, wmPaint, wmClose = 0x0002, 0x000F, 0x0010
	wmSetFont, wmDrawItem       = 0x0030, 0x002B
	wmNotify                    = 0x004E
	wmCommand, wmTimer          = 0x0111, 0x0113
	wmCtlColorBtn               = 0x0135
	wmCtlColorStatic            = 0x0138
	wmDropFiles                 = 0x0233
	wmPrintClient               = 0x0318
)

func rgb(r, g, b uint32) uint32 { return r | g<<8 | b<<16 }

var (
	colourBackground  = rgb(243, 246, 251)
	colourCard        = rgb(255, 255, 255)
	colourBorder      = rgb(220, 229, 240)
	colourAccent      = rgb(37, 99, 235)
	colourHint        = rgb(237, 244, 255)
	colourAccentDown  = rgb(29, 78, 186)
	colourAccentHover = rgb(32, 83, 208)
	colourText        = rgb(31, 41, 55)
	colourMuted       = rgb(82, 98, 121)
	colourGood        = rgb(21, 128, 61)
	colourBad         = rgb(185, 28, 28)
	toneColours       = map[tone]uint32{
		toneGuide: rgb(232, 240, 254), toneBusy: rgb(234, 236, 239),
		toneSuccess: rgb(220, 245, 231), toneError: rgb(253, 228, 228),
	}
)

type winRect struct{ Left, Top, Right, Bottom int32 }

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

type paintStruct struct {
	DC                 uintptr
	Erase              int32
	Paint              winRect
	Restore, IncUpdate int32
	Reserved           [32]byte
}

type winNotify struct {
	From, ID uintptr
	Code     int32
}

type listColumn struct {
	Mask             uint32
	Format, Width    int32
	Text             *uint16
	TextMax, SubItem int32
}

type listItem struct {
	Mask                         uint32
	Index, SubItem               int32
	State, StateMask             uint32
	Text                         *uint16
	TextMax, Image               int32
	Param                        uintptr
	Indent, GroupID              int32
	Columns                      uint32
	ColumnIndexes, ColumnFormats uintptr
	Group                        int32
}

type drawItem struct {
	CtlType, CtlID, ItemID, ItemAction, ItemState uint32
	Item, DC                                      uintptr
	Rect                                          winRect
	Data                                          uintptr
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

type actCtx struct {
	Size, Flags            uint32
	Source                 *uint16
	Architecture, Language uint16
	AssemblyDirectory      *uint16
	ResourceName           uintptr
	ApplicationName        *uint16
	Module                 uintptr
}

// paint describes how a static control or button is coloured.
type paint struct {
	brush  uintptr
	colour uint32
}

type winWindow struct {
	app      *workflow
	handle   uintptr
	instance uintptr
	dpi      int32
	fonts    map[string]uintptr
	brushes  map[uint32]uintptr

	keyName, keyDetail, filesName, fileList uintptr
	files                                   []fileRow
	status, progress                        uintptr
	controls                                [buttonCount]uintptr
	icon, removeButton, controlSubclass     uintptr
	hovered                                 uintptr
	buttons                                 map[uintptr]winButton
	cards                                   []winRect
	banner                                  winRect
	bannerVisible                           bool
	dropArea                                winRect
	tone                                    tone
	painted                                 map[uintptr]paint
	texts                                   map[uintptr]string

	promptProc    uintptr
	promptClass   bool
	promptHandler func(uintptr, uint32, uintptr, uintptr) uintptr
}

type winButton struct {
	label   string
	primary bool
}

func wide(text string) *uint16 {
	value, _ := syscall.UTF16PtrFromString(text)
	return value
}

func send(handle uintptr, msg uint32, wp, lp uintptr) uintptr {
	result, _, _ := procSend.Call(handle, uintptr(msg), wp, lp)
	return result
}

// Every pointer handed to Windows is converted with uintptr(unsafe.Pointer(p))
// directly in the call's argument list. Go then keeps the memory on the heap
// and alive until the call returns. Converting anywhere else, even in a small
// helper, lets the memory move or be freed while Windows is still using it.

// at reinterprets a message parameter that carries a pointer.
func at[T any](lp *uintptr) *T { return *(**T)(unsafe.Pointer(lp)) }

func (w *winWindow) s(v int32) int32 { return v * w.dpi / 96 }

func (w *winWindow) brush(colour uint32) uintptr {
	if b, ok := w.brushes[colour]; ok {
		return b
	}
	b, _, _ := gdi.NewProc("CreateSolidBrush").Call(uintptr(colour))
	w.brushes[colour] = b
	return b
}

func (w *winWindow) font(name string, points float64, weight int) uintptr {
	key := fmt.Sprint(name, points, weight)
	if f, ok := w.fonts[key]; ok {
		return f
	}
	height := -int32(points*float64(w.dpi)/72 + 0.5)
	f, _, _ := gdi.NewProc("CreateFontW").Call(uintptr(height), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5, 0,
		uintptr(unsafe.Pointer(wide("Segoe UI"))))
	w.fonts[key] = f
	return f
}

// enableVisualStyles activates Common Controls 6 for this thread, so buttons,
// edits and the progress bar use the modern Windows look.
func enableVisualStyles() {
	file, err := os.CreateTemp("", "encryption-assistant-*.manifest")
	if err != nil {
		return
	}
	name := file.Name()
	defer os.Remove(name)
	_, err = file.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
<dependency><dependentAssembly><assemblyIdentity type="win32" name="Microsoft.Windows.Common-Controls" version="6.0.0.0" processorArchitecture="*" publicKeyToken="6595b64144ccf1df" language="*"/></dependentAssembly></dependency>
</assembly>`)
	file.Close()
	if err != nil {
		return
	}
	ctx := actCtx{Source: wide(name)}
	ctx.Size = uint32(unsafe.Sizeof(ctx))
	handle, _, _ := kernel.NewProc("CreateActCtxW").Call(uintptr(unsafe.Pointer(&ctx)))
	if handle == ^uintptr(0) {
		return
	}
	var cookie uintptr
	kernel.NewProc("ActivateActCtx").Call(handle, uintptr(unsafe.Pointer(&cookie)))
	init := struct{ Size, Classes uint32 }{8, 0x20 | 0xFF}
	comctl.NewProc("InitCommonControlsEx").Call(uintptr(unsafe.Pointer(&init)))
}

func systemDPI() int32 {
	if proc := user.NewProc("SetProcessDpiAwarenessContext"); proc.Find() == nil {
		proc.Call(^uintptr(1)) // DPI_AWARENESS_CONTEXT_SYSTEM_AWARE
	} else if proc := user.NewProc("SetProcessDPIAware"); proc.Find() == nil {
		proc.Call()
	}
	if proc := user.NewProc("GetDpiForSystem"); proc.Find() == nil {
		if dpi, _, _ := proc.Call(); dpi >= 96 {
			return int32(dpi)
		}
	}
	dc, _, _ := user.NewProc("GetDC").Call(0)
	defer user.NewProc("ReleaseDC").Call(0, dc)
	if dpi, _, _ := gdi.NewProc("GetDeviceCaps").Call(dc, 90); dpi >= 96 {
		return int32(dpi)
	}
	return 96
}

func runWindow(app *workflow) error {
	// Windows falls back to English when en-SG resources are unavailable.
	languages := []uint16{'e', 'n', '-', 'S', 'G', 0, 'e', 'n', '-', 'U', 'S', 0, 0}
	kernel.NewProc("SetThreadPreferredUILanguages").Call(8, uintptr(unsafe.Pointer(&languages[0])), 0)
	w, err := openWindow(app)
	if err != nil {
		return err
	}
	handle := w.handle
	user.NewProc("ShowWindow").Call(handle, 5)
	user.NewProc("UpdateWindow").Call(handle)
	var message winMessage
	getMessage := user.NewProc("GetMessageW")
	dialogMessage := user.NewProc("IsDialogMessageW")
	translate := user.NewProc("TranslateMessage")
	dispatch := user.NewProc("DispatchMessageW")
	for {
		result, _, err := getMessage.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0)
		switch int32(result) {
		case 0:
			return nil
		case -1:
			return fmt.Errorf("the window stopped responding: %w", err)
		}
		if handled, _, _ := dialogMessage.Call(handle, uintptr(unsafe.Pointer(&message))); handled == 0 {
			translate.Call(uintptr(unsafe.Pointer(&message)))
			dispatch.Call(uintptr(unsafe.Pointer(&message)))
		}
	}
}

// appIcons loads the program's icon, group 1 in its resources, at the sizes
// Windows uses for the title bar and the taskbar.
func appIcons(instance uintptr) (large, small uintptr) {
	load := user.NewProc("LoadImageW")
	metric := user.NewProc("GetSystemMetrics")
	cx, _, _ := metric.Call(11)  // SM_CXICON
	smx, _, _ := metric.Call(49) // SM_CXSMICON
	large, _, _ = load.Call(instance, 1, 1, cx, cx, 0)
	small, _, _ = load.Call(instance, 1, 1, smx, smx, 0)
	if large == 0 || small == 0 {
		// Built without the resource, for example in tests.
		fallback, _, _ := user.NewProc("LoadIconW").Call(0, 32512) // IDI_APPLICATION
		return fallback, fallback
	}
	return large, small
}

// openWindow creates the main window, hidden, on the calling thread.
func openWindow(app *workflow) (*winWindow, error) {
	dpi := systemDPI()
	enableVisualStyles()
	ole.NewProc("CoInitializeEx").Call(0, 0x2)
	instance, _, _ := kernel.NewProc("GetModuleHandleW").Call(0)
	cursor, _, _ := user.NewProc("LoadCursorW").Call(0, 32512)
	icon, smallIcon := appIcons(instance)
	defWindow := user.NewProc("DefWindowProcW")
	w := &winWindow{app: app, instance: instance, dpi: dpi, icon: icon, fonts: map[string]uintptr{}, brushes: map[uint32]uintptr{},
		buttons: map[uintptr]winButton{},
		painted: map[uintptr]paint{}, texts: map[uintptr]string{}}
	w.controlSubclass = syscall.NewCallback(w.controlMessage)
	callback := syscall.NewCallback(func(handle uintptr, msg uint32, wp, lp uintptr) uintptr {
		switch msg {
		case wmCommand:
			id := int(wp & 0xffff)
			if id >= 100 && id < 100+buttonCount && wp>>16 == 0 {
				app.action(id - 100)
				return 0
			}
			switch {
			case lp == w.removeButton && id == 200 && wp>>16 == 0:
				w.removeSelected()
				return 0
			}
		case wmNotify:
			note := at[winNotify](&lp)
			if note.From == w.fileList && note.Code == -101 { // LVN_ITEMCHANGED
				w.updateRemove()
			}
		case wmDropFiles:
			if paths := droppedWindows(wp); paths != nil {
				app.drop(paths)
			} else {
				app.say(toneError, fmt.Sprintf("You can drop up to %d items at a time.", maxItems))
			}
			return 0
		case wmTimer:
			app.poll()
			return 0
		case wmPaint:
			var ps paintStruct
			dc, _, _ := user.NewProc("BeginPaint").Call(handle, uintptr(unsafe.Pointer(&ps)))
			w.paint(dc)
			user.NewProc("EndPaint").Call(handle, uintptr(unsafe.Pointer(&ps)))
			return 0
		case wmPrintClient:
			w.paint(wp)
			return 0
		case wmCtlColorStatic, wmCtlColorBtn:
			if p, ok := w.painted[lp]; ok {
				gdi.NewProc("SetTextColor").Call(wp, uintptr(p.colour))
				gdi.NewProc("SetBkMode").Call(wp, 1)
				if lp == w.status || p.brush == 0 {
					return w.brush(toneColours[w.tone])
				}
				return p.brush
			}
		case wmDrawItem:
			if w.drawButton(at[drawItem](&lp)) {
				return 1
			}
		case wmClose:
			if app.busy() {
				app.say(toneBusy, "Please wait for the current task to finish, or click Cancel first.")
				return 0
			}
		case wmDestroy:
			user.NewProc("PostQuitMessage").Call(0)
			return 0
		}
		result, _, _ := defWindow.Call(handle, uintptr(msg), wp, lp)
		return result
	})
	class := winClass{Proc: callback, Instance: instance, Cursor: cursor, Icon: icon, SmallIcon: smallIcon,
		Background: w.brush(colourBackground), ClassName: wide("EncryptionAssistantWindow")}
	class.Size = uint32(unsafe.Sizeof(class))
	if atom, _, err := user.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&class))); atom == 0 {
		return nil, fmt.Errorf("could not register the window: %w", err)
	}
	const style = 0x00CA0000 // caption, system menu, minimise box
	width, height := w.s(680), w.s(656)
	frame := winRect{Right: width, Bottom: height}
	user.NewProc("AdjustWindowRectEx").Call(uintptr(unsafe.Pointer(&frame)), style, 0, 0x10)
	create := user.NewProc("CreateWindowExW")
	handle, _, err := create.Call(0x10, uintptr(unsafe.Pointer(class.ClassName)), uintptr(unsafe.Pointer(wide(appTitle))), style,
		0x80000000, 0x80000000, uintptr(frame.Right-frame.Left), uintptr(frame.Bottom-frame.Top), 0, 0, instance, 0)
	if handle == 0 {
		return nil, fmt.Errorf("could not create the window: %w", err)
	}
	w.handle = handle
	app.window = w
	shell.NewProc("DragAcceptFiles").Call(handle, 1)
	w.layout()
	app.refresh()
	user.NewProc("SetTimer").Call(handle, 1, 70, 0)
	return w, nil
}

func (w *winWindow) control(parent uintptr, class, text string, style uintptr, x, y, width, height int32, id uintptr, font uintptr, p paint) uintptr {
	c, _, _ := user.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(wide(class))), uintptr(unsafe.Pointer(wide(text))), wsChild|wsVisible|style,
		uintptr(w.s(x)), uintptr(w.s(y)), uintptr(w.s(width)), uintptr(w.s(height)), parent, id, w.instance, 0)
	send(c, wmSetFont, font, 1)
	w.painted[c] = p
	return c
}

func (w *winWindow) layout() {
	body := w.font("body", 9, 400)
	card := paint{w.brush(colourCard), colourText}
	muted := paint{w.brush(colourCard), colourMuted}
	label := func(text string, x, y, width, height int32, font uintptr, p paint, style uintptr) uintptr {
		return w.control(w.handle, "STATIC", text, ssNoPrefix|style, x, y, width, height, 0, font, p)
	}
	button := func(index int, x, y, width, height int32, background uintptr) {
		label := buttonLabels[index]
		c := w.control(w.handle, "BUTTON", label, wsTabStop|bsOwner, x, y, width, height,
			uintptr(100+index), 0, paint{background, colourText})
		w.controls[index] = c
		w.registerButton(c, label, index == buttonEncrypt)
	}
	header := paint{w.brush(colourBackground), colourText}
	label(appTitle, 72, 22, 584, 39, w.font("title", 21, 700), header, 0)

	section := func(top, height int32, heading string) {
		w.cards = append(w.cards, winRect{w.s(24), w.s(top), w.s(656), w.s(top + height)})
		label(heading, 44, top+14, 280, 22, w.font("heading", 11, 700), card, 0)
	}
	section(72, 104, keyHeading)
	w.keyName = label("", 44, 113, 302, 21, w.font("name", 10, 600), card, ssEndEllipsis)
	w.keyDetail = label("", 44, 137, 302, 20, body, muted, ssPathEllipsis)
	button(buttonChooseKey, 375, 111, 114, 34, card.brush)
	button(buttonCreateKey, 497, 111, 139, 34, card.brush)

	section(190, 310, filesHeading)
	w.filesName = label("", 44, 233, 230, 20, body, muted, 0)
	button(buttonAddFiles, 383, 211, 133, 34, card.brush)
	button(buttonAddFolder, 524, 211, 112, 34, card.brush)
	label(filesHint, 52, 259, 576, 19, body, paint{w.brush(colourHint), colourAccentDown}, 0)
	w.dropArea = winRect{w.s(44), w.s(254), w.s(636), w.s(281)}
	const listStyle = 0x00800000 | 0x8000 | 0x8 | 0x4 | 1 // border, unsortable headers, show selection, single selection, report
	w.fileList = w.control(w.handle, "SysListView32", "", wsTabStop|listStyle, 44, 288, 592, 155, 201, w.font("file", 11, 400), card)
	send(w.fileList, 0x1036, 0, 0x10000|0x20) // LVS_EX_DOUBLEBUFFER | LVS_EX_FULLROWSELECT
	for index, title := range fileHeadings {
		column := listColumn{Mask: 0x2 | 0x4, Width: w.s(120), Text: wide(title)}
		procSend.Call(w.fileList, 0x1061, uintptr(index), uintptr(unsafe.Pointer(&column))) // LVM_INSERTCOLUMNW
	}
	comctl.NewProc("SetWindowSubclass").Call(w.fileList, w.controlSubclass, 1, 0)
	w.removeButton = w.control(w.handle, "BUTTON", "Remove selected", wsTabStop|bsOwner, 502, 451, 134, 32, 200, 0, card)
	w.registerButton(w.removeButton, "Remove selected", false)
	button(buttonClear, 403, 451, 91, 32, card.brush)

	button(buttonDecrypt, 411, 516, 112, 38, header.brush)
	button(buttonEncrypt, 533, 516, 123, 38, header.brush)

	w.banner = winRect{w.s(24), w.s(572), w.s(656), w.s(632)}
	w.status = label("", 40, 582, 600, 44, w.font("status", 12, 500), paint{0, colourText}, 0)
	button(buttonCancel, 550, 582, 90, 30, 0)
	w.progress = w.control(w.handle, "msctls_progress32", "", 0, 40, 616, 600, 7, 0, 0, paint{})
}

func (w *winWindow) round(dc uintptr, r winRect, fill, border uint32, radius int32) {
	pen := uintptr(0)
	if fill == border {
		pen, _, _ = gdi.NewProc("GetStockObject").Call(8) // NULL_PEN
	} else {
		pen, _, _ = gdi.NewProc("CreatePen").Call(0, uintptr(w.s(1)), uintptr(border))
		defer gdi.NewProc("DeleteObject").Call(pen)
	}
	selectObject := gdi.NewProc("SelectObject")
	oldPen, _, _ := selectObject.Call(dc, pen)
	oldBrush, _, _ := selectObject.Call(dc, w.brush(fill))
	gdi.NewProc("RoundRect").Call(dc, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom),
		uintptr(w.s(radius)), uintptr(w.s(radius)))
	selectObject.Call(dc, oldPen)
	selectObject.Call(dc, oldBrush)
}

func (w *winWindow) paint(dc uintptr) {
	var client winRect
	user.NewProc("GetClientRect").Call(w.handle, uintptr(unsafe.Pointer(&client)))
	user.NewProc("FillRect").Call(dc, uintptr(unsafe.Pointer(&client)), w.brush(colourBackground))
	for _, card := range w.cards {
		w.round(dc, card, colourCard, colourBorder, 14)
	}
	user.NewProc("DrawIconEx").Call(dc, uintptr(w.s(24)), uintptr(w.s(25)), w.icon, uintptr(w.s(36)), uintptr(w.s(36)), 0, 0, 3)
	w.round(dc, w.dropArea, colourHint, colourHint, 6)
	if w.bannerVisible {
		colour := toneColours[w.tone]
		w.round(dc, w.banner, colour, colour, 14)
	}
}

func (w *winWindow) registerButton(control uintptr, label string, primary bool) {
	w.buttons[control] = winButton{label, primary}
	comctl.NewProc("SetWindowSubclass").Call(control, w.controlSubclass, 1, 0)
}

func (w *winWindow) controlMessage(handle uintptr, msg uint32, wp, lp, id, _ uintptr) uintptr {
	switch msg {
	case 0x0200: // WM_MOUSEMOVE
		if _, ok := w.buttons[handle]; ok && w.hovered != handle {
			previous := w.hovered
			w.hovered = handle
			if previous != 0 {
				user.NewProc("InvalidateRect").Call(previous, 0, 0)
			}
			track := struct {
				Size, Flags uint32
				Handle      uintptr
				HoverTime   uint32
			}{Flags: 2, Handle: handle} // TME_LEAVE
			track.Size = uint32(unsafe.Sizeof(track))
			user.NewProc("TrackMouseEvent").Call(uintptr(unsafe.Pointer(&track)))
			user.NewProc("InvalidateRect").Call(handle, 0, 0)
		}
	case 0x02A3: // WM_MOUSELEAVE
		if w.hovered == handle {
			w.hovered = 0
			user.NewProc("InvalidateRect").Call(handle, 0, 0)
		}
	case 0x0100: // WM_KEYDOWN
		if handle == w.fileList && wp == 0x2E { // VK_DELETE
			w.removeSelected()
			return 0
		}
	case 0x0082: // WM_NCDESTROY
		delete(w.buttons, handle)
		if w.hovered == handle {
			w.hovered = 0
		}
		comctl.NewProc("RemoveWindowSubclass").Call(handle, w.controlSubclass, id)
	}
	result, _, _ := comctl.NewProc("DefSubclassProc").Call(handle, uintptr(msg), wp, lp)
	return result
}

func (w *winWindow) drawButton(item *drawItem) bool {
	button, ok := w.buttons[item.Item]
	if !ok {
		return false
	}
	fill, border, text := colourCard, rgb(198, 211, 229), colourText
	hover, pressed := colourHint, rgb(218, 231, 254)
	if button.primary {
		fill, border, text = colourAccent, colourAccent, colourCard
		hover, pressed = colourAccentHover, colourAccentDown
	}
	switch {
	case item.ItemState&4 != 0:
		fill, border, text = rgb(234, 240, 248), colourBorder, colourMuted
	case item.ItemState&1 != 0: // pressed
		fill = pressed
	case w.hovered == item.Item:
		fill = hover
	}
	background := w.painted[item.Item].brush
	if background == 0 {
		background = w.brush(toneColours[w.tone])
	}
	user.NewProc("FillRect").Call(item.DC, uintptr(unsafe.Pointer(&item.Rect)), background)
	w.round(item.DC, item.Rect, fill, border, 14)
	gdi.NewProc("SetBkMode").Call(item.DC, 1)
	gdi.NewProc("SetTextColor").Call(item.DC, uintptr(text))
	points := 11.0
	if button.primary {
		points = 12
	}
	old, _, _ := gdi.NewProc("SelectObject").Call(item.DC, w.font("button", points, 600))
	user.NewProc("DrawTextW").Call(item.DC, uintptr(unsafe.Pointer(wide(button.label))), ^uintptr(0), uintptr(unsafe.Pointer(&item.Rect)), 0x1|0x4|0x20|0x800)
	gdi.NewProc("SelectObject").Call(item.DC, old)
	if item.ItemState&0x10 != 0 { // focused
		focus := item.Rect
		inset := w.s(3)
		focus.Left, focus.Top, focus.Right, focus.Bottom = focus.Left+inset, focus.Top+inset, focus.Right-inset, focus.Bottom-inset
		user.NewProc("DrawFocusRect").Call(item.DC, uintptr(unsafe.Pointer(&focus)))
	}
	return true
}

func (w *winWindow) setText(control uintptr, text string) {
	if w.texts[control] == text {
		return
	}
	w.texts[control] = text
	user.NewProc("SetWindowTextW").Call(control, uintptr(unsafe.Pointer(wide(text))))
}

func (w *winWindow) selectedFile() int {
	return int(int32(send(w.fileList, 0x100C, ^uintptr(0), 2))) // LVM_GETNEXTITEM, LVNI_SELECTED
}

func (w *winWindow) removeSelected() {
	if index := w.selectedFile(); index >= 0 && !w.app.busy() {
		w.app.removeItem(index)
		user.NewProc("SetFocus").Call(w.fileList)
	}
}

func (w *winWindow) updateRemove() {
	var enabled uintptr
	if !w.app.busy() && w.selectedFile() >= 0 {
		enabled = 1
	}
	user.NewProc("EnableWindow").Call(w.removeButton, enabled)
}

func (w *winWindow) renderFiles(files []fileRow) {
	selected := w.selectedFile()
	send(w.fileList, 0x000B, 0, 0) // WM_SETREDRAW
	send(w.fileList, 0x1009, 0, 0) // LVM_DELETEALLITEMS
	dc, _, _ := user.NewProc("GetDC").Call(w.fileList)
	selectObject := gdi.NewProc("SelectObject")
	old, _, _ := selectObject.Call(dc, w.font("file", 11, 400))
	extents := [...]int32{132, 82, 164, 124}
	for index, file := range files {
		for column, text := range file.cells() {
			wideText, err := syscall.UTF16FromString(text)
			if err != nil {
				continue
			}
			item := listItem{Mask: 1, Index: int32(index), SubItem: int32(column), Text: &wideText[0]}
			if column == 0 {
				procSend.Call(w.fileList, 0x104D, 0, uintptr(unsafe.Pointer(&item))) // LVM_INSERTITEMW
			} else {
				procSend.Call(w.fileList, 0x1074, uintptr(index), uintptr(unsafe.Pointer(&item))) // LVM_SETITEMTEXTW
			}
			if dc != 0 {
				var size struct{ Width, Height int32 }
				gdi.NewProc("GetTextExtentPoint32W").Call(dc, uintptr(unsafe.Pointer(&wideText[0])), uintptr(len(wideText)-1), uintptr(unsafe.Pointer(&size)))
				extents[column] = max(extents[column], (size.Width+w.s(24))*96/w.dpi+1)
			}
		}
	}
	if dc != 0 {
		selectObject.Call(dc, old)
		user.NewProc("ReleaseDC").Call(w.fileList, dc)
	}
	for column, width := range extents {
		send(w.fileList, 0x101E, uintptr(column), uintptr(w.s(width))) // LVM_SETCOLUMNWIDTH
	}
	if selected >= 0 && len(files) > 0 {
		index := uintptr(min(selected, len(files)-1))
		item := listItem{State: 3, StateMask: 3}                                 // LVIS_FOCUSED | LVIS_SELECTED
		procSend.Call(w.fileList, 0x102B, index, uintptr(unsafe.Pointer(&item))) // LVM_SETITEMSTATE
		send(w.fileList, 0x1013, index, 0)                                       // LVM_ENSUREVISIBLE
	}
	send(w.fileList, 0x000B, 1, 0)
	user.NewProc("InvalidateRect").Call(w.fileList, 0, 1)
	w.files = slices.Clone(files)
}

func (w *winWindow) renderStatus(text string, busy bool) {
	width, available := w.s(600), w.s(52)
	if busy {
		width, available = w.s(490), w.s(36)
	}
	bounds := winRect{Right: width}
	dc, _, _ := user.NewProc("GetDC").Call(w.status)
	if dc != 0 {
		selectObject := gdi.NewProc("SelectObject")
		old, _, _ := selectObject.Call(dc, w.font("status", 12, 500))
		user.NewProc("DrawTextW").Call(dc, uintptr(unsafe.Pointer(wide(text))), ^uintptr(0), uintptr(unsafe.Pointer(&bounds)), 0x400|0x10|0x800) // DT_CALCRECT | DT_WORDBREAK | DT_NOPREFIX
		selectObject.Call(dc, old)
		user.NewProc("ReleaseDC").Call(w.status, dc)
	}
	height := min(available, bounds.Bottom)
	top := w.s(576) + (available-height)/2
	user.NewProc("MoveWindow").Call(w.status, uintptr(w.s(40)), uintptr(top), uintptr(width), uintptr(height), 1)
	w.setText(w.status, text)
}

func (w *winWindow) render(v view) {
	w.setText(w.keyName, v.keyName)
	w.setText(w.keyDetail, v.keyDetail)
	w.setText(w.filesName, v.filesTitle)
	if (len(w.files) == 0) != (len(v.files) == 0) {
		control := w.controls[buttonAddFiles]
		label := v.addFilesLabel()
		w.buttons[control] = winButton{label: label}
		w.setText(control, label)
		user.NewProc("InvalidateRect").Call(control, 0, 0)
	}
	if !slices.Equal(w.files, v.files) {
		w.renderFiles(v.files)
	}
	nameColour := func(ready bool) uint32 {
		if ready {
			return colourText
		}
		return colourMuted
	}
	w.painted[w.keyName] = paint{w.brush(colourCard), nameColour(v.keyReady)}
	statusColour := colourText
	switch v.tone {
	case toneError:
		statusColour = colourBad
	case toneSuccess:
		statusColour = colourGood
	}
	w.painted[w.status] = paint{0, statusColour}
	hasStatus := v.status != "" || v.progress >= 0
	if v.tone != w.tone || hasStatus != w.bannerVisible {
		w.bannerVisible = hasStatus
		w.tone = v.tone
		user.NewProc("InvalidateRect").Call(w.handle, uintptr(unsafe.Pointer(&w.banner)), 1)
		user.NewProc("InvalidateRect").Call(w.controls[buttonCancel], 0, 1)
	}
	w.renderStatus(v.status, v.progress >= 0)
	w.updateRemove()
	for _, c := range []uintptr{w.keyName, w.filesName, w.status} {
		user.NewProc("InvalidateRect").Call(c, 0, 1)
	}
	for i, control := range w.controls {
		var on uintptr
		if v.enabled[i] {
			on = 1
		}
		user.NewProc("EnableWindow").Call(control, on)
	}
	show := uintptr(0)
	if v.progress >= 0 {
		show = 5
		send(w.progress, 0x0402, uintptr(v.progress), 0) // PBM_SETPOS
	}
	user.NewProc("ShowWindow").Call(w.controls[buttonCancel], show)
	user.NewProc("ShowWindow").Call(w.progress, show)
}

func (w *winWindow) fileDialog(title, dir, name string, save, multiple bool) []string {
	buffer := make([]uint16, 65536)
	initial, _ := syscall.UTF16FromString(name)
	copy(buffer, initial)
	options := openFileName{
		Owner: w.handle, File: &buffer[0], MaxFile: uint32(len(buffer)),
		Title: wide(title), Flags: 0x80000 | 0x800 | 0x8,
	}
	if dir != "" {
		options.InitialDir = wide(dir)
	}
	if ext := filepath.Ext(name); save && len(ext) > 1 {
		// Name the file type so that Windows keeps the extension, even when
		// Explorer hides extensions and the person retypes the name.
		label := fmt.Sprintf("%s file (*%s)", strings.ToUpper(ext[1:]), ext) + "\x00*" + ext + "\x00" + "All files (*.*)" + "\x00*.*\x00\x00"
		filter := utf16.Encode([]rune(label))
		options.Filter = &filter[0]
		options.FilterIndex = 1
		options.DefaultExtension = wide(ext[1:])
	}
	options.Size = uint32(unsafe.Sizeof(options))
	proc := "GetOpenFileNameW"
	if save {
		proc = "GetSaveFileNameW"
	} else {
		options.Flags |= 0x1000
		if multiple {
			options.Flags |= 0x200
		}
	}
	if ok, _, _ := dialogs.NewProc(proc).Call(uintptr(unsafe.Pointer(&options))); ok == 0 {
		return nil
	}
	// With several files the buffer holds the folder, then each name, each
	// ending in NUL, then an extra NUL.
	var parts []string
	for start, i := 0, 0; i < len(buffer); i++ {
		if buffer[i] == 0 {
			if i == start {
				break
			}
			parts = append(parts, syscall.UTF16ToString(buffer[start:i]))
			start = i + 1
		}
	}
	if len(parts) <= 1 {
		return parts
	}
	paths := make([]string, 0, len(parts)-1)
	for _, file := range parts[1:] {
		paths = append(paths, filepath.Join(parts[0], file))
	}
	return paths
}

func (w *winWindow) pickKey(title string) string {
	if paths := w.fileDialog(title, "", "", false, false); len(paths) == 1 {
		return paths[0]
	}
	return ""
}

func (w *winWindow) pickFiles(title string) []string { return w.fileDialog(title, "", "", false, true) }

func (w *winWindow) save(title, dir, name string) string {
	if paths := w.fileDialog(title, dir, name, true, false); len(paths) == 1 {
		return paths[0]
	}
	return ""
}

type guid struct {
	A    uint32
	B, C uint16
	D    [8]byte
}

var (
	clsidFileOpenDialog = guid{0xDC1C5A9C, 0xE88A, 0x4DDE, [8]byte{0xA5, 0xA1, 0x60, 0xF8, 0x2A, 0x20, 0xAE, 0xF7}}
	iidFileOpenDialog   = guid{0xD57C7288, 0xD4AD, 0x4768, [8]byte{0xBE, 0x02, 0x9D, 0x96, 0x95, 0x32, 0xD9, 0x60}}
	iidShellItem        = guid{0x43826D1E, 0xE718, 0x42EE, [8]byte{0xBC, 0x55, 0xA1, 0xE2, 0x61, 0xC3, 0x7B, 0xFE}}
)

// com calls method index of a COM object. Like syscall's Proc.Call, it must
// be given pointers converted with uintptr(unsafe.Pointer(p)) directly in
// its argument list, so that they are kept on the heap and alive for the call.
//
//go:uintptrescapes
func com(object uintptr, index int, args ...uintptr) uintptr {
	// A COM object starts with a pointer to its table of methods.
	instance := at[struct{ methods *[32]uintptr }](&object)
	result, _, _ := syscall.SyscallN(instance.methods[index], append([]uintptr{object}, args...)...)
	return result
}

// pickFolder uses the modern Explorer folder picker.
func (w *winWindow) pickFolder(title, start string) string {
	var dialog uintptr
	if hr, _, _ := ole.NewProc("CoCreateInstance").Call(uintptr(unsafe.Pointer(&clsidFileOpenDialog)), 0, 1, uintptr(unsafe.Pointer(&iidFileOpenDialog)), uintptr(unsafe.Pointer(&dialog))); hr != 0 || dialog == 0 {
		return ""
	}
	defer com(dialog, 2) // Release
	var options uint32
	com(dialog, 10, uintptr(unsafe.Pointer(&options)))              // GetOptions
	com(dialog, 9, uintptr(options|0x20|0x40))                      // SetOptions: pick folders, file system only
	com(dialog, 17, uintptr(unsafe.Pointer(wide(title))))           // SetTitle
	com(dialog, 18, uintptr(unsafe.Pointer(wide("Select folder")))) // SetOkButtonLabel
	if start != "" {
		var folder uintptr
		if hr, _, _ := shell.NewProc("SHCreateItemFromParsingName").Call(uintptr(unsafe.Pointer(wide(start))), 0, uintptr(unsafe.Pointer(&iidShellItem)), uintptr(unsafe.Pointer(&folder))); hr == 0 && folder != 0 {
			com(dialog, 12, folder) // SetFolder
			com(folder, 2)
		}
	}
	if com(dialog, 3, w.handle) != 0 { // Show; non-zero means cancelled or failed
		return ""
	}
	var item uintptr
	if com(dialog, 20, uintptr(unsafe.Pointer(&item))) != 0 || item == 0 { // GetResult
		return ""
	}
	defer com(item, 2)
	var name *uint16
	if com(item, 5, 0x80058000, uintptr(unsafe.Pointer(&name))) != 0 || name == nil { // GetDisplayName(SIGDN_FILESYSPATH)
		return ""
	}
	defer ole.NewProc("CoTaskMemFree").Call(uintptr(unsafe.Pointer(name)))
	length := 0
	for p := unsafe.Pointer(name); *(*uint16)(p) != 0; p = unsafe.Add(p, 2) {
		length++
	}
	return syscall.UTF16ToString(unsafe.Slice(name, length))
}

// promptLayout describes one passphrase dialog.
type promptLayout struct {
	title, heading, message string
	warn                    bool
	fields                  []string
	rules                   bool
	accept                  string
}

func (w *winWindow) unlock(keyName string, retry bool) ([]byte, error) {
	return w.prompt(promptLayout{
		title: "Unlock key", heading: "Unlock your key", message: unlockMessage(keyName, retry), warn: retry,
		fields: []string{"Passphrase"}, accept: "Unlock",
	})
}

func (w *winWindow) create() ([]byte, error) {
	return w.prompt(promptLayout{
		title: "Create a passphrase", heading: "Protect your new key", message: createIntro,
		fields: []string{"Passphrase", "Type it again to confirm"}, rules: true, accept: "Create key",
	})
}

func readEdit(edit uintptr) []byte {
	length, _, _ := user.NewProc("GetWindowTextLengthW").Call(edit)
	if length == 0 || length > 1024 {
		return nil
	}
	value := make([]uint16, length+1)
	defer clear(value)
	user.NewProc("GetWindowTextW").Call(edit, uintptr(unsafe.Pointer(&value[0])), length+1)
	runes := utf16.Decode(value[:length])
	defer clear(runes)
	out := make([]byte, 0, len(runes)*3)
	for _, r := range runes {
		out = utf8.AppendRune(out, r)
	}
	return out
}

func (w *winWindow) prompt(layout promptLayout) ([]byte, error) {
	className := wide("EncryptionAssistantPassphrase")
	var accepted, finished bool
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
	if !w.promptClass {
		// The class is registered once and kept. Unregistering it would make
		// Windows delete its background brush, so it gets a brush of its own.
		background, _, _ := gdi.NewProc("CreateSolidBrush").Call(uintptr(colourCard))
		class := winClass{Proc: w.promptProc, Instance: w.instance, Background: background, ClassName: className}
		class.Size = uint32(unsafe.Sizeof(class))
		if atom, _, err := user.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&class))); atom == 0 {
			return nil, fmt.Errorf("could not open the passphrase window: %w", err)
		}
		w.promptClass = true
	}

	// Lay the dialog out top to bottom, in 96-dpi units.
	const width = 440
	y := int32(20)
	type placed struct {
		class, text string
		style       uintptr
		x, y, w, h  int32
		id          uintptr
		font        string
	}
	var items []placed
	items = append(items, placed{"STATIC", layout.heading, ssNoPrefix, 22, y, width - 44, 24, 0, "name"})
	y += 30
	items = append(items, placed{"STATIC", layout.message, ssNoPrefix, 22, y, width - 44, 50, 0, "body"})
	messageIndex := len(items) - 1
	y += 56
	var editIndexes []int
	for i, field := range layout.fields {
		items = append(items, placed{"STATIC", field, ssNoPrefix, 22, y, width - 44, 18, 0, "body"})
		items = append(items, placed{"EDIT", "", wsTabStop | 0x20 | 0x80, 22, y + 20, width - 44, 28, uintptr(10 + i), "body"})
		editIndexes = append(editIndexes, len(items)-1)
		y += 58
	}
	var ruleIndexes []int
	if layout.rules {
		items = append(items, placed{"STATIC", "Your passphrase needs:", ssNoPrefix, 22, y, width - 44, 18, 0, "bold"})
		y += 22
		rules, _ := passphraseStatus(nil, nil)
		for range rules {
			items = append(items, placed{"STATIC", "", ssNoPrefix, 30, y, width - 52, 20, 0, "body"})
			ruleIndexes = append(ruleIndexes, len(items)-1)
			y += 21
		}
		y += 6
	}
	items = append(items, placed{"BUTTON", "Show passphrase", wsTabStop | bsCheckbox, 22, y, 200, 22, 30, "body"})
	y += 38
	items = append(items, placed{"BUTTON", "Cancel", wsTabStop, width - 22 - 96 - 8 - 110, y, 96, 32, 2, "body"})
	items = append(items, placed{"BUTTON", layout.accept, wsTabStop | bsDefault, width - 22 - 110, y, 110, 32, 1, "body"})
	height := y + 32 + 20

	style := uintptr(0x80C80000) // popup, caption, system menu
	frame := winRect{Right: w.s(width), Bottom: w.s(height)}
	user.NewProc("AdjustWindowRectEx").Call(uintptr(unsafe.Pointer(&frame)), style, 0, 0x1)
	var owner winRect
	user.NewProc("GetWindowRect").Call(w.handle, uintptr(unsafe.Pointer(&owner)))
	fw, fh := frame.Right-frame.Left, frame.Bottom-frame.Top
	x0, y0 := owner.Left+(owner.Right-owner.Left-fw)/2, owner.Top+(owner.Bottom-owner.Top-fh)/3
	create := user.NewProc("CreateWindowExW")
	dialog, _, err := create.Call(0x1, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(wide(layout.title))), style,
		uintptr(x0), uintptr(y0), uintptr(fw), uintptr(fh), w.handle, 0, w.instance, 0)
	if dialog == 0 {
		return nil, fmt.Errorf("could not open the passphrase window: %w", err)
	}
	defer func() {
		if !finished {
			destroy.Call(dialog)
		}
	}()
	fonts := map[string]uintptr{"name": w.font("name", 11, 600), "body": w.font("body", 9, 400), "bold": w.font("bold", 9, 600)}
	handles := make([]uintptr, len(items))
	for i, it := range items {
		p := paint{w.brush(colourCard), colourText}
		if i == messageIndex {
			p.colour = colourMuted
			if layout.warn {
				p.colour = colourBad
			}
		}
		exStyle := uintptr(0)
		if it.class == "EDIT" {
			exStyle = 0x200
		}
		handles[i], _, _ = create.Call(exStyle, uintptr(unsafe.Pointer(wide(it.class))), uintptr(unsafe.Pointer(wide(it.text))), wsChild|wsVisible|it.style,
			uintptr(w.s(it.x)), uintptr(w.s(it.y)), uintptr(w.s(it.w)), uintptr(w.s(it.h)), dialog, it.id, w.instance, 0)
		send(handles[i], wmSetFont, fonts[it.font], 1)
		w.painted[handles[i]] = p
	}
	defer func() {
		for _, h := range handles {
			delete(w.painted, h)
		}
	}()
	edits := make([]uintptr, len(editIndexes))
	for i, index := range editIndexes {
		edits[i] = handles[index]
		send(edits[i], 0x00C5, 1024, 0) // EM_LIMITTEXT
	}
	ok := handles[len(handles)-1]
	ruleMet := make([]bool, len(ruleIndexes))
	valid := false
	update := func() {
		values := make([][]byte, len(edits))
		for i, e := range edits {
			values[i] = readEdit(e)
		}
		defer func() {
			for _, v := range values {
				clear(v)
			}
		}()
		if layout.rules {
			rules, good := passphraseStatus(values[0], values[1])
			valid = good
			for i, rule := range rules {
				mark := "○  "
				if rule.Met {
					mark = "√  "
				}
				ruleMet[i] = rule.Met
				colour := colourMuted
				if rule.Met {
					colour = colourGood
				}
				h := handles[ruleIndexes[i]]
				w.painted[h] = paint{w.brush(colourCard), colour}
				user.NewProc("SetWindowTextW").Call(h, uintptr(unsafe.Pointer(wide(mark+rule.Label))))
				user.NewProc("InvalidateRect").Call(h, 0, 1)
			}
		} else {
			valid = len(values[0]) > 0
		}
		var on uintptr
		if valid {
			on = 1
		}
		user.NewProc("EnableWindow").Call(ok, on)
	}
	w.promptHandler = func(handle uintptr, msg uint32, wp, lp uintptr) uintptr {
		switch msg {
		case wmCommand:
			switch {
			case wp>>16 == 0x0300: // EN_CHANGE
				update()
				return 0
			case wp&0xffff == 30: // Show passphrase
				checked := send(lp, 0x00F0, 0, 0) == 1 // BM_GETCHECK
				char := uintptr(0x25CF)
				if checked {
					char = 0
				}
				for _, e := range edits {
					send(e, 0x00CC, char, 0) // EM_SETPASSWORDCHAR
					user.NewProc("InvalidateRect").Call(e, 0, 1)
				}
				return 0
			case wp&0xffff == 1:
				if !valid {
					return 0
				}
				secret = readEdit(edits[0])
				accepted = true
				destroy.Call(handle)
				return 0
			case wp&0xffff == 2:
				destroy.Call(handle)
				return 0
			}
		case wmCtlColorStatic, wmCtlColorBtn:
			if p, ok := w.painted[lp]; ok {
				gdi.NewProc("SetTextColor").Call(wp, uintptr(p.colour))
				gdi.NewProc("SetBkMode").Call(wp, 1)
				return p.brush
			}
		case wmDestroy:
			for _, e := range edits {
				user.NewProc("SetWindowTextW").Call(e, uintptr(unsafe.Pointer(wide(""))))
			}
			finished = true
			return 0
		}
		result, _, _ := defWindow.Call(handle, uintptr(msg), wp, lp)
		return result
	}
	defer func() { w.promptHandler = nil }()
	update()
	enable := user.NewProc("EnableWindow")
	enable.Call(w.handle, 0)
	defer func() {
		enable.Call(w.handle, 1)
		user.NewProc("SetActiveWindow").Call(w.handle)
	}()
	user.NewProc("ShowWindow").Call(dialog, 5)
	user.NewProc("SetFocus").Call(edits[0])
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
			return nil, fmt.Errorf("the passphrase window stopped responding: %w", err)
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
	if count < 1 || count > maxItems {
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

func (w *winWindow) confirmZip() bool {
	const yesNoDefaultNo = 0x104
	const yes = 6
	result, _, _ := user.NewProc("MessageBoxW").Call(w.handle,
		uintptr(unsafe.Pointer(wide(zipQuestion))), uintptr(unsafe.Pointer(wide(zipTitle))), yesNoDefaultNo)
	return result == yes
}
