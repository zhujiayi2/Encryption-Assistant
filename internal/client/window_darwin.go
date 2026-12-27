package client

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

func init() {
	// AppKit requires the process's initial thread.
	runtime.LockOSThread()
}

type macWindow struct {
	app                                     *workflow
	keyName, keyDetail, filesName, fileList objc.ID
	fileTable, removeButton, naming         objc.ID
	fileColumns                             [len(fileHeadings)]objc.ID
	files                                   []fileRow
	status, banner, progress                objc.ID
	controls                                [buttonCount]objc.ID
}

type point struct{ X, Y float64 }
type dimensions struct{ Width, Height float64 }
type rect struct {
	Origin point
	Size   dimensions
}

func frame(x, y, w, h float64) rect { return rect{point{x, y}, dimensions{w, h}} }

func selector(name string) objc.SEL { return objc.RegisterName(name) }
func send(obj objc.ID, name string, args ...any) objc.ID {
	return obj.Send(selector(name), args...)
}
func class(name string) objc.ID { return objc.ID(objc.GetClass(name)) }
func ns(text string) objc.ID {
	return send(class("NSString"), "stringWithUTF8String:", text)
}
func colour(name string) objc.ID { return send(class("NSColor"), name) }
func tint(name string, alpha float64) objc.ID {
	return send(colour(name), "colorWithAlphaComponent:", alpha)
}
func systemFont(size, weight float64) objc.ID {
	return send(class("NSFont"), "systemFontOfSize:weight:", size, weight)
}

var (
	flippedView objc.Class
	// passphraseChanged is called by the text field delegate while a
	// passphrase dialog is open.
	passphraseChanged func()
	fieldDelegate     objc.ID
)

func registerClasses(app *workflow) error {
	var err error
	// A top-down coordinate system that also accepts dropped files.
	flippedView, err = objc.RegisterClass("EAFlippedView", objc.GetClass("NSView"), nil, nil, []objc.MethodDef{
		{Cmd: selector("isFlipped"), Fn: func(_ objc.ID, _ objc.SEL) bool { return true }},
		{Cmd: selector("draggingEntered:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) uint64 {
			if app.busy() {
				return 0
			}
			return 1
		}},
		{Cmd: selector("performDragOperation:"), Fn: func(_ objc.ID, _ objc.SEL, sender objc.ID) bool {
			board := send(sender, "draggingPasteboard")
			types := send(class("NSArray"), "arrayWithObject:", class("NSURL"))
			list := send(board, "readObjectsForClasses:options:", types, objc.ID(0))
			count := int(send(list, "count"))
			if count < 1 || count > maxItems {
				app.say(toneError, fmt.Sprintf("You can drop up to %d items at a time.", maxItems))
				return false
			}
			paths := make([]string, 0, count)
			for i := 0; i < count; i++ {
				item := send(list, "objectAtIndex:", i)
				if !objc.Send[bool](item, selector("isFileURL")) {
					return false
				}
				paths = append(paths, objc.Send[string](send(item, "path"), selector("UTF8String")))
			}
			return app.drop(paths)
		}},
	})
	return err
}

func registerPassphraseDelegate() error {
	if fieldDelegate != 0 {
		return nil
	}
	delegate, err := objc.RegisterClass("EAPassphraseDelegate", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
		{Cmd: selector("controlTextDidChange:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) {
			if passphraseChanged != nil {
				passphraseChanged()
			}
		}},
	})
	if err != nil {
		return err
	}
	fieldDelegate = send(objc.ID(delegate), "new")
	return nil
}

func newView(width, height float64) objc.ID {
	return send(send(objc.ID(flippedView), "alloc"), "initWithFrame:", frame(0, 0, width, height))
}

func addLabel(parent objc.ID, text string, f rect, font, textColour objc.ID, wrap bool) objc.ID {
	var label objc.ID
	if wrap {
		label = send(class("NSTextField"), "wrappingLabelWithString:", ns(text))
	} else {
		label = send(class("NSTextField"), "labelWithString:", ns(text))
		send(label, "setLineBreakMode:", 5) // truncate in the middle
	}
	send(label, "setFrame:", f)
	send(label, "setFont:", font)
	send(label, "setTextColor:", textColour)
	send(parent, "addSubview:", label)
	return label
}

func addBox(parent objc.ID, f rect, fill, border objc.ID) objc.ID {
	box := send(send(class("NSBox"), "alloc"), "initWithFrame:", f)
	send(box, "setBoxType:", 4) // custom
	send(box, "setTitlePosition:", 0)
	send(box, "setFillColor:", fill)
	send(box, "setBorderColor:", border)
	send(box, "setBorderWidth:", 1.0)
	send(box, "setCornerRadius:", 12.0)
	send(parent, "addSubview:", box)
	return box
}

func runWindow(app *workflow) error {
	if _, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_NOW|purego.RTLD_GLOBAL); err != nil {
		return err
	}
	pool := send(class("NSAutoreleasePool"), "new")
	defer send(pool, "drain")
	languages := send(class("NSArray"), "arrayWithObject:", ns("en-SG"))
	defaults := send(class("NSUserDefaults"), "standardUserDefaults")
	domain := send(class("NSDictionary"), "dictionaryWithObject:forKey:", languages, ns("AppleLanguages"))
	send(defaults, "setVolatileDomain:forName:", domain, ns("NSArgumentDomain"))
	application := send(class("NSApplication"), "sharedApplication")
	send(application, "setActivationPolicy:", 0)
	const width, height = float64(desktopWidth), float64(desktopHeight)
	window := send(send(class("NSWindow"), "alloc"), "initWithContentRect:styleMask:backing:defer:",
		frame(0, 0, width, height), uint64(15), uint64(2), false)
	if window == 0 {
		return errors.New("could not create the window")
	}
	send(window, "setTitle:", ns(appTitle))
	send(window, "setReleasedWhenClosed:", false)
	send(window, "setContentMinSize:", dimensions{width, desktopMinHeight})
	send(window, "center")
	if err := registerClasses(app); err != nil {
		return err
	}
	root := newView(width, height)
	send(root, "registerForDraggedTypes:", send(class("NSArray"), "arrayWithObject:", ns("public.file-url")))
	send(window, "setContentView:", root)

	w := &macWindow{app: app}
	targetClass, err := objc.RegisterClass("EAWindowController", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
		{Cmd: selector("action:"), Fn: func(_ objc.ID, _ objc.SEL, sender objc.ID) {
			index := int(send(sender, "tag"))
			if index == buttonCount {
				app.removeItems(w.selectedFiles()...)
			} else if index >= 0 && index < buttonCount {
				if index == buttonEncrypt {
					app.keepOriginal = send(w.naming, "indexOfSelectedItem") == 1
				}
				app.action(index, w.selectedFiles()...)
			}
		}},
		{Cmd: selector("numberOfRowsInTableView:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) int {
			return len(w.files)
		}},
		{Cmd: selector("tableView:objectValueForTableColumn:row:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID, column objc.ID, row int) objc.ID {
			for index, entry := range w.fileColumns {
				if column == entry && row >= 0 && row < len(w.files) {
					return ns(w.files[row].cells()[index])
				}
			}
			return 0
		}},
		{Cmd: selector("tableViewSelectionDidChange:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) {
			w.updateSelection()
		}},
		{Cmd: selector("tick:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) { app.poll() }},
		{Cmd: selector("windowShouldClose:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) bool {
			if app.busy() {
				app.say(toneBusy, "Please wait for the current task to finish, or click Cancel first.")
				return false
			}
			return true
		}},
		{Cmd: selector("applicationShouldTerminate:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) uint64 {
			if app.busy() {
				return 0
			}
			return 1
		}},
		{Cmd: selector("windowWillClose:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) {
			send(application, "terminate:", application)
		}},
	})
	if err != nil {
		return err
	}
	target := send(objc.ID(targetClass), "new")
	send(window, "setDelegate:", target)
	send(application, "setDelegate:", target)
	menu := send(class("NSMenu"), "new")
	appItem := send(class("NSMenuItem"), "new")
	appMenu := send(class("NSMenu"), "new")
	quit := send(appMenu, "addItemWithTitle:action:keyEquivalent:", ns("Quit Encryption Assistant"), selector("terminate:"), ns("q"))
	send(quit, "setTarget:", application)
	send(appItem, "setSubmenu:", appMenu)
	send(menu, "addItem:", appItem)
	send(application, "setMainMenu:", menu)

	// AppKit sizes views in points and redraws them at the active backing scale.
	const (
		anchorRight  = 1
		growWidth    = 2
		anchorBottom = 8
		growHeight   = 16
	)
	autoresize := func(view objc.ID, mask uint64) {
		send(view, "setAutoresizingMask:", mask)
	}
	// AppKit supplies the blurred backdrop and manages its appearance with
	// the window state and the system transparency preference.
	backdrop := send(send(class("NSVisualEffectView"), "alloc"), "initWithFrame:", frame(0, 0, width, height))
	send(backdrop, "setMaterial:", 21)    // NSVisualEffectMaterialUnderWindowBackground
	send(backdrop, "setBlendingMode:", 0) // behind the window
	autoresize(backdrop, growWidth|growHeight)
	send(root, "addSubview:", backdrop)
	send(backdrop, "release")

	body := systemFont(13, 0)
	primary, secondary := colour("labelColor"), colour("secondaryLabelColor")
	cardFill := tint("controlBackgroundColor", 0.84)
	cardBorder := tint("labelColor", 0.14)
	icon := send(send(class("NSImageView"), "alloc"), "initWithFrame:", frame(windowInset, 24, 36, 36))
	symbol := send(class("NSImage"), "imageWithSystemSymbolName:accessibilityDescription:", ns("lock.shield.fill"), ns(""))
	send(icon, "setImage:", symbol)
	send(icon, "setContentTintColor:", colour("systemBlueColor"))
	send(root, "addSubview:", icon)
	send(icon, "release")
	addLabel(root, appTitle, frame(72, 26, 624, 32), systemFont(26, 0.4), primary, false)

	newButton := func(index int, label string, bounds rect) objc.ID {
		b := send(class("NSButton"), "buttonWithTitle:target:action:", ns(label), target, selector("action:"))
		send(b, "setTag:", index)
		send(b, "setBezelStyle:", 1) // NSBezelStyleRounded
		send(b, "setFont:", body)
		send(b, "setFrame:", bounds)
		send(root, "addSubview:", b)
		return b
	}
	button := func(index int, x, y, w2, h float64, mask uint64) {
		w.controls[index] = newButton(index, buttonLabels[index], frame(x, y, w2, h))
		autoresize(w.controls[index], mask)
	}
	section := func(top, h float64, heading string, mask uint64) {
		autoresize(addBox(root, frame(windowInset, top, desktopWidth-2*windowInset, h), cardFill, cardBorder), mask)
		addLabel(root, heading, frame(40, top+13, 280, 22), systemFont(15, 0.35), primary, false)
	}
	section(76, 96, keyHeading, growWidth)
	w.keyName = addLabel(root, "", frame(contentInset, 114, 352, 20), systemFont(13, 0.25), primary, false)
	w.keyDetail = addLabel(root, "", frame(contentInset, 136, 352, 20), body, secondary, false)
	autoresize(w.keyName, growWidth)
	autoresize(w.keyDetail, growWidth)
	button(buttonChooseKey, 398, 111, 126, controlHeight, anchorRight)
	button(buttonCreateKey, 532, 111, 148, controlHeight, anchorRight)

	section(184, 324, filesHeading, growWidth|growHeight)
	w.filesName = addLabel(root, "", frame(40, 220, 308, 20), body, secondary, false)
	button(buttonAddFiles, 404, 199, 144, controlHeight, anchorRight)
	button(buttonAddFolder, 556, 199, 124, controlHeight, anchorRight)
	autoresize(addBox(root, frame(contentInset, 247, 640, 28), tint("systemBlueColor", 0.09), tint("systemBlueColor", 0.16)), growWidth)
	autoresize(addLabel(root, filesHint, frame(50, 253, 620, 18), body, primary, false), growWidth)
	w.fileList = send(send(class("NSScrollView"), "alloc"), "initWithFrame:", frame(contentInset, 284, 640, 164))
	send(w.fileList, "setHasVerticalScroller:", true)
	send(w.fileList, "setHasHorizontalScroller:", true)
	send(w.fileList, "setScrollerStyle:", 0) // legacy scrollers remain visible when needed
	send(w.fileList, "setAutohidesScrollers:", true)
	send(w.fileList, "setBorderType:", 1)
	send(w.fileList, "setBackgroundColor:", colour("textBackgroundColor"))
	w.fileTable = send(send(class("NSTableView"), "alloc"), "initWithFrame:", frame(0, 0, 640, 164))
	send(w.fileTable, "setColumnAutoresizingStyle:", 0)
	send(w.fileTable, "setAllowsColumnReordering:", false)
	send(w.fileTable, "setAllowsMultipleSelection:", true)
	send(w.fileTable, "setUsesAlternatingRowBackgroundColors:", true)
	send(w.fileTable, "setRowHeight:", 23.0)
	for i, title := range fileHeadings {
		column := send(send(class("NSTableColumn"), "alloc"), "initWithIdentifier:", ns(title))
		send(column, "setTitle:", ns(title))
		send(send(column, "dataCell"), "setFont:", body)
		send(w.fileTable, "addTableColumn:", column)
		w.fileColumns[i] = column
		send(column, "release")
	}
	send(w.fileTable, "setDataSource:", target)
	send(w.fileTable, "setDelegate:", target)
	send(w.fileList, "setDocumentView:", w.fileTable)
	autoresize(w.fileList, growWidth|growHeight)
	send(root, "addSubview:", w.fileList)
	send(w.fileTable, "release")
	send(w.fileList, "release")
	button(buttonClear, 424, 458, 100, controlHeight, anchorRight|anchorBottom)
	w.removeButton = newButton(buttonCount, removeSelectedLabel, frame(532, 458, 148, controlHeight))
	autoresize(w.removeButton, anchorRight|anchorBottom)

	toolbar := frame(windowInset, actionTop-toolbarInset, desktopWidth-2*windowInset, actionHeight+2*toolbarInset)
	autoresize(addBox(root, toolbar, cardFill, cardBorder), growWidth|anchorBottom)
	alignActionControl := func(control objc.ID, x, width float64) {
		height := objc.Send[dimensions](control, selector("fittingSize")).Height
		if height <= 0 || height > actionHeight {
			height = actionHeight
		}
		send(control, "setFrame:", frame(x, actionTop+(actionHeight-height)/2, width, height))
		autoresize(control, anchorBottom)
	}
	label := addLabel(root, namingLabel, frame(contentInset, actionTop, 132, actionHeight), body, primary, false)
	alignActionControl(label, contentInset, 132)
	w.naming = send(send(class("NSPopUpButton"), "alloc"), "initWithFrame:pullsDown:", frame(172, actionTop, namingWidth, actionHeight), false)
	for _, choice := range namingChoices {
		send(w.naming, "addItemWithTitle:", ns(choice))
	}
	send(w.naming, "selectItemAtIndex:", 0)
	send(w.naming, "setFont:", body)
	send(w.naming, "setToolTip:", ns(namingHelp))
	send(w.naming, "setAccessibilityLabel:", ns(namingLabel))
	alignActionControl(w.naming, 172, namingWidth)
	send(root, "addSubview:", w.naming)
	send(w.naming, "release")

	button(buttonDecrypt, 432, actionTop, 120, actionHeight, anchorRight|anchorBottom)
	button(buttonEncrypt, 560, actionTop, 120, actionHeight, anchorRight|anchorBottom)
	send(w.controls[buttonEncrypt], "setKeyEquivalent:", ns("\r"))

	w.banner = addBox(root, frame(windowInset, 580, 672, 56), tint("systemBlueColor", 0.12), tint("systemBlueColor", 0.12))
	autoresize(w.banner, growWidth|anchorBottom)
	w.status = addLabel(root, "", frame(40, 586, 640, 40), body, primary, true)
	autoresize(w.status, growWidth|anchorBottom)
	button(buttonCancel, 584, 583, 96, controlHeight, anchorRight|anchorBottom)
	w.progress = send(class("NSProgressIndicator"), "new")
	send(w.progress, "setStyle:", 0)
	send(w.progress, "setIndeterminate:", false)
	send(w.progress, "setMinValue:", 0.0)
	send(w.progress, "setMaxValue:", 100.0)
	send(w.progress, "setFrame:", frame(40, 620, 640, 7))
	autoresize(w.progress, growWidth|anchorBottom)
	send(root, "addSubview:", w.progress)

	app.window = w
	app.showInitialState()
	send(class("NSTimer"), "scheduledTimerWithTimeInterval:target:selector:userInfo:repeats:",
		float64(0.07), target, selector("tick:"), objc.ID(0), true)
	send(window, "makeKeyAndOrderFront:", objc.ID(0))
	send(application, "activateIgnoringOtherApps:", true)
	send(application, "run")
	return nil
}

func (w *macWindow) selectedFiles() []int {
	indexes := send(w.fileTable, "selectedRowIndexes")
	count := int(send(indexes, "count"))
	selected := make([]int, 0, count)
	index := send(indexes, "firstIndex")
	for range count {
		selected = append(selected, int(index))
		index = send(indexes, "indexGreaterThanIndex:", index)
	}
	return selected
}

func (w *macWindow) updateSelection() {
	count := len(w.selectedFiles())
	send(w.filesName, "setStringValue:", ns(filesTitle(len(w.files), count)))
	send(w.removeButton, "setEnabled:", !w.app.busy() && count > 0)
}

func (w *macWindow) renderFiles(files []fileRow) {
	selected := retainedSelection(w.files, files, w.selectedFiles())
	w.files = slices.Clone(files)
	widths := [...]float64{136, 80, 164, 124}
	attributes := send(class("NSDictionary"), "dictionaryWithObject:forKey:", systemFont(13, 0), ns("NSFont"))
	for _, file := range files {
		for i, text := range file.cells() {
			size := objc.Send[dimensions](ns(text), selector("sizeWithAttributes:"), attributes)
			widths[i] = max(widths[i], size.Width+24)
		}
	}
	for i, column := range w.fileColumns {
		send(column, "setMaxWidth:", max(1000.0, widths[i]))
		send(column, "setWidth:", widths[i])
	}
	send(w.fileTable, "reloadData")
	indexes := send(class("NSMutableIndexSet"), "indexSet")
	for _, index := range selected {
		send(indexes, "addIndex:", index)
	}
	send(w.fileTable, "selectRowIndexes:byExtendingSelection:", indexes, false)
}

func (w *macWindow) render(v view) {
	send(w.keyName, "setStringValue:", ns(v.keyName))
	send(w.keyDetail, "setStringValue:", ns(v.keyDetail))
	if (len(w.files) == 0) != (len(v.files) == 0) {
		send(w.controls[buttonAddFiles], "setTitle:", ns(v.addFilesLabel()))
	}
	if !slices.Equal(w.files, v.files) {
		w.renderFiles(v.files)
	}
	keyColour := "secondaryLabelColor"
	if v.keyReady {
		keyColour = "labelColor"
	}
	send(w.keyName, "setTextColor:", colour(keyColour))
	fill, text := tint("systemBlueColor", 0.12), colour("labelColor")
	switch v.tone {
	case toneBusy:
		fill = tint("systemGrayColor", 0.14)
	case toneSuccess:
		fill, text = tint("systemGreenColor", 0.16), colour("systemGreenColor")
	case toneError:
		fill, text = tint("systemRedColor", 0.14), colour("systemRedColor")
	}
	send(w.banner, "setFillColor:", fill)
	send(w.banner, "setBorderColor:", fill)
	send(w.status, "setTextColor:", text)
	send(w.status, "setStringValue:", ns(v.status))
	for index, control := range w.controls {
		send(control, "setEnabled:", v.enabled[index])
	}
	busy := v.progress >= 0
	showStatus := v.status != "" || busy
	banner := objc.Send[rect](w.banner, selector("frame"))
	width, available := banner.Size.Width-32, 52.0
	if busy {
		width, available = width-108, 36
	}
	size := objc.Send[dimensions](send(w.status, "cell"), selector("cellSizeForBounds:"), frame(0, 0, width, available))
	height := min(available, size.Height+2)
	send(w.status, "setFrame:", frame(40, banner.Origin.Y+4+(available-height)/2, width, height))
	send(w.status, "setHidden:", !showStatus)
	send(w.banner, "setHidden:", !showStatus)
	w.updateSelection()
	send(w.naming, "setEnabled:", !busy)
	send(w.controls[buttonCancel], "setHidden:", !busy)
	send(w.progress, "setHidden:", !busy)
	if busy {
		send(w.progress, "setDoubleValue:", float64(v.progress))
	}
}

func urlPath(url objc.ID) string {
	return objc.Send[string](send(url, "path"), selector("UTF8String"))
}

func directory(panel objc.ID, dir string) {
	if dir != "" {
		send(panel, "setDirectoryURL:", send(class("NSURL"), "fileURLWithPath:isDirectory:", ns(dir), true))
	}
}

func openPanel(title string, files, folders, multiple bool, prompt string) objc.ID {
	panel := send(class("NSOpenPanel"), "openPanel")
	send(panel, "setTitle:", ns(title))
	send(panel, "setMessage:", ns(title))
	send(panel, "setPrompt:", ns(prompt))
	send(panel, "setCanChooseFiles:", files)
	send(panel, "setCanChooseDirectories:", folders)
	send(panel, "setCanCreateDirectories:", folders)
	send(panel, "setAllowsMultipleSelection:", multiple)
	return panel
}

func (w *macWindow) pickKey(title string) string {
	panel := openPanel(title, true, false, false, "Use this key")
	if send(panel, "runModal") != 1 {
		return ""
	}
	return urlPath(send(panel, "URL"))
}

func (w *macWindow) pickFiles(title string) []string {
	panel := openPanel(title, true, false, true, "Add")
	if send(panel, "runModal") != 1 {
		return nil
	}
	urls := send(panel, "URLs")
	paths := make([]string, 0, int(send(urls, "count")))
	for i := 0; i < cap(paths); i++ {
		paths = append(paths, urlPath(send(urls, "objectAtIndex:", i)))
	}
	return paths
}

func (w *macWindow) pickFolder(title, start string) string {
	panel := openPanel(title, false, true, false, "Select folder")
	directory(panel, start)
	if send(panel, "runModal") != 1 {
		return ""
	}
	return urlPath(send(panel, "URL"))
}

func (w *macWindow) save(title, dir, name string) string {
	panel := send(class("NSSavePanel"), "savePanel")
	send(panel, "setTitle:", ns(title))
	send(panel, "setMessage:", ns(title))
	send(panel, "setNameFieldStringValue:", ns(name))
	directory(panel, dir)
	if send(panel, "runModal") != 1 {
		return ""
	}
	return urlPath(send(panel, "URL"))
}

func fieldValue(field objc.ID) []byte {
	return []byte(objc.Send[string](send(field, "stringValue"), selector("UTF8String")))
}

func secureField(parent objc.ID, f rect) objc.ID {
	field := send(send(class("NSSecureTextField"), "alloc"), "initWithFrame:", f)
	send(field, "setDelegate:", fieldDelegate)
	send(parent, "addSubview:", field)
	return field
}

func newAlert(heading, message, accept string, warn bool) objc.ID {
	alert := send(class("NSAlert"), "new")
	send(alert, "setMessageText:", ns(heading))
	send(alert, "setInformativeText:", ns(message))
	if warn {
		send(alert, "setAlertStyle:", 2)
	}
	send(alert, "addButtonWithTitle:", ns(accept))
	send(alert, "addButtonWithTitle:", ns("Cancel"))
	return alert
}

func (w *macWindow) unlock(keyName string, retry bool) ([]byte, error) {
	if err := registerPassphraseDelegate(); err != nil {
		return nil, err
	}
	alert := newAlert("Unlock your key", unlockMessage(keyName, retry), "Unlock", retry)
	defer send(alert, "release")
	accessory := newView(300, 24)
	field := secureField(accessory, frame(0, 0, 300, 24))
	send(alert, "setAccessoryView:", accessory)
	send(send(alert, "window"), "setInitialFirstResponder:", field)
	accept := send(send(alert, "buttons"), "objectAtIndex:", 0)
	passphraseChanged = func() { send(accept, "setEnabled:", send(send(field, "stringValue"), "length") > 0) }
	defer func() { passphraseChanged = nil }()
	passphraseChanged()
	defer send(field, "setStringValue:", ns(""))
	if send(alert, "runModal") != 1000 {
		return nil, context.Canceled
	}
	return fieldValue(field), nil
}

func (w *macWindow) create() ([]byte, error) {
	for {
		secret, valid, err := w.createOnce()
		if err != nil || valid {
			return secret, err
		}
	}
}

func (w *macWindow) createOnce() ([]byte, bool, error) {
	if err := registerPassphraseDelegate(); err != nil {
		return nil, false, err
	}
	alert := newAlert("Protect your new key", createIntro, "Create key", false)
	defer send(alert, "release")
	const width = 320.0
	rules, _ := passphraseStatus(nil, nil)
	height := 4*22 + 24 + float64(len(rules))*20 + 16
	accessory := newView(width, height)
	body, secondary := systemFont(13, 0), colour("secondaryLabelColor")
	addLabel(accessory, "Passphrase", frame(0, 0, width, 18), body, colour("labelColor"), false)
	first := secureField(accessory, frame(0, 20, width, 24))
	addLabel(accessory, "Type it again to confirm", frame(0, 52, width, 18), body, colour("labelColor"), false)
	second := secureField(accessory, frame(0, 72, width, 24))
	send(first, "setNextKeyView:", second)
	addLabel(accessory, "Your passphrase needs:", frame(0, 108, width, 18), systemFont(13, 0.3), colour("labelColor"), false)
	labels := make([]objc.ID, len(rules))
	for i := range rules {
		labels[i] = addLabel(accessory, "", frame(6, 130+float64(i)*20, width-6, 18), systemFont(12, 0), secondary, false)
	}
	send(alert, "setAccessoryView:", accessory)
	send(send(alert, "window"), "setInitialFirstResponder:", first)
	accept := send(send(alert, "buttons"), "objectAtIndex:", 0)
	passphraseChanged = func() {
		a, b := fieldValue(first), fieldValue(second)
		defer clear(a)
		defer clear(b)
		rules, ok := passphraseStatus(a, b)
		for i, rule := range rules {
			mark, tone := "○  ", secondary
			if rule.Met {
				mark, tone = "✓  ", colour("systemGreenColor")
			}
			send(labels[i], "setStringValue:", ns(mark+rule.Label))
			send(labels[i], "setTextColor:", tone)
		}
		send(accept, "setEnabled:", ok)
	}
	defer func() { passphraseChanged = nil }()
	passphraseChanged()
	defer send(first, "setStringValue:", ns(""))
	defer send(second, "setStringValue:", ns(""))
	if send(alert, "runModal") != 1000 {
		return nil, false, context.Canceled
	}
	a, b := fieldValue(first), fieldValue(second)
	defer clear(b)
	if _, ok := passphraseStatus(a, b); !ok {
		clear(a)
		return nil, false, nil
	}
	return a, true, nil
}

func (w *macWindow) confirmZip() bool {
	alert := send(class("NSAlert"), "new")
	defer send(alert, "release")
	send(alert, "setMessageText:", ns(zipTitle))
	send(alert, "setInformativeText:", ns(zipQuestion))
	send(alert, "addButtonWithTitle:", ns("Save separately"))
	send(alert, "addButtonWithTitle:", ns("Package as ZIP"))
	return send(alert, "runModal") == 1001
}
