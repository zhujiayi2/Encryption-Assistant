package client

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"
)

// answerDialog waits for the passphrase window, types the given values into
// its boxes and presses OK, or Cancel when values is nil. It runs on another
// goroutine, as a person would act from outside the program.
func answerDialog(values []string, done chan<- error) {
	findWindow := user.NewProc("FindWindowW")
	findChild := user.NewProc("FindWindowExW")
	post := user.NewProc("PostMessageW")
	for range 200 {
		time.Sleep(50 * time.Millisecond)
		dialog, _, _ := findWindow.Call(uintptr(unsafe.Pointer(wide("EncryptionAssistantPassphrase"))), 0)
		if dialog == 0 {
			continue
		}
		if values == nil {
			post.Call(dialog, wmCommand, 2, 0)
			done <- nil
			return
		}
		var edit uintptr
		for _, value := range values {
			edit, _, _ = findChild.Call(dialog, edit, uintptr(unsafe.Pointer(wide("Edit"))), 0)
			if edit == 0 {
				done <- errors.New("the passphrase box is missing")
				return
			}
			procSend.Call(edit, 0x000C, 0, uintptr(unsafe.Pointer(wide(value)))) // WM_SETTEXT
		}
		post.Call(dialog, wmCommand, 1, 0)
		done <- nil
		return
	}
	done <- errors.New("the passphrase window never appeared")
}

// report makes a failure readable in the CI summary as well as the log.
func report(t *testing.T, format string, args ...any) {
	t.Helper()
	message := fmt.Sprintf(format, args...)
	fmt.Printf("::error title=%s::%s\n", t.Name(), message)
	t.Fatal(message)
}

func TestWindowsPassphraseDialogs(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	app := &workflow{key: `C:\keys\my.key`}
	w, err := openWindow(app)
	if err != nil {
		report(t, "opening the main window: %v", err)
	}
	user.NewProc("ShowWindow").Call(w.handle, 5)
	defer user.NewProc("DestroyWindow").Call(w.handle)

	direct := []struct {
		name   string
		open   func() ([]byte, error)
		values []string
		want   string
	}{
		{"unlock cancelled", func() ([]byte, error) { return w.unlock("my.key", false) }, nil, ""},
		{"unlock", func() ([]byte, error) { return w.unlock("my.key", false) }, []string{"secret"}, "secret"},
		{"unlock retry", func() ([]byte, error) { return w.unlock("my.key", true) }, []string{"again"}, "again"},
		{"create", w.create, []string{"Battery-canoe 42", "Battery-canoe 42"}, "Battery-canoe 42"},
	}
	for _, c := range direct {
		done := make(chan error, 1)
		go answerDialog(c.values, done)
		secret, err := c.open()
		if helper := <-done; helper != nil {
			report(t, "%s: %v (dialog returned %v)", c.name, helper, err)
		}
		switch {
		case c.values == nil && !errors.Is(err, context.Canceled):
			report(t, "%s: got %v, want cancelled", c.name, err)
		case c.values != nil && (err != nil || string(secret) != c.want):
			report(t, "%s: got %q, %v", c.name, secret, err)
		}
	}

	// Typing a name without an extension in the save dialog must still give
	// a file with the right extension.
	dir := t.TempDir()
	saved := make(chan error, 1)
	go func() {
		findWindow := user.NewProc("FindWindowW")
		for range 200 {
			time.Sleep(50 * time.Millisecond)
			dialog, _, _ := findWindow.Call(0, uintptr(unsafe.Pointer(wide("Save test"))))
			if dialog == 0 {
				continue
			}
			time.Sleep(300 * time.Millisecond)
			procSend.Call(dialog, 0x0468, 0x047C, uintptr(unsafe.Pointer(wide("plain")))) // CDM_SETCONTROLTEXT, file name box
			user.NewProc("PostMessageW").Call(dialog, wmCommand, 1, 0)
			saved <- nil
			return
		}
		saved <- errors.New("the save dialog never appeared")
	}()
	path := withExtension(w.save("Save test", dir, "report.docx"), ".docx")
	if err := <-saved; err != nil {
		report(t, "save: %v", err)
	}
	if want := filepath.Join(dir, "plain.docx"); !strings.EqualFold(path, want) {
		report(t, "save: got %q, want %q", path, want)
	}

	// The app opens the dialog from its timer, inside the main window's
	// message handling, so check that path too.
	j := &job{operations: []operation{{source: "test.docx.eaf", decrypt: true}},
		done: make(chan error, 1), progress: make(chan jobProgress, 1), prompts: make(chan promptRequest)}
	app.job = j
	reply := make(chan promptResult, 1)
	go func() { j.prompts <- promptRequest{PromptUnlock, reply} }()
	done := make(chan error, 1)
	go answerDialog([]string{"from the timer"}, done)
	getMessage := user.NewProc("GetMessageW")
	translate := user.NewProc("TranslateMessage")
	dispatch := user.NewProc("DispatchMessageW")
	var message winMessage
	deadline := time.Now().Add(15 * time.Second)
	for {
		select {
		case result := <-reply:
			if helper := <-done; helper != nil {
				report(t, "timer: %v (dialog returned %v)", helper, result.err)
			}
			if result.err != nil || string(result.value) != "from the timer" {
				report(t, "timer: got %q, %v", result.value, result.err)
			}
			return
		default:
		}
		if time.Now().After(deadline) {
			report(t, "timer: no answer; window says %q", app.status)
		}
		if result, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0); int32(result) <= 0 {
			report(t, "timer: message loop ended")
		}
		translate.Call(uintptr(unsafe.Pointer(&message)))
		dispatch.Call(uintptr(unsafe.Pointer(&message)))
	}
}
