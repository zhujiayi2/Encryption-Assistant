package client

import (
	"context"
	"errors"
	"runtime"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

func init() {
	// AppKit requires the process's initial thread.
	runtime.LockOSThread()
}

type macWindow struct {
	app                                        *workflow
	keyName, keyDetail, filesName, filesDetail objc.ID
	status, banner, progress                   objc.ID
	controls                                   [buttonCount]objc.ID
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
				app.say(toneError, uiFormat("You can drop up to %d items at a time.", maxItems))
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
	if err != nil {
		return err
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
	languages := send(class("NSLocale"), "preferredLanguages")
	if send(languages, "count") != 0 {
		locale := send(languages, "objectAtIndex:", 0)
		uiLanguage = supportedLanguage(objc.Send[string](locale, selector("UTF8String")))
	}
	application := send(class("NSApplication"), "sharedApplication")
	send(application, "setActivationPolicy:", 0)
	const width, height = 600.0, 628.0
	window := send(send(class("NSWindow"), "alloc"), "initWithContentRect:styleMask:backing:defer:",
		frame(0, 0, width, height), uint64(7), uint64(2), false)
	if window == 0 {
		return errors.New("could not create the window")
	}
	send(window, "setTitle:", ns(uiText(appTitle)))
	send(window, "setReleasedWhenClosed:", false)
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
			if index >= 0 && index < buttonCount {
				app.action(index)
			}
		}},
		{Cmd: selector("tick:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) { app.poll() }},
		{Cmd: selector("windowShouldClose:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) bool {
			if app.busy() {
				app.say(toneBusy, uiText("Please wait for the current task to finish, or click Cancel first."))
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

	body := systemFont(13, 0)
	primary, secondary := colour("labelColor"), colour("secondaryLabelColor")
	cardFill, cardBorder := colour("controlBackgroundColor"), colour("separatorColor")
	addLabel(root, uiText(appTitle), frame(24, 18, 552, 36), systemFont(24, 0.4), primary, false)

	button := func(index int, x, y, w2, h float64) {
		b := send(class("NSButton"), "buttonWithTitle:target:action:", ns(uiText(buttonLabels[index])), target, selector("action:"))
		send(b, "setTag:", index)
		send(b, "setFrame:", frame(x, y, w2, h))
		send(root, "addSubview:", b)
		w.controls[index] = b
	}
	section := func(top, h float64, heading string) {
		addBox(root, frame(24, top, 552, h), cardFill, cardBorder)
		addLabel(root, heading, frame(42, top+14, 516, 18), systemFont(12, 0.4), colour("systemBlueColor"), false)
	}
	section(70, 136, uiText(keyHeading))
	w.keyName = addLabel(root, "", frame(42, 36+70, 516, 20), systemFont(14, 0.3), primary, false)
	w.keyDetail = addLabel(root, "", frame(42, 60+70, 516, 18), body, secondary, false)
	button(buttonChooseKey, 38, 156, 136, 32)
	button(buttonCreateKey, 176, 156, 160, 32)

	section(220, 164, uiText(filesHeading))
	w.filesName = addLabel(root, "", frame(42, 256, 516, 20), systemFont(14, 0.3), primary, false)
	w.filesDetail = addLabel(root, "", frame(42, 280, 516, 18), body, secondary, false)
	button(buttonAddFiles, 38, 306, 120, 32)
	button(buttonAddFolder, 160, 306, 130, 32)
	button(buttonClear, 292, 306, 110, 32)
	addLabel(root, uiText(filesHint), frame(42, 350, 516, 18), systemFont(11, 0), secondary, false)

	section(398, 104, uiText(actionHeading))
	button(buttonEncrypt, 38, 436, 140, 40)
	send(w.controls[buttonEncrypt], "setKeyEquivalent:", ns("\r"))
	button(buttonDecrypt, 182, 436, 140, 40)

	w.banner = addBox(root, frame(24, 516, 552, 92), tint("systemBlueColor", 0.12), tint("systemBlueColor", 0.12))
	w.status = addLabel(root, "", frame(40, 528, 410, 56), body, primary, true)
	button(buttonCancel, 460, 534, 104, 32)
	w.progress = send(class("NSProgressIndicator"), "new")
	send(w.progress, "setStyle:", 0)
	send(w.progress, "setIndeterminate:", false)
	send(w.progress, "setMinValue:", 0.0)
	send(w.progress, "setMaxValue:", 100.0)
	send(w.progress, "setFrame:", frame(40, 586, 410, 12))
	send(root, "addSubview:", w.progress)

	app.window = w
	app.refresh()
	send(class("NSTimer"), "scheduledTimerWithTimeInterval:target:selector:userInfo:repeats:",
		float64(0.07), target, selector("tick:"), objc.ID(0), true)
	send(window, "makeKeyAndOrderFront:", objc.ID(0))
	send(application, "activateIgnoringOtherApps:", true)
	send(application, "run")
	return nil
}

func (w *macWindow) render(v view) {
	send(w.keyName, "setStringValue:", ns(v.keyName))
	send(w.keyDetail, "setStringValue:", ns(v.keyDetail))
	send(w.filesName, "setStringValue:", ns(v.filesTitle))
	send(w.filesDetail, "setStringValue:", ns(v.filesBody))
	for label, ready := range map[objc.ID]bool{w.keyName: v.keyReady, w.filesName: v.filesReady} {
		name := "secondaryLabelColor"
		if ready {
			name = "labelColor"
		}
		send(label, "setTextColor:", colour(name))
	}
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
	panel := openPanel(title, true, false, false, uiText("Use this key"))
	if send(panel, "runModal") != 1 {
		return ""
	}
	return urlPath(send(panel, "URL"))
}

func (w *macWindow) pickFiles(title string) []string {
	panel := openPanel(title, true, false, true, uiText("Add"))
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
	panel := openPanel(title, false, true, false, uiText("Select folder"))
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
	send(alert, "addButtonWithTitle:", ns(uiText("Cancel")))
	return alert
}

func (w *macWindow) unlock(keyName string, retry bool) ([]byte, error) {
	alert := newAlert(uiText("Unlock your key"), unlockMessage(keyName, retry), uiText("Unlock"), retry)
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
	alert := newAlert(uiText("Protect your new key"), uiText(createIntro), uiText("Create key"), false)
	defer send(alert, "release")
	const width = 320.0
	rules, _ := passphraseStatus(nil, nil)
	height := 4*22 + 24 + float64(len(rules))*20 + 16
	accessory := newView(width, height)
	body, secondary := systemFont(13, 0), colour("secondaryLabelColor")
	addLabel(accessory, uiText("Passphrase"), frame(0, 0, width, 18), body, colour("labelColor"), false)
	first := secureField(accessory, frame(0, 20, width, 24))
	addLabel(accessory, uiText("Type it again to confirm"), frame(0, 52, width, 18), body, colour("labelColor"), false)
	second := secureField(accessory, frame(0, 72, width, 24))
	send(first, "setNextKeyView:", second)
	addLabel(accessory, uiText("Your passphrase needs:"), frame(0, 108, width, 18), systemFont(13, 0.3), colour("labelColor"), false)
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
	send(alert, "setMessageText:", ns(uiText(zipTitle)))
	send(alert, "setInformativeText:", ns(uiText(zipQuestion)))
	send(alert, "addButtonWithTitle:", ns(uiText("Save separately")))
	send(alert, "addButtonWithTitle:", ns(uiText("Package as ZIP")))
	return send(alert, "runModal") == 1001
}
