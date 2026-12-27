package client

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// AppKit only works on the process's first thread, which init locked to the
// main goroutine. Tests run elsewhere, so they hand AppKit work to it.
var mainQueue = make(chan func())

func TestMain(m *testing.M) {
	done := make(chan int)
	go func() { done <- m.Run() }()
	for {
		select {
		case f := <-mainQueue:
			f()
		case code := <-done:
			os.Exit(code)
		}
	}
}

func onMain(f func()) {
	finished := make(chan struct{})
	mainQueue <- func() { defer close(finished); f() }
	<-finished
}

// views lists every view under root.
func views(root objc.ID) []objc.ID {
	all := []objc.ID{root}
	subviews := send(root, "subviews")
	for i := 0; i < int(send(subviews, "count")); i++ {
		all = append(all, views(send(subviews, "objectAtIndex:", i))...)
	}
	return all
}

func isA(v objc.ID, name string) bool {
	return objc.Send[bool](v, selector("isKindOfClass:"), class(name))
}

// answerer acts like a person on the next passphrase dialog: it types values
// into its boxes and clicks the button titled accept, or clicks Cancel when
// values is nil. It runs from a timer inside the dialog's own event loop.
type answerer struct {
	values []string
	accept string
	result error
	start  time.Time
	timer  objc.ID
}

var answering *answerer

var answerTarget = sync1(func() objc.ID {
	target, err := objc.RegisterClass("EATestAnswerer", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
		{Cmd: selector("answer:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) { answering.step() }},
	})
	if err != nil {
		panic(err)
	}
	return send(objc.ID(target), "new")
})

func sync1(f func() objc.ID) func() objc.ID {
	var value objc.ID
	return func() objc.ID {
		if value == 0 {
			value = f()
		}
		return value
	}
}

func (a *answerer) arm() {
	a.start = time.Now()
	answering = a
	a.timer = send(class("NSTimer"), "timerWithTimeInterval:target:selector:userInfo:repeats:",
		float64(0.1), answerTarget(), selector("answer:"), objc.ID(0), true)
	loop := send(class("NSRunLoop"), "currentRunLoop")
	send(loop, "addTimer:forMode:", a.timer, ns("NSModalPanelRunLoopMode"))
	send(loop, "addTimer:forMode:", a.timer, ns("NSDefaultRunLoopMode"))
}

func (a *answerer) finish(err error) {
	a.result = err
	send(a.timer, "invalidate")
}

func (a *answerer) step() {
	application := send(class("NSApplication"), "sharedApplication")
	window := send(application, "modalWindow")
	if window == 0 {
		if time.Since(a.start) > 15*time.Second {
			a.finish(errors.New("the passphrase dialog never appeared"))
		}
		return
	}
	var fields, buttons []objc.ID
	for _, v := range views(send(window, "contentView")) {
		switch {
		case isA(v, "NSSecureTextField"):
			fields = append(fields, v)
		case isA(v, "NSButton"):
			buttons = append(buttons, v)
		}
	}
	want := a.accept
	if a.values == nil {
		want = "Cancel"
	} else {
		if len(fields) != len(a.values) {
			a.finish(fmt.Errorf("found %d passphrase boxes, want %d", len(fields), len(a.values)))
			send(application, "stopModalWithCode:", -1001)
			return
		}
		for i, value := range a.values {
			send(fields[i], "setStringValue:", ns(value))
		}
		if passphraseChanged != nil {
			passphraseChanged()
		}
	}
	for _, b := range buttons {
		if objc.Send[string](send(b, "title"), selector("UTF8String")) == want {
			if !objc.Send[bool](b, selector("isEnabled")) {
				a.finish(fmt.Errorf("the %s button is disabled", want))
				send(application, "stopModalWithCode:", -1001)
				return
			}
			a.finish(nil)
			send(b, "performClick:", objc.ID(0))
			return
		}
	}
	a.finish(fmt.Errorf("no %s button", want))
	send(application, "stopModalWithCode:", -1001)
}

func TestMacPassphraseDialogs(t *testing.T) {
	var failures []string
	fail := func(format string, args ...any) { failures = append(failures, fmt.Sprintf(format, args...)) }
	onMain(func() {
		if _, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_NOW|purego.RTLD_GLOBAL); err != nil {
			fail("loading AppKit: %v", err)
			return
		}
		application := send(class("NSApplication"), "sharedApplication")
		send(application, "setActivationPolicy:", 1)
		app := &workflow{key: "/tmp/my.key"}
		if err := registerClasses(app); err != nil {
			fail("registering classes: %v", err)
			return
		}
		w := &macWindow{app: app}
		cases := []struct {
			name   string
			open   func() ([]byte, error)
			values []string
			accept string
			want   string
		}{
			{"unlock cancelled", func() ([]byte, error) { return w.unlock("my.key", false) }, nil, "Unlock", ""},
			{"unlock", func() ([]byte, error) { return w.unlock("my.key", false) }, []string{"secret"}, "Unlock", "secret"},
			{"unlock retry", func() ([]byte, error) { return w.unlock("my.key", true) }, []string{"again"}, "Unlock", "again"},
			{"create", w.create, []string{"Battery-canoe example 42", "Battery-canoe example 42"}, "Create key", "Battery-canoe example 42"},
		}
		for _, c := range cases {
			a := &answerer{values: c.values, accept: c.accept}
			a.arm()
			secret, err := c.open()
			switch {
			case a.result != nil:
				fail("%s: %v (dialog returned %v)", c.name, a.result, err)
			case c.values == nil && !errors.Is(err, context.Canceled):
				fail("%s: got %v, want cancelled", c.name, err)
			case c.values != nil && (err != nil || string(secret) != c.want):
				fail("%s: got %q, %v", c.name, secret, err)
			}
		}
	})
	for _, f := range failures {
		fmt.Printf("::error title=%s::%s\n", t.Name(), f)
		t.Error(f)
	}
}
