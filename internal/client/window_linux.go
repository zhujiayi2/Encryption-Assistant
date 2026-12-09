package client

import (
	"errors"
	"fmt"
	"unsafe"

	"github.com/ebitengine/purego"
)

type gtkWindow struct {
	window, label uintptr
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
	w := &gtkWindow{}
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
	windowSize(w.window, 500, 260)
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
	w.label = labelNew("请选择或生成密钥。")
	wrap(w.label, 1)
	pack(box, w.label, 1, 1, 0)
	app.window = w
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
	for _, control := range w.controls {
		var value int32
		if enabled {
			value = 1
		}
		w.setSensitive(control, value)
	}
}
