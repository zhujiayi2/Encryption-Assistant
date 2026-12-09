//go:build !loong64

package client

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"runtime"
	"unsafe"

	"github.com/ebitengine/purego"
)

type gtkWindow struct {
	window, label uintptr
	lib           uintptr
	controls      []uintptr
	nativeNew     func(string, uintptr, int32, string, string) uintptr
	nativeRun     func(uintptr) int32
	nativeDestroy func(uintptr)
	getName       func(uintptr) *byte
	setName       func(uintptr, string)
	length        func(*byte) uintptr
	unref         func(uintptr)
	free          func(*byte)
	setLabel      func(uintptr, string)
	setSensitive  func(uintptr, int32)
}

func runWindow(app *workflow) error {
	lib, err := purego.Dlopen("libgtk-3.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return fmt.Errorf("加载 GTK 3 失败: %w", err)
	}
	var initCheck func(uintptr, uintptr) int32
	var windowNew func(int32) uintptr
	var windowTitle func(uintptr, string)
	var windowSize func(uintptr, int32, int32)
	var containerAdd func(uintptr, uintptr)
	var border func(uintptr, uint32)
	var boxNew func(int32, int32) uintptr
	var pack func(uintptr, uintptr, int32, int32, uint32)
	var labelNew, buttonNew func(string) uintptr
	var wrap func(uintptr, int32)
	var connect func(uintptr, string, uintptr, uintptr, uintptr, int32) uint64
	var timeout func(uint32, uintptr, uintptr) uint32
	var show func(uintptr)
	var mainLoop, quit func()
	w := &gtkWindow{lib: lib}
	for _, binding := range []struct {
		name     string
		function any
	}{
		{"gtk_init_check", &initCheck}, {"gtk_window_new", &windowNew},
		{"gtk_window_set_title", &windowTitle}, {"gtk_window_set_default_size", &windowSize},
		{"gtk_container_add", &containerAdd}, {"gtk_container_set_border_width", &border},
		{"gtk_box_new", &boxNew}, {"gtk_box_pack_start", &pack}, {"gtk_label_new", &labelNew},
		{"gtk_button_new_with_label", &buttonNew}, {"gtk_label_set_line_wrap", &wrap},
		{"g_signal_connect_data", &connect}, {"g_timeout_add", &timeout},
		{"gtk_widget_show_all", &show}, {"gtk_main", &mainLoop}, {"gtk_main_quit", &quit},
		{"gtk_file_chooser_native_new", &w.nativeNew}, {"gtk_native_dialog_run", &w.nativeRun},
		{"gtk_native_dialog_destroy", &w.nativeDestroy}, {"gtk_file_chooser_get_filename", &w.getName},
		{"gtk_file_chooser_set_current_name", &w.setName}, {"strlen", &w.length}, {"g_object_unref", &w.unref},
		{"g_free", &w.free}, {"gtk_label_set_text", &w.setLabel}, {"gtk_widget_set_sensitive", &w.setSensitive},
	} {
		address, err := purego.Dlsym(lib, binding.name)
		if err != nil {
			return fmt.Errorf("GTK 3 缺少接口 %s: %w", binding.name, err)
		}
		purego.RegisterFunc(binding.function, address)
	}
	if initCheck(0, 0) == 0 {
		return errors.New("无法连接 Linux 桌面，请在图形会话中启动，或使用命令行")
	}
	w.window = windowNew(0)
	windowTitle(w.window, title)
	windowSize(w.window, 500, 340)
	if err := registerGTKDrop(w, app, connect); err != nil {
		return err
	}
	box := boxNew(1, 12)
	border(box, 22)
	containerAdd(w.window, box)
	pack(box, labelNew("AES-256-GCM · 本地文件加密"), 0, 0, 0)
	click := purego.NewCallback(func(_ uintptr, index uintptr) {
		app.action(int(index))
	})
	for index, name := range buttons {
		button := buttonNew(name)
		w.controls = append(w.controls, button)
		pack(box, button, 0, 0, 0)
		connect(button, "clicked", click, uintptr(index), 0, 0)
	}
	w.label = labelNew("选择或生成密钥，也可将文件拖入窗口。")
	wrap(w.label, 1)
	pack(box, w.label, 1, 1, 0)
	app.window = w
	w.enableControls(true)
	connect(w.window, "delete-event", purego.NewCallback(func(_, _, _ uintptr) int32 {
		if app.done != nil {
			return 1
		}
		quit()
		return 0
	}), 0, 0, 0)
	timeout(70, purego.NewCallback(func(_ uintptr) int32 {
		app.poll()
		return 1
	}), 0)
	show(w.window)
	mainLoop()
	return nil
}

func (w *gtkWindow) choose(title, name string, action int32) string {
	accept := "选择"
	if action == 1 {
		accept = "保存"
	}
	dialog := w.nativeNew(title, w.window, action, accept, "取消")
	defer w.unref(dialog)
	defer w.nativeDestroy(dialog)
	if action == 1 {
		w.setName(dialog, name)
	}
	if w.nativeRun(dialog) != -3 {
		return ""
	}
	path := w.getName(dialog)
	if path == nil {
		return ""
	}
	defer w.free(path)
	return string(unsafe.Slice(path, w.length(path)))
}

func (w *gtkWindow) pick(title string) string       { return w.choose(title, "", 0) }
func (w *gtkWindow) save(title, name string) string { return w.choose(title, name, 1) }
func (w *gtkWindow) status(text string)             { w.setLabel(w.label, text) }
func (w *gtkWindow) enableControls(enabled bool) {
	for index, control := range w.controls {
		var value int32
		if enabled != (index == cancelButton) {
			value = 1
		}
		w.setSensitive(control, value)
	}
}

func (w *gtkWindow) secret(title string) ([]byte, error) {
	var dialogNew, entryNew func() uintptr
	var label func(uintptr, string)
	var transient func(uintptr, uintptr)
	var modal, visibility, activatesDefault, defaultResponse func(uintptr, int32)
	var addButton func(uintptr, string, int32) uintptr
	var content func(uintptr) uintptr
	var add func(uintptr, uintptr)
	var run func(uintptr) int32
	var show, destroy, focus func(uintptr)
	var text func(uintptr) *byte
	var setText func(uintptr, string)
	for _, binding := range []struct {
		name     string
		function any
	}{
		{"gtk_dialog_new", &dialogNew}, {"gtk_entry_new", &entryNew}, {"gtk_window_set_title", &label},
		{"gtk_window_set_transient_for", &transient}, {"gtk_window_set_modal", &modal},
		{"gtk_entry_set_visibility", &visibility}, {"gtk_entry_set_activates_default", &activatesDefault},
		{"gtk_dialog_set_default_response", &defaultResponse}, {"gtk_dialog_add_button", &addButton},
		{"gtk_dialog_get_content_area", &content}, {"gtk_container_add", &add},
		{"gtk_dialog_run", &run}, {"gtk_widget_show_all", &show}, {"gtk_widget_destroy", &destroy},
		{"gtk_widget_grab_focus", &focus}, {"gtk_entry_get_text", &text}, {"gtk_entry_set_text", &setText},
	} {
		address, err := purego.Dlsym(w.lib, binding.name)
		if err != nil {
			return nil, err
		}
		purego.RegisterFunc(binding.function, address)
	}
	dialog := dialogNew()
	defer destroy(dialog)
	label(dialog, title)
	transient(dialog, w.window)
	modal(dialog, 1)
	entry := entryNew()
	visibility(entry, 0)
	add(content(dialog), entry)
	addButton(dialog, "确定", -5)
	addButton(dialog, "取消", -6)
	defaultResponse(dialog, -5)
	activatesDefault(entry, 1)
	show(dialog)
	focus(entry)
	if run(dialog) != -5 {
		return nil, context.Canceled
	}
	value := text(entry)
	secret := append([]byte(nil), unsafe.Slice(value, w.length(value))...)
	setText(entry, "")
	return secret, nil
}

type gtkTargetEntry struct {
	Name        *byte
	Flags, Info uint32
}

func registerGTKDrop(w *gtkWindow, app *workflow, connect func(uintptr, string, uintptr, uintptr, uintptr, int32) uint64) error {
	var destination func(uintptr, int32, *gtkTargetEntry, int32, int32)
	var uris func(uintptr) **byte
	var freeVector func(**byte)
	for _, binding := range []struct {
		name     string
		function any
	}{
		{"gtk_drag_dest_set", &destination}, {"gtk_selection_data_get_uris", &uris}, {"g_strfreev", &freeVector},
	} {
		address, err := purego.Dlsym(w.lib, binding.name)
		if err != nil {
			return err
		}
		purego.RegisterFunc(binding.function, address)
	}
	mime := []byte("text/uri-list\x00")
	target := gtkTargetEntry{Name: &mime[0]}
	destination(w.window, 7, &target, 1, 2)
	runtime.KeepAlive(mime)
	connect(w.window, "drag-data-received", purego.NewCallback(func(_ uintptr, _ uintptr, _ int32, _ int32, selection uintptr, _ uint32, _ uint32, _ uintptr) {
		vector := uris(selection)
		if vector == nil {
			return
		}
		defer freeVector(vector)
		var paths []string
		for index := 0; index <= 32; index++ {
			raw := *(**byte)(unsafe.Add(unsafe.Pointer(vector), uintptr(index)*unsafe.Sizeof(vector)))
			if raw == nil {
				break
			}
			if index == 32 {
				return
			}
			value, err := url.Parse(string(unsafe.Slice(raw, w.length(raw))))
			if err != nil || value.Scheme != "file" || (value.Host != "" && value.Host != "localhost") || value.RawQuery != "" || value.Fragment != "" {
				return
			}
			paths = append(paths, value.Path)
		}
		app.drop(paths)
	}), 0, 0, 0)
	return nil
}
