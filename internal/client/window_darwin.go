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
	label    objc.ID
	controls []objc.ID
}

type point struct{ X, Y float64 }
type dimensions struct{ Width, Height float64 }
type rect struct {
	Origin point
	Size   dimensions
}
type insets struct{ Top, Left, Bottom, Right float64 }

func selector(name string) objc.SEL { return objc.RegisterName(name) }
func send(obj objc.ID, name string, args ...any) objc.ID {
	return obj.Send(selector(name), args...)
}
func class(name string) objc.ID { return objc.ID(objc.GetClass(name)) }
func ns(text string) objc.ID {
	return send(class("NSString"), "stringWithUTF8String:", text)
}

func runWindow(app *workflow) error {
	if _, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_NOW|purego.RTLD_GLOBAL); err != nil {
		return err
	}
	pool := send(class("NSAutoreleasePool"), "new")
	defer send(pool, "drain")
	application := send(class("NSApplication"), "sharedApplication")
	send(application, "setActivationPolicy:", 0)
	window := send(send(class("NSWindow"), "alloc"), "initWithContentRect:styleMask:backing:defer:",
		rect{Size: dimensions{530, 370}}, uint64(7), uint64(2), false)
	if window == 0 {
		return errors.New("无法创建 macOS 窗口")
	}
	send(window, "setTitle:", ns(title))
	send(window, "setReleasedWhenClosed:", false)
	send(window, "center")
	dropClass, err := objc.RegisterClass("EADropStack", objc.GetClass("NSStackView"), nil, nil, []objc.MethodDef{
		{Cmd: selector("draggingEntered:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) uint64 {
			if app.done != nil {
				return 0
			}
			return 1
		}},
		{Cmd: selector("performDragOperation:"), Fn: func(_ objc.ID, _ objc.SEL, sender objc.ID) bool {
			board := send(sender, "draggingPasteboard")
			types := send(class("NSArray"), "arrayWithObject:", class("NSURL"))
			list := send(board, "readObjectsForClasses:options:", types, objc.ID(0))
			count := int(send(list, "count"))
			if count < 1 || count > 32 {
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
	stack := send(objc.ID(dropClass), "new")
	send(stack, "registerForDraggedTypes:", send(class("NSArray"), "arrayWithObject:", ns("public.file-url")))
	send(stack, "setOrientation:", 1)
	send(stack, "setAlignment:", 5)
	send(stack, "setSpacing:", float64(12))
	send(stack, "setEdgeInsets:", insets{22, 24, 22, 24})
	send(window, "setContentView:", stack)
	addLabel := func(text string) objc.ID {
		label := send(class("NSTextField"), "wrappingLabelWithString:", ns(text))
		send(stack, "addArrangedSubview:", label)
		return label
	}
	addLabel("AES-256-GCM · 本地文件加密")
	w := &macWindow{}
	app.window = w
	targetClass, err := objc.RegisterClass("EAWindowController", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
		{Cmd: selector("action:"), Fn: func(_ objc.ID, _ objc.SEL, sender objc.ID) {
			index := int(send(sender, "tag"))
			if index >= 0 && index < len(buttons) {
				app.action(index)
			}
		}},
		{Cmd: selector("tick:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) { app.poll() }},
		{Cmd: selector("windowShouldClose:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) bool {
			return app.done == nil
		}},
		{Cmd: selector("applicationShouldTerminate:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) uint64 {
			if app.done != nil {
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
	quit := send(appMenu, "addItemWithTitle:action:keyEquivalent:", ns("退出文件加密助手"), selector("terminate:"), ns("q"))
	send(quit, "setTarget:", application)
	send(appItem, "setSubmenu:", appMenu)
	send(menu, "addItem:", appItem)
	send(application, "setMainMenu:", menu)
	for index, name := range buttons {
		button := send(class("NSButton"), "buttonWithTitle:target:action:", ns(name), target, selector("action:"))
		send(button, "setTag:", index)
		w.controls = append(w.controls, button)
		send(stack, "addArrangedSubview:", button)
	}
	w.label = addLabel("选择或生成密钥，也可将文件拖入窗口。")
	w.enableControls(true)
	send(class("NSTimer"), "scheduledTimerWithTimeInterval:target:selector:userInfo:repeats:",
		float64(0.07), target, selector("tick:"), objc.ID(0), true)
	send(window, "makeKeyAndOrderFront:", objc.ID(0))
	send(application, "activateIgnoringOtherApps:", true)
	send(application, "run")
	return nil
}

func (w *macWindow) pick(title string) string {
	panel := send(class("NSOpenPanel"), "openPanel")
	send(panel, "setTitle:", ns(title))
	send(panel, "setCanChooseDirectories:", false)
	send(panel, "setCanChooseFiles:", true)
	send(panel, "setAllowsMultipleSelection:", false)
	return panelPath(panel)
}

func (w *macWindow) save(title, name string) string {
	panel := send(class("NSSavePanel"), "savePanel")
	send(panel, "setTitle:", ns(title))
	send(panel, "setNameFieldStringValue:", ns(name))
	return panelPath(panel)
}

func panelPath(panel objc.ID) string {
	if send(panel, "runModal") != 1 {
		return ""
	}
	path := send(send(panel, "URL"), "path")
	return objc.Send[string](path, selector("UTF8String"))
}

func (w *macWindow) status(text string) { send(w.label, "setStringValue:", ns(text)) }
func (w *macWindow) enableControls(enabled bool) {
	for index, control := range w.controls {
		send(control, "setEnabled:", enabled != (index == cancelButton))
	}
}

func (w *macWindow) secret(title string) ([]byte, error) {
	alert := send(class("NSAlert"), "new")
	defer send(alert, "release")
	send(alert, "setMessageText:", ns(title))
	send(alert, "addButtonWithTitle:", ns("确定"))
	send(alert, "addButtonWithTitle:", ns("取消"))
	field := send(send(class("NSSecureTextField"), "alloc"), "initWithFrame:", rect{Size: dimensions{300, 24}})
	defer send(field, "release")
	send(alert, "setAccessoryView:", field)
	send(send(alert, "window"), "setInitialFirstResponder:", field)
	if send(alert, "runModal") != 1000 {
		return nil, context.Canceled
	}
	value := send(field, "stringValue")
	defer send(field, "setStringValue:", ns(""))
	return []byte(objc.Send[string](value, selector("UTF8String"))), nil
}
