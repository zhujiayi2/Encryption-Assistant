//go:build !loong64

package client

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"html"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"unsafe"

	"github.com/ebitengine/purego"
)

const gtkCSS = `
.ea-window { background-color: mix(@theme_bg_color, @theme_base_color, 0.5); }
.ea-title { font-size: 20pt; font-weight: 800; }
.ea-detail, .ea-hint { color: alpha(@theme_fg_color, 0.68); }
.ea-hint { font-size: 9pt; }
.ea-card {
  background-color: @theme_base_color;
  border: 1px solid alpha(@theme_fg_color, 0.12);
  border-radius: 12px;
  padding: 14px 16px;
}
.ea-step { font-weight: 700; color: @theme_selected_bg_color; font-size: 10.5pt; }
.ea-name { font-weight: 700; font-size: 11.5pt; }
.ea-name-empty { font-weight: 400; font-style: italic; color: alpha(@theme_fg_color, 0.6); }
.ea-big { padding: 8px 26px; font-weight: 700; }
.ea-status { border-radius: 10px; padding: 10px 14px; }
.ea-guide { background-color: alpha(@theme_selected_bg_color, 0.10); }
.ea-busy { background-color: alpha(@theme_fg_color, 0.06); }
.ea-success { background-color: alpha(#2ec27e, 0.16); }
.ea-error { background-color: alpha(#e01b24, 0.14); }
.ea-rule-met { color: #26a269; }
.ea-rule-unmet { color: alpha(@theme_fg_color, 0.62); }
.ea-message { color: alpha(@theme_fg_color, 0.8); }
.ea-warning { color: #c01c28; font-weight: 700; }
`

var toneClasses = map[tone]string{toneGuide: "ea-guide", toneBusy: "ea-busy", toneSuccess: "ea-success", toneError: "ea-error"}

type gtkWindow struct {
	app    *workflow
	window uintptr
	lib    uintptr

	keyName, keyDetail, filesName, filesDetail uintptr
	status, statusBox, progress                uintptr
	controls                                   [buttonCount]uintptr
	lastTone                                   tone

	// Callbacks are created once (purego never frees them) and dispatch to
	// whichever dialog is open.
	changedCallback, toggledCallback uintptr
	onChanged, onToggled             func()

	gtk gtkAPI
}

type gtkAPI struct {
	boxNew                  func(int32, int32) uintptr
	pack                    func(uintptr, uintptr, int32, int32, uint32)
	packEnd                 func(uintptr, uintptr, int32, int32, uint32)
	labelNew                func(string) uintptr
	setMarkup               func(uintptr, string)
	setText                 func(uintptr, string)
	wrap                    func(uintptr, int32)
	xalign                  func(uintptr, float32)
	maxWidth                func(uintptr, int32)
	buttonNew               func(string) uintptr
	styleContext            func(uintptr) uintptr
	addClass, removeClass   func(uintptr, string)
	setSensitive            func(uintptr, int32)
	setVisible              func(uintptr, int32)
	noShowAll               func(uintptr, int32)
	halign                  func(uintptr, int32)
	fraction                func(uintptr, float64)
	progressNew             func() uintptr
	containerAdd            func(uintptr, uintptr)
	border                  func(uintptr, uint32)
	connect                 func(uintptr, string, uintptr, uintptr, uintptr, int32) uint64
	length                  func(*byte) uintptr
	nativeNew               func(string, uintptr, int32, string, string) uintptr
	nativeRun               func(uintptr) int32
	nativeDestroy           func(uintptr)
	selectMultiple          func(uintptr, int32)
	currentFolder           func(uintptr, string) int32
	getName                 func(uintptr) *byte
	getNames                func(uintptr) *gslist
	setName                 func(uintptr, string)
	unref                   func(uintptr)
	free                    func(unsafe.Pointer)
	slistFree               func(*gslist)
	dialogNew               func() uintptr
	windowTitle             func(uintptr, string)
	transient               func(uintptr, uintptr)
	modal, resizable        func(uintptr, int32)
	addButton               func(uintptr, string, int32) uintptr
	defaultResponse         func(uintptr, int32)
	responseSensitive       func(uintptr, int32, int32)
	contentArea             func(uintptr) uintptr
	dialogRun               func(uintptr) int32
	showAll, destroy, focus func(uintptr)
	entryNew                func() uintptr
	entryVisibility         func(uintptr, int32)
	entryActivates          func(uintptr, int32)
	entryText               func(uintptr) *byte
	entrySetText            func(uintptr, string)
	checkNew                func(string) uintptr
	toggleActive            func(uintptr) int32
	boxSpacing              func(uintptr, int32)
	marginTop, marginBottom func(uintptr, int32)
}

type gslist struct {
	data unsafe.Pointer
	next *gslist
}

func (g *gtkAPI) bindings() []binding {
	return []binding{
		{"gtk_box_new", &g.boxNew}, {"gtk_box_pack_start", &g.pack}, {"gtk_box_pack_end", &g.packEnd},
		{"gtk_label_new", &g.labelNew}, {"gtk_label_set_markup", &g.setMarkup}, {"gtk_label_set_text", &g.setText},
		{"gtk_label_set_line_wrap", &g.wrap}, {"gtk_label_set_xalign", &g.xalign},
		{"gtk_label_set_max_width_chars", &g.maxWidth}, {"gtk_button_new_with_label", &g.buttonNew},
		{"gtk_widget_get_style_context", &g.styleContext}, {"gtk_style_context_add_class", &g.addClass},
		{"gtk_style_context_remove_class", &g.removeClass}, {"gtk_widget_set_sensitive", &g.setSensitive},
		{"gtk_widget_set_visible", &g.setVisible}, {"gtk_widget_set_no_show_all", &g.noShowAll},
		{"gtk_widget_set_halign", &g.halign}, {"gtk_progress_bar_set_fraction", &g.fraction},
		{"gtk_progress_bar_new", &g.progressNew}, {"gtk_container_add", &g.containerAdd},
		{"gtk_container_set_border_width", &g.border}, {"g_signal_connect_data", &g.connect}, {"strlen", &g.length},
		{"gtk_file_chooser_native_new", &g.nativeNew}, {"gtk_native_dialog_run", &g.nativeRun},
		{"gtk_native_dialog_destroy", &g.nativeDestroy}, {"gtk_file_chooser_set_select_multiple", &g.selectMultiple},
		{"gtk_file_chooser_set_current_folder", &g.currentFolder}, {"gtk_file_chooser_get_filename", &g.getName},
		{"gtk_file_chooser_get_filenames", &g.getNames}, {"gtk_file_chooser_set_current_name", &g.setName},
		{"g_object_unref", &g.unref}, {"g_free", &g.free}, {"g_slist_free", &g.slistFree},
		{"gtk_dialog_new", &g.dialogNew}, {"gtk_window_set_title", &g.windowTitle},
		{"gtk_window_set_transient_for", &g.transient}, {"gtk_window_set_modal", &g.modal},
		{"gtk_window_set_resizable", &g.resizable}, {"gtk_dialog_add_button", &g.addButton},
		{"gtk_dialog_set_default_response", &g.defaultResponse},
		{"gtk_dialog_set_response_sensitive", &g.responseSensitive}, {"gtk_dialog_get_content_area", &g.contentArea},
		{"gtk_dialog_run", &g.dialogRun}, {"gtk_widget_show_all", &g.showAll}, {"gtk_widget_destroy", &g.destroy},
		{"gtk_widget_grab_focus", &g.focus}, {"gtk_entry_new", &g.entryNew},
		{"gtk_entry_set_visibility", &g.entryVisibility}, {"gtk_entry_set_activates_default", &g.entryActivates},
		{"gtk_entry_get_text", &g.entryText}, {"gtk_entry_set_text", &g.entrySetText},
		{"gtk_check_button_new_with_label", &g.checkNew}, {"gtk_toggle_button_get_active", &g.toggleActive},
		{"gtk_box_set_spacing", &g.boxSpacing}, {"gtk_widget_set_margin_top", &g.marginTop},
		{"gtk_widget_set_margin_bottom", &g.marginBottom},
	}
}

type binding struct {
	name     string
	function any
}

func bind(lib uintptr, list []binding) error {
	for _, b := range list {
		address, err := purego.Dlsym(lib, b.name)
		if err != nil {
			return fmt.Errorf("GTK 3 is missing %s: %w", b.name, err)
		}
		purego.RegisterFunc(b.function, address)
	}
	return nil
}

//go:embed icon.png
var iconPNG []byte

// iconPath writes the app icon to the user's cache folder for GTK to load.
func iconPath() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	path := filepath.Join(dir, "encryption-assistant", "icon.png")
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, iconPNG) {
		return path
	}
	if os.MkdirAll(filepath.Dir(path), 0o700) != nil || os.WriteFile(path, iconPNG, 0o600) != nil {
		return ""
	}
	return path
}

func runWindow(app *workflow) error {
	uiLanguage = supportedLanguage(linuxLocale(os.Getenv))
	lib, err := purego.Dlopen("libgtk-3.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return fmt.Errorf("could not load GTK 3, which the desktop app needs (the command line still works): %w", err)
	}
	var (
		initCheck   func(uintptr, uintptr) int32
		windowNew   func(int32) uintptr
		windowSize  func(uintptr, int32, int32)
		position    func(uintptr, int32)
		timeout     func(uint32, uintptr, uintptr) uint32
		mainLoop    func()
		quit        func()
		cssNew      func() uintptr
		cssLoad     func(uintptr, string, int64, uintptr) int32
		screen      func() uintptr
		addProvider func(uintptr, uintptr, uint32)
		iconName    func(uintptr, string)
		iconFile    func(string, uintptr) int32
	)
	w := &gtkWindow{app: app, lib: lib}
	list := append(w.gtk.bindings(),
		binding{"gtk_init_check", &initCheck}, binding{"gtk_window_new", &windowNew},
		binding{"gtk_window_set_default_size", &windowSize}, binding{"gtk_window_set_position", &position},
		binding{"g_timeout_add", &timeout}, binding{"gtk_main", &mainLoop}, binding{"gtk_main_quit", &quit},
		binding{"gtk_css_provider_new", &cssNew}, binding{"gtk_css_provider_load_from_data", &cssLoad},
		binding{"gdk_screen_get_default", &screen},
		binding{"gtk_style_context_add_provider_for_screen", &addProvider},
		binding{"gtk_window_set_icon_name", &iconName},
		binding{"gtk_window_set_default_icon_from_file", &iconFile},
	)
	if err := bind(lib, list); err != nil {
		return err
	}
	if initCheck(0, 0) == 0 {
		return errors.New("could not open a window. Start the app from a desktop session, or use the command line (encryption-assistant --help)")
	}
	g := &w.gtk
	provider := cssNew()
	cssLoad(provider, gtkCSS, -1, 0)
	addProvider(screen(), provider, 600)

	w.window = windowNew(0)
	g.windowTitle(w.window, uiText(appTitle))
	// Use the icon built into the program, so it also shows when the app
	// was not installed from the .deb package.
	if path := iconPath(); path == "" || iconFile(path, 0) == 0 {
		iconName(w.window, "encryption-assistant")
	}
	windowSize(w.window, 600, 0)
	position(w.window, 1)
	w.class(w.window, "ea-window")
	if err := registerGTKDrop(w, app); err != nil {
		return err
	}
	w.changedCallback = purego.NewCallback(func(_, _ uintptr) {
		if w.onChanged != nil {
			w.onChanged()
		}
	})
	w.toggledCallback = purego.NewCallback(func(_, _ uintptr) {
		if w.onToggled != nil {
			w.onToggled()
		}
	})

	root := g.boxNew(1, 14)
	g.border(root, 22)
	g.containerAdd(w.window, root)

	title := w.label("", "ea-title")
	g.setText(title, uiText(appTitle))
	g.pack(root, title, 0, 0, 0)

	click := purego.NewCallback(func(_ uintptr, index uintptr) {
		app.action(int(index))
	})
	button := func(row uintptr, index int, classes ...string) {
		b := g.buttonNew(uiText(buttonLabels[index]))
		for _, c := range classes {
			w.class(b, c)
		}
		g.connect(b, "clicked", click, uintptr(index), 0, 0)
		g.pack(row, b, 0, 0, 0)
		w.controls[index] = b
	}

	card := func(heading, hint string) (body, name, detail, row uintptr) {
		body = g.boxNew(1, 6)
		w.class(body, "ea-card")
		g.pack(root, body, 0, 0, 0)
		g.pack(body, w.label(heading, "ea-step"), 0, 0, 0)
		name = w.label("", "ea-name")
		g.pack(body, name, 0, 0, 0)
		detail = w.label("", "ea-detail")
		g.noShowAll(detail, 1)
		g.pack(body, detail, 0, 0, 0)
		row = g.boxNew(0, 8)
		g.marginTop(row, 6)
		g.pack(body, row, 0, 0, 0)
		if hint != "" {
			h := w.label(hint, "ea-hint")
			g.marginTop(h, 4)
			g.pack(body, h, 0, 0, 0)
		}
		return
	}

	var keyRow, filesRow uintptr
	_, w.keyName, w.keyDetail, keyRow = card(uiText(keyHeading), "")
	button(keyRow, buttonChooseKey)
	button(keyRow, buttonCreateKey)

	_, w.filesName, w.filesDetail, filesRow = card(uiText(filesHeading), uiText(filesHint))
	button(filesRow, buttonAddFiles)
	button(filesRow, buttonAddFolder)
	button(filesRow, buttonClear)

	actionCard := g.boxNew(1, 6)
	w.class(actionCard, "ea-card")
	g.pack(root, actionCard, 0, 0, 0)
	g.pack(actionCard, w.label(uiText(actionHeading), "ea-step"), 0, 0, 0)
	actionRow := g.boxNew(0, 10)
	g.marginTop(actionRow, 4)
	g.pack(actionCard, actionRow, 0, 0, 0)
	button(actionRow, buttonEncrypt, "suggested-action", "ea-big")
	button(actionRow, buttonDecrypt, "ea-big")

	w.statusBox = g.boxNew(1, 8)
	w.class(w.statusBox, "ea-status")
	g.pack(root, w.statusBox, 0, 0, 0)
	statusRow := g.boxNew(0, 12)
	g.pack(w.statusBox, statusRow, 0, 0, 0)
	w.status = w.label("", "")
	g.pack(statusRow, w.status, 1, 1, 0)
	cancel := g.buttonNew(uiText(buttonLabels[buttonCancel]))
	w.class(cancel, "destructive-action")
	g.connect(cancel, "clicked", click, uintptr(buttonCancel), 0, 0)
	g.noShowAll(cancel, 1)
	g.packEnd(statusRow, cancel, 0, 0, 0)
	w.controls[buttonCancel] = cancel
	w.progress = g.progressNew()
	g.noShowAll(w.progress, 1)
	g.pack(w.statusBox, w.progress, 0, 0, 0)
	w.lastTone = -1

	app.window = w
	app.refresh()
	g.connect(w.window, "delete-event", purego.NewCallback(func(_, _, _ uintptr) int32 {
		if app.busy() {
			app.say(toneBusy, uiText("Please wait for the current task to finish, or click Cancel first."))
			return 1
		}
		quit()
		return 0
	}), 0, 0, 0)
	timeout(70, purego.NewCallback(func(_ uintptr) int32 {
		app.poll()
		return 1
	}), 0)
	g.showAll(w.window)
	mainLoop()
	return nil
}

func (w *gtkWindow) class(widget uintptr, name string) {
	if name != "" {
		w.gtk.addClass(w.gtk.styleContext(widget), name)
	}
}

func (w *gtkWindow) label(text, class string) uintptr {
	g := &w.gtk
	l := g.labelNew(text)
	g.wrap(l, 1)
	g.xalign(l, 0)
	g.maxWidth(l, 64)
	w.class(l, class)
	return l
}

func (w *gtkWindow) render(v view) {
	g := &w.gtk
	g.setText(w.keyName, v.keyName)
	g.setText(w.keyDetail, v.keyDetail)
	g.setText(w.filesName, v.filesTitle)
	g.setText(w.filesDetail, v.filesBody)
	g.setVisible(w.keyDetail, boolInt(v.keyDetail != ""))
	g.setVisible(w.filesDetail, boolInt(v.filesBody != ""))
	for label, filled := range map[uintptr]bool{w.keyName: v.keyReady, w.filesName: v.filesReady} {
		ctx := g.styleContext(label)
		if filled {
			g.removeClass(ctx, "ea-name-empty")
		} else {
			g.addClass(ctx, "ea-name-empty")
		}
	}
	g.setMarkup(w.status, html.EscapeString(v.status))
	if v.tone != w.lastTone {
		ctx := g.styleContext(w.statusBox)
		for _, c := range toneClasses {
			g.removeClass(ctx, c)
		}
		g.addClass(ctx, toneClasses[v.tone])
		w.lastTone = v.tone
	}
	for i, control := range w.controls {
		var on int32
		if v.enabled[i] {
			on = 1
		}
		g.setSensitive(control, on)
	}
	g.setVisible(w.controls[buttonCancel], boolInt(v.progress >= 0))
	g.setVisible(w.progress, boolInt(v.progress >= 0))
	if v.progress >= 0 {
		g.fraction(w.progress, float64(v.progress)/100)
	}
}

func boolInt(b bool) int32 {
	if b {
		return 1
	}
	return 0
}

func (w *gtkWindow) chooser(title string, action int32, accept string) uintptr {
	return w.gtk.nativeNew(title, w.window, action, accept, uiText("Cancel"))
}

func (w *gtkWindow) finish(dialog uintptr) {
	w.gtk.nativeDestroy(dialog)
	w.gtk.unref(dialog)
}

func (w *gtkWindow) filename(dialog uintptr) string {
	path := w.gtk.getName(dialog)
	if path == nil {
		return ""
	}
	defer w.gtk.free(unsafe.Pointer(path))
	return string(unsafe.Slice(path, w.gtk.length(path)))
}

func (w *gtkWindow) pickKey(title string) string {
	dialog := w.chooser(title, 0, uiText("Use this key"))
	defer w.finish(dialog)
	if w.gtk.nativeRun(dialog) != -3 {
		return ""
	}
	return w.filename(dialog)
}

func (w *gtkWindow) pickFiles(title string) []string {
	dialog := w.chooser(title, 0, uiText("Add"))
	defer w.finish(dialog)
	w.gtk.selectMultiple(dialog, 1)
	if w.gtk.nativeRun(dialog) != -3 {
		return nil
	}
	list := w.gtk.getNames(dialog)
	defer w.gtk.slistFree(list)
	var paths []string
	for item := list; item != nil; item = item.next {
		raw := (*byte)(item.data)
		paths = append(paths, string(unsafe.Slice(raw, w.gtk.length(raw))))
		w.gtk.free(item.data)
	}
	return paths
}

func (w *gtkWindow) pickFolder(title, start string) string {
	dialog := w.chooser(title, 2, uiText("Select folder"))
	defer w.finish(dialog)
	if start != "" {
		w.gtk.currentFolder(dialog, start)
	}
	if w.gtk.nativeRun(dialog) != -3 {
		return ""
	}
	return w.filename(dialog)
}

func (w *gtkWindow) save(title, dir, name string) string {
	dialog := w.chooser(title, 1, uiText("Save"))
	defer w.finish(dialog)
	if dir != "" {
		w.gtk.currentFolder(dialog, dir)
	}
	w.gtk.setName(dialog, name)
	if w.gtk.nativeRun(dialog) != -3 {
		return ""
	}
	return w.filename(dialog)
}

// passphraseDialog builds a modal dialog with the given passphrase entries.
type passphraseDialog struct {
	dialog, body, message uintptr
	entries               []uintptr
}

func (w *gtkWindow) newPassphraseDialog(title, heading, message, accept string, fields []string) *passphraseDialog {
	g := &w.gtk
	d := &passphraseDialog{dialog: g.dialogNew()}
	g.windowTitle(d.dialog, title)
	g.transient(d.dialog, w.window)
	g.modal(d.dialog, 1)
	g.resizable(d.dialog, 0)
	g.addButton(d.dialog, uiText("Cancel"), -6)
	ok := g.addButton(d.dialog, accept, -5)
	w.class(ok, "suggested-action")
	g.defaultResponse(d.dialog, -5)
	content := g.contentArea(d.dialog)
	d.body = g.boxNew(1, 8)
	g.border(d.body, 18)
	g.pack(content, d.body, 1, 1, 0)
	h := w.label(heading, "ea-name")
	g.maxWidth(h, 48)
	g.pack(d.body, h, 0, 0, 0)
	d.message = w.label(message, "ea-message")
	g.maxWidth(d.message, 48)
	g.pack(d.body, d.message, 0, 0, 0)
	for _, field := range fields {
		l := w.label(field, "")
		g.marginTop(l, 6)
		g.pack(d.body, l, 0, 0, 0)
		entry := g.entryNew()
		g.entryVisibility(entry, 0)
		g.entryActivates(entry, 1)
		g.connect(entry, "changed", w.changedCallback, 0, 0, 0)
		g.pack(d.body, entry, 0, 0, 0)
		d.entries = append(d.entries, entry)
	}
	return d
}

func (w *gtkWindow) addShowToggle(d *passphraseDialog) {
	g := &w.gtk
	check := g.checkNew(uiText("Show passphrase"))
	g.connect(check, "toggled", w.toggledCallback, 0, 0, 0)
	g.pack(d.body, check, 0, 0, 0)
	w.onToggled = func() {
		for _, e := range d.entries {
			g.entryVisibility(e, g.toggleActive(check))
		}
	}
}

func (w *gtkWindow) entryValue(entry uintptr) []byte {
	value := w.gtk.entryText(entry)
	return append([]byte(nil), unsafe.Slice(value, w.gtk.length(value))...)
}

func (w *gtkWindow) unlock(keyName string, retry bool) ([]byte, error) {
	d := w.newPassphraseDialog(uiText("Unlock key"), uiText("Unlock your key"), unlockMessage(keyName, retry), uiText("Unlock"), []string{uiText("Passphrase")})
	if retry {
		w.class(d.message, "ea-warning")
	}
	w.addShowToggle(d)
	w.onChanged = func() {
		w.gtk.responseSensitive(d.dialog, -5, boolInt(w.gtk.length(w.gtk.entryText(d.entries[0])) > 0))
	}
	w.onChanged()
	var secret []byte
	if !w.runWith(d, func() { secret = w.entryValue(d.entries[0]) }) {
		return nil, context.Canceled
	}
	return secret, nil
}

// runWith runs the dialog and, if accepted, reads values before the entries
// are cleared.
func (w *gtkWindow) runWith(d *passphraseDialog, read func()) bool {
	g := &w.gtk
	defer func() {
		w.onChanged, w.onToggled = nil, nil
		for _, e := range d.entries {
			g.entrySetText(e, "")
		}
		g.destroy(d.dialog)
	}()
	g.showAll(d.dialog)
	g.focus(d.entries[0])
	if g.dialogRun(d.dialog) != -5 {
		return false
	}
	read()
	return true
}

func (w *gtkWindow) create() ([]byte, error) {
	g := &w.gtk
	d := w.newPassphraseDialog(uiText("Create a passphrase"), uiText("Protect your new key"), uiText(createIntro), uiText("Create key"),
		[]string{uiText("Passphrase"), uiText("Type it again to confirm")})
	needs := w.label(uiText("Your passphrase needs:"), "")
	g.marginTop(needs, 8)
	g.pack(d.body, needs, 0, 0, 0)
	rules, _ := passphraseStatus(nil, nil)
	labels := make([]uintptr, len(rules))
	for i := range rules {
		labels[i] = w.label("", "")
		g.pack(d.body, labels[i], 0, 0, 0)
	}
	w.addShowToggle(d)
	w.onChanged = func() {
		first, second := w.entryValue(d.entries[0]), w.entryValue(d.entries[1])
		rules, ok := passphraseStatus(first, second)
		clear(first)
		clear(second)
		for i, rule := range rules {
			mark, class, drop := "○  ", "ea-rule-unmet", "ea-rule-met"
			if rule.Met {
				mark, class, drop = "✓  ", "ea-rule-met", "ea-rule-unmet"
			}
			g.setText(labels[i], mark+rule.Label)
			ctx := g.styleContext(labels[i])
			g.removeClass(ctx, drop)
			g.addClass(ctx, class)
		}
		g.responseSensitive(d.dialog, -5, boolInt(ok))
	}
	w.onChanged()
	var secret []byte
	ok := w.runWith(d, func() {
		first, second := w.entryValue(d.entries[0]), w.entryValue(d.entries[1])
		defer clear(second)
		if _, valid := passphraseStatus(first, second); valid {
			secret = first
		} else {
			clear(first)
		}
	})
	if !ok || secret == nil {
		return nil, context.Canceled
	}
	return secret, nil
}

type gtkTargetEntry struct {
	Name        *byte
	Flags, Info uint32
}

func registerGTKDrop(w *gtkWindow, app *workflow) error {
	var destination func(uintptr, int32, *gtkTargetEntry, int32, int32)
	var uris func(uintptr) **byte
	var freeVector func(**byte)
	if err := bind(w.lib, []binding{
		{"gtk_drag_dest_set", &destination}, {"gtk_selection_data_get_uris", &uris}, {"g_strfreev", &freeVector},
	}); err != nil {
		return err
	}
	mime := []byte("text/uri-list\x00")
	target := gtkTargetEntry{Name: &mime[0]}
	destination(w.window, 7, &target, 1, 2)
	runtime.KeepAlive(mime)
	w.gtk.connect(w.window, "drag-data-received", purego.NewCallback(func(_ uintptr, _ uintptr, _ int32, _ int32, selection uintptr, _ uint32, _ uint32, _ uintptr) {
		vector := uris(selection)
		if vector == nil {
			return
		}
		defer freeVector(vector)
		var paths []string
		for index := 0; index <= maxItems; index++ {
			raw := *(**byte)(unsafe.Add(unsafe.Pointer(vector), uintptr(index)*unsafe.Sizeof(vector)))
			if raw == nil {
				break
			}
			if index == maxItems {
				app.say(toneError, uiFormat("You can drop up to %d items at a time.", maxItems))
				return
			}
			value, err := url.Parse(string(unsafe.Slice(raw, w.gtk.length(raw))))
			if err != nil || value.Scheme != "file" || (value.Host != "" && value.Host != "localhost") || value.RawQuery != "" || value.Fragment != "" {
				return
			}
			paths = append(paths, value.Path)
		}
		app.drop(paths)
	}), 0, 0, 0)
	return nil
}

func (w *gtkWindow) confirmZip() bool {
	g := &w.gtk
	dialog := g.dialogNew()
	defer g.destroy(dialog)
	g.windowTitle(dialog, uiText(zipTitle))
	g.transient(dialog, w.window)
	g.modal(dialog, 1)
	g.addButton(dialog, uiText("Save separately"), -9)
	g.addButton(dialog, uiText("Package as ZIP"), -8)
	g.defaultResponse(dialog, -9)
	label := w.label(uiText(zipQuestion), "")
	g.maxWidth(label, 48)
	content := g.contentArea(dialog)
	g.border(content, 18)
	g.pack(content, label, 0, 0, 0)
	g.showAll(dialog)
	return g.dialogRun(dialog) == -8
}
