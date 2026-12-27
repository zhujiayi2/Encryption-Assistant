//go:build !loong64

package client

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"os"
	"runtime"
	"slices"
	"strconv"
	"unsafe"

	"github.com/ebitengine/purego"
)

const gtkCSS = `
.ea-window {
  background-image: linear-gradient(145deg, alpha(#4f89e4, 0.24), alpha(#8f95e6, 0.09) 46%, alpha(#47b7b2, 0.18));
}
.ea-title { font-size: 21pt; font-weight: 700; }
.ea-icon { color: #ffffff; background-color: #2257cc; border-radius: 9px; padding: 8px; }
.ea-detail { color: alpha(@theme_fg_color, 0.72); font-size: 10pt; }
.ea-hint { color: @theme_fg_color; font-size: 10pt; background: alpha(@theme_selected_bg_color, 0.12); border-radius: 6px; padding: 6px 10px; }
.ea-card, .ea-toolbar {
  background-image: linear-gradient(155deg, alpha(@theme_bg_color, 0.90), alpha(@theme_bg_color, 0.58));
  border: 1px solid alpha(@theme_fg_color, 0.15);
  border-radius: 12px;
  box-shadow: inset 0 1px 0 alpha(#ffffff, 0.56), 0 2px 5px alpha(#264365, 0.09);
}
.ea-card { padding: 16px; }
.ea-toolbar { padding: 8px 15px; }
.ea-heading { font-weight: 700; font-size: 12pt; }
.ea-name { font-weight: 600; font-size: 11pt; }
.ea-file-list { border: 1px solid alpha(@theme_fg_color, 0.16); }
.ea-file-list header button:disabled, .ea-file-list header button:disabled label { color: @theme_fg_color; }
.ea-file-list treeview, .ea-control, .ea-naming, .ea-combo button { font-size: 11pt; }
.ea-status { border-radius: 9px; padding: 10px 13px; }
.ea-message-text { font-size: 11pt; }
.ea-guide { background-color: alpha(@theme_bg_color, 0.65); }
.ea-busy { background-color: alpha(@theme_selected_bg_color, 0.13); }
.ea-success { background-color: alpha(#2ec27e, 0.16); }
.ea-error { background-color: alpha(#e01b24, 0.14); }
.ea-rule-met { color: #26a269; }
.ea-rule-unmet { color: alpha(@theme_fg_color, 0.62); }
.ea-message { color: alpha(@theme_fg_color, 0.8); }
.ea-warning { color: #c01c28; font-weight: 700; }
`

const gTypeString = 16 << 2 // G_TYPE_STRING

var toneClasses = map[tone]string{toneGuide: "ea-guide", toneBusy: "ea-busy", toneSuccess: "ea-success", toneError: "ea-error"}

type gtkWindow struct {
	app    *workflow
	window uintptr
	lib    uintptr

	keyName, keyDetail, filesName, fileList uintptr
	fileStore, fileSelection, removeButton  uintptr
	naming                                  uintptr
	canRemove                               bool
	files                                   []fileRow
	status, statusBox, progress             uintptr
	controls                                [buttonCount]uintptr
	lastTone                                tone

	// Callbacks are created once (purego never frees them) and dispatch to
	// whichever dialog is open.
	changedCallback, toggledCallback uintptr
	onChanged, onToggled             func()

	gtk gtkAPI
}

type gtkAPI struct {
	imageFromIcon    func(string, int32) uintptr
	scrollNew        func(uintptr, uintptr) uintptr
	scrollPolicy     func(uintptr, int32, int32)
	minContentHeight func(uintptr, int32)
	overlayScrolling func(uintptr, int32)
	storeNew         func(int32, *uintptr) uintptr
	storeClear       func(uintptr)
	storeAppend      func(uintptr, *gtkTreeIter)
	storeSet         func(uintptr, *gtkTreeIter, int32, *gtkValue)
	valueInit        func(*gtkValue, uintptr) uintptr
	valueString      func(*gtkValue, string)
	valueUnset       func(*gtkValue)
	treeNew          func(uintptr) uintptr
	treeSelection    func(uintptr) uintptr
	treeColumnNew    func() uintptr
	treeAppendColumn func(uintptr, uintptr) int32
	columnTitle      func(uintptr, string)
	columnSizing     func(uintptr, int32)
	columnMinWidth   func(uintptr, int32)
	columnPack       func(uintptr, uintptr, int32)
	columnAttribute  func(uintptr, uintptr, string, int32)
	cellTextNew      func() uintptr
	selectionMode    func(uintptr, int32)
	selectedRows     func(uintptr, uintptr) *gtkList
	selectPath       func(uintptr, uintptr)
	listFree         func(*gtkList)
	pathIndices      func(uintptr) *int32
	pathFree         func(uintptr)
	pathNew          func(string) uintptr
	ellipsize        func(uintptr, int32)
	tooltip          func(uintptr, string)

	boxNew                  func(int32, int32) uintptr
	pack                    func(uintptr, uintptr, int32, int32, uint32)
	packEnd                 func(uintptr, uintptr, int32, int32, uint32)
	labelNew                func(string) uintptr
	labelFor                func(uintptr, uintptr)
	setText                 func(uintptr, string)
	wrap                    func(uintptr, int32)
	xalign                  func(uintptr, float32)
	maxWidth                func(uintptr, int32)
	buttonNew               func(string) uintptr
	buttonLabel             func(uintptr, string)
	comboNew                func() uintptr
	comboAppend             func(uintptr, string)
	comboSet                func(uintptr, int32)
	comboActive             func(uintptr) int32
	styleContext            func(uintptr) uintptr
	addClass, removeClass   func(uintptr, string)
	setSensitive            func(uintptr, int32)
	setVisible              func(uintptr, int32)
	noShowAll               func(uintptr, int32)
	halign, valign          func(uintptr, int32)
	sizeRequest             func(uintptr, int32, int32)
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

type gtkTreeIter struct {
	stamp int32
	data  [3]uintptr
}

type gtkValue struct {
	kind uintptr
	data [2]uint64
}

type gtkList struct {
	data           unsafe.Pointer
	next, previous *gtkList
}

type gslist struct {
	data unsafe.Pointer
	next *gslist
}

func (g *gtkAPI) bindings() []binding {
	return []binding{
		{"gtk_image_new_from_icon_name", &g.imageFromIcon},
		{"gtk_scrolled_window_new", &g.scrollNew},
		{"gtk_scrolled_window_set_policy", &g.scrollPolicy},
		{"gtk_scrolled_window_set_min_content_height", &g.minContentHeight},
		{"gtk_scrolled_window_set_overlay_scrolling", &g.overlayScrolling},
		{"gtk_list_store_newv", &g.storeNew}, {"gtk_list_store_clear", &g.storeClear},
		{"gtk_list_store_append", &g.storeAppend}, {"gtk_list_store_set_value", &g.storeSet},
		{"g_value_init", &g.valueInit}, {"g_value_set_string", &g.valueString}, {"g_value_unset", &g.valueUnset},
		{"gtk_tree_view_new_with_model", &g.treeNew}, {"gtk_tree_view_get_selection", &g.treeSelection},
		{"gtk_tree_view_column_new", &g.treeColumnNew}, {"gtk_tree_view_append_column", &g.treeAppendColumn},
		{"gtk_tree_view_column_set_title", &g.columnTitle}, {"gtk_tree_view_column_set_sizing", &g.columnSizing},
		{"gtk_tree_view_column_set_min_width", &g.columnMinWidth}, {"gtk_tree_view_column_pack_start", &g.columnPack},
		{"gtk_tree_view_column_add_attribute", &g.columnAttribute}, {"gtk_cell_renderer_text_new", &g.cellTextNew},
		{"gtk_tree_selection_set_mode", &g.selectionMode}, {"gtk_tree_selection_get_selected_rows", &g.selectedRows},
		{"gtk_tree_selection_select_path", &g.selectPath}, {"g_list_free", &g.listFree},
		{"gtk_tree_path_get_indices", &g.pathIndices}, {"gtk_tree_path_free", &g.pathFree},
		{"gtk_tree_path_new_from_string", &g.pathNew},
		{"gtk_label_set_ellipsize", &g.ellipsize},
		{"gtk_widget_set_tooltip_text", &g.tooltip},
		{"gtk_box_new", &g.boxNew}, {"gtk_box_pack_start", &g.pack}, {"gtk_box_pack_end", &g.packEnd},
		{"gtk_label_new", &g.labelNew}, {"gtk_label_set_text", &g.setText},
		{"gtk_label_set_mnemonic_widget", &g.labelFor},
		{"gtk_label_set_line_wrap", &g.wrap}, {"gtk_label_set_xalign", &g.xalign},
		{"gtk_label_set_max_width_chars", &g.maxWidth}, {"gtk_button_new_with_label", &g.buttonNew},
		{"gtk_button_set_label", &g.buttonLabel},
		{"gtk_combo_box_text_new", &g.comboNew}, {"gtk_combo_box_text_append_text", &g.comboAppend},
		{"gtk_combo_box_set_active", &g.comboSet}, {"gtk_combo_box_get_active", &g.comboActive},
		{"gtk_widget_get_style_context", &g.styleContext}, {"gtk_style_context_add_class", &g.addClass},
		{"gtk_style_context_remove_class", &g.removeClass}, {"gtk_widget_set_sensitive", &g.setSensitive},
		{"gtk_widget_set_visible", &g.setVisible}, {"gtk_widget_set_no_show_all", &g.noShowAll},
		{"gtk_widget_set_halign", &g.halign}, {"gtk_widget_set_valign", &g.valign},
		{"gtk_widget_set_size_request", &g.sizeRequest},
		{"gtk_progress_bar_set_fraction", &g.fraction},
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

func runWindow(app *workflow) error {
	// Limit localisation of GTK-owned controls to this process.
	_ = os.Setenv("LANGUAGE", "en_SG:en")
	_ = os.Setenv("LC_MESSAGES", "C")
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
		idle        func(uintptr, uintptr) uint32
		mainLoop    func()
		quit        func()
		cssNew      func() uintptr
		cssLoad     func(uintptr, string, int64, uintptr) int32
		screen      func() uintptr
		addProvider func(uintptr, uintptr, uint32)
		iconName    func(uintptr, string)
		iconSet     func(uintptr, uintptr)
		iconLoader  func(string, uintptr) uintptr
		iconWrite   func(uintptr, *byte, uintptr, uintptr) int32
		iconFinish  func(uintptr, uintptr) int32
		iconPixbuf  func(uintptr) uintptr
	)
	w := &gtkWindow{app: app, lib: lib}
	list := append(w.gtk.bindings(),
		binding{"gtk_init_check", &initCheck}, binding{"gtk_window_new", &windowNew},
		binding{"gtk_window_set_default_size", &windowSize}, binding{"gtk_window_set_position", &position},
		binding{"g_timeout_add", &timeout}, binding{"g_idle_add", &idle}, binding{"gtk_main", &mainLoop}, binding{"gtk_main_quit", &quit},
		binding{"gtk_css_provider_new", &cssNew}, binding{"gtk_css_provider_load_from_data", &cssLoad},
		binding{"gdk_screen_get_default", &screen},
		binding{"gtk_style_context_add_provider_for_screen", &addProvider},
		binding{"gtk_window_set_icon_name", &iconName},
		binding{"gtk_window_set_icon", &iconSet},
		binding{"gdk_pixbuf_loader_new_with_type", &iconLoader},
		binding{"gdk_pixbuf_loader_write", &iconWrite},
		binding{"gdk_pixbuf_loader_close", &iconFinish},
		binding{"gdk_pixbuf_loader_get_pixbuf", &iconPixbuf},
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
	g.windowTitle(w.window, appTitle)
	iconName(w.window, "encryption-assistant")
	windowSize(w.window, desktopWidth, desktopHeight)
	position(w.window, 1)
	w.class(w.window, "ea-window")
	if err := registerGTKDrop(w, app); err != nil {
		return err
	}

	root := g.boxNew(1, 12)
	g.border(root, windowInset)
	g.containerAdd(w.window, root)

	header := g.boxNew(0, 12)
	icon := g.imageFromIcon("changes-prevent-symbolic", 3)
	w.class(icon, "ea-icon")
	g.valign(icon, 3) // GTK_ALIGN_CENTER
	g.pack(header, icon, 0, 0, 0)
	g.pack(header, w.label(appTitle, "ea-title"), 0, 0, 0)
	g.pack(root, header, 0, 0, 0)

	click := purego.NewCallback(func(_ uintptr, index uintptr) {
		if index == buttonEncrypt {
			app.keepOriginal = g.comboActive(w.naming) == 1
		}
		app.action(int(index), w.selectedFiles()...)
	})
	sizeButton := func(b uintptr) {
		w.class(b, "ea-control")
		g.sizeRequest(b, -1, controlHeight)
		g.valign(b, 3) // GTK_ALIGN_CENTER
	}
	button := func(row uintptr, index int, classes ...string) {
		b := g.buttonNew(buttonLabels[index])
		sizeButton(b)
		for _, c := range classes {
			w.class(b, c)
		}
		g.connect(b, "clicked", click, uintptr(index), 0, 0)
		g.pack(row, b, 0, 0, 0)
		w.controls[index] = b
	}

	card := func(expand int32) uintptr {
		body := g.boxNew(1, controlGap)
		w.class(body, "ea-card")
		g.pack(root, body, expand, 1, 0)
		return body
	}
	keyCard := card(0)
	keyRow := g.boxNew(0, controlGap)
	g.pack(keyCard, keyRow, 0, 0, 0)
	keyText := g.boxNew(1, 3)
	g.pack(keyRow, keyText, 1, 1, 0)
	g.pack(keyText, w.label(keyHeading, "ea-heading"), 0, 0, 0)
	w.keyName = w.label("", "ea-name")
	w.keyDetail = w.label("", "ea-detail")
	for _, label := range []uintptr{w.keyName, w.keyDetail} {
		g.wrap(label, 0)
		g.ellipsize(label, 2)
		g.pack(keyText, label, 0, 0, 0)
	}
	g.noShowAll(w.keyDetail, 1)
	button(keyRow, buttonChooseKey)
	button(keyRow, buttonCreateKey)

	filesCard := card(1)
	filesRow := g.boxNew(0, controlGap)
	g.pack(filesCard, filesRow, 0, 0, 0)
	filesText := g.boxNew(1, 3)
	g.pack(filesRow, filesText, 1, 1, 0)
	g.pack(filesText, w.label(filesHeading, "ea-heading"), 0, 0, 0)
	w.filesName = w.label("", "ea-detail")
	g.pack(filesText, w.filesName, 0, 0, 0)
	button(filesRow, buttonAddFiles)
	button(filesRow, buttonAddFolder)
	g.pack(filesCard, w.label(filesHint, "ea-hint"), 0, 0, 0)

	scroll := g.scrollNew(0, 0)
	g.minContentHeight(scroll, 128)
	g.scrollPolicy(scroll, 1, 1) // show horizontal and vertical scrollbars as needed
	g.overlayScrolling(scroll, 0)
	w.class(scroll, "ea-file-list")
	var types [len(fileHeadings)]uintptr
	for i := range types {
		types[i] = gTypeString
	}
	w.fileStore = g.storeNew(int32(len(types)), &types[0])
	w.fileList = g.treeNew(w.fileStore)
	g.unref(w.fileStore)
	w.fileSelection = g.treeSelection(w.fileList)
	g.selectionMode(w.fileSelection, 3) // GTK_SELECTION_MULTIPLE
	for i, title := range fileHeadings {
		column, cell := g.treeColumnNew(), g.cellTextNew()
		g.columnTitle(column, title)
		g.columnSizing(column, 1) // GTK_TREE_VIEW_COLUMN_AUTOSIZE
		g.columnMinWidth(column, [...]int32{136, 80, 164, 124}[i])
		g.columnPack(column, cell, 1)
		g.columnAttribute(column, cell, "text", int32(i))
		g.treeAppendColumn(w.fileList, column)
	}
	g.containerAdd(scroll, w.fileList)
	g.pack(filesCard, scroll, 1, 1, 0)

	listActions := g.boxNew(0, controlGap)
	g.halign(listActions, 2)
	g.pack(filesCard, listActions, 0, 0, 0)
	button(listActions, buttonClear)
	w.removeButton = g.buttonNew(removeSelectedLabel)
	sizeButton(w.removeButton)
	g.pack(listActions, w.removeButton, 0, 0, 0)
	g.connect(w.removeButton, "clicked", purego.NewCallback(func(_, _ uintptr) {
		app.removeItems(w.selectedFiles()...)
	}), 0, 0, 0)
	g.connect(w.fileSelection, "changed", purego.NewCallback(func(_, _ uintptr) {
		w.updateSelection()
	}), 0, 0, 0)

	actionRow := g.boxNew(0, controlGap)
	w.class(actionRow, "ea-toolbar")
	g.pack(root, actionRow, 0, 0, 0)
	label := w.label(namingLabel, "ea-naming")
	g.valign(label, 3)
	g.pack(actionRow, label, 0, 0, 0)
	w.naming = g.comboNew()
	g.labelFor(label, w.naming)
	w.class(w.naming, "ea-combo")
	g.valign(w.naming, 3)
	g.sizeRequest(w.naming, namingWidth, controlHeight)
	for _, choice := range namingChoices {
		g.comboAppend(w.naming, choice)
	}
	g.comboSet(w.naming, 0)
	g.tooltip(w.naming, namingHelp)
	g.pack(actionRow, w.naming, 0, 0, 0)
	actions := g.boxNew(0, controlGap)
	g.packEnd(actionRow, actions, 0, 0, 0)
	button(actions, buttonDecrypt)
	button(actions, buttonEncrypt, "suggested-action")
	g.sizeRequest(w.controls[buttonDecrypt], 120, actionHeight)
	g.sizeRequest(w.controls[buttonEncrypt], 120, actionHeight)

	w.statusBox = g.boxNew(1, 8)
	w.class(w.statusBox, "ea-status")
	g.pack(root, w.statusBox, 0, 0, 0)
	statusRow := g.boxNew(0, 12)
	g.pack(w.statusBox, statusRow, 0, 0, 0)
	w.status = w.label("", "ea-message-text")
	g.maxWidth(w.status, 90)
	g.pack(statusRow, w.status, 1, 1, 0)
	cancel := g.buttonNew(buttonLabels[buttonCancel])
	sizeButton(cancel)
	g.connect(cancel, "clicked", click, uintptr(buttonCancel), 0, 0)
	g.noShowAll(cancel, 1)
	g.packEnd(statusRow, cancel, 0, 0, 0)
	w.controls[buttonCancel] = cancel
	w.progress = g.progressNew()
	g.noShowAll(w.progress, 1)
	g.pack(w.statusBox, w.progress, 0, 0, 0)
	w.lastTone = -1

	app.window = w
	g.connect(w.window, "delete-event", purego.NewCallback(func(_, _, _ uintptr) int32 {
		if app.busy() {
			app.say(toneBusy, "Please wait for the current task to finish, or click Cancel first.")
			return 1
		}
		quit()
		return 0
	}), 0, 0, 0)
	timeout(70, purego.NewCallback(func(_ uintptr) int32 {
		app.poll()
		return 1
	}), 0)
	g.showAll(w.statusBox)
	g.noShowAll(w.statusBox, 1)
	app.showInitialState()
	g.showAll(w.window)
	// GTK queues layout and redraw before idle callbacks.
	idle(purego.NewCallback(func(_ uintptr) int32 {
		if loader := iconLoader("png", 0); loader != 0 {
			written := iconWrite(loader, &iconPNG[0], uintptr(len(iconPNG)), 0)
			if iconFinish(loader, 0) != 0 && written != 0 {
				iconSet(w.window, iconPixbuf(loader))
			}
			g.unref(loader)
		}
		return 0
	}), 0)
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

func (w *gtkWindow) selectedFiles() []int {
	g := &w.gtk
	list := g.selectedRows(w.fileSelection, 0)
	defer g.listFree(list)
	var selected []int
	for row := list; row != nil; row = row.next {
		path := uintptr(row.data)
		selected = append(selected, int(*g.pathIndices(path)))
		g.pathFree(path)
	}
	return selected
}

func (w *gtkWindow) updateSelection() {
	count := len(w.selectedFiles())
	w.gtk.setText(w.filesName, filesTitle(len(w.files), count))
	w.gtk.setSensitive(w.removeButton, boolInt(w.canRemove && count > 0))
}

func (w *gtkWindow) renderFiles(files []fileRow) {
	g := &w.gtk
	selected := retainedSelection(w.files, files, w.selectedFiles())
	g.storeClear(w.fileStore)
	for _, file := range files {
		var iter gtkTreeIter
		g.storeAppend(w.fileStore, &iter)
		for i, text := range file.cells() {
			var value gtkValue
			g.valueInit(&value, gTypeString)
			g.valueString(&value, text)
			g.storeSet(w.fileStore, &iter, int32(i), &value)
			g.valueUnset(&value)
		}
	}
	w.files = slices.Clone(files)
	for _, index := range selected {
		path := g.pathNew(strconv.Itoa(index))
		g.selectPath(w.fileSelection, path)
		g.pathFree(path)
	}
}

func (w *gtkWindow) render(v view) {
	g := &w.gtk
	g.setText(w.keyName, v.keyName)
	g.setText(w.keyDetail, v.keyDetail)
	if (len(w.files) == 0) != (len(v.files) == 0) {
		g.buttonLabel(w.controls[buttonAddFiles], v.addFilesLabel())
	}
	g.setVisible(w.keyDetail, boolInt(v.keyDetail != ""))
	if !slices.Equal(w.files, v.files) {
		w.renderFiles(v.files)
	}

	g.setText(w.status, v.status)
	g.setVisible(w.statusBox, boolInt(v.status != "" || v.progress >= 0))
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
	g.setSensitive(w.naming, boolInt(v.progress < 0))
	w.canRemove = v.enabled[buttonClear]
	w.updateSelection()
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
	return w.gtk.nativeNew(title, w.window, action, accept, "Cancel")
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
	dialog := w.chooser(title, 0, "Use this key")
	defer w.finish(dialog)
	if w.gtk.nativeRun(dialog) != -3 {
		return ""
	}
	return w.filename(dialog)
}

func (w *gtkWindow) pickFiles(title string) []string {
	dialog := w.chooser(title, 0, "Add")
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
	dialog := w.chooser(title, 2, "Select folder")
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
	dialog := w.chooser(title, 1, "Save")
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
	if w.changedCallback == 0 {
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
	}
	g := &w.gtk
	d := &passphraseDialog{dialog: g.dialogNew()}
	g.windowTitle(d.dialog, title)
	g.transient(d.dialog, w.window)
	g.modal(d.dialog, 1)
	g.resizable(d.dialog, 0)
	g.addButton(d.dialog, "Cancel", -6)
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
	check := g.checkNew("Show passphrase")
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
	d := w.newPassphraseDialog("Unlock key", "Unlock your key", unlockMessage(keyName, retry), "Unlock", []string{"Passphrase"})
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
	d := w.newPassphraseDialog("Create a passphrase", "Protect your new key", createIntro, "Create key",
		[]string{"Passphrase", "Type it again to confirm"})
	needs := w.label("Your passphrase needs:", "")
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
				app.say(toneError, fmt.Sprintf("You can drop up to %d items at a time.", maxItems))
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
	g.windowTitle(dialog, zipTitle)
	g.transient(dialog, w.window)
	g.modal(dialog, 1)
	g.addButton(dialog, "Save separately", -9)
	g.addButton(dialog, "Package as ZIP", -8)
	g.defaultResponse(dialog, -9)
	label := w.label(zipQuestion, "")
	g.maxWidth(label, 48)
	content := g.contentArea(dialog)
	g.border(content, 18)
	g.pack(content, label, 0, 0, 0)
	g.showAll(dialog)
	return g.dialogRun(dialog) == -8
}
