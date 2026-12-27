// Package client runs the native desktop window. The workflow in this file is
// shared by every platform; the window_*.go files only draw it.
package client

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"encryption-assistant/internal/container"
	"encryption-assistant/internal/output"
)

// Prompts the operation runner passes to its passphrase callback. The desktop
// app recognises them and shows the matching dialog; the terminal prints them.
const (
	PromptUnlock      = "Key passphrase: "
	PromptUnlockRetry = "Incorrect passphrase, please try again: "
	PromptNew         = "New key passphrase: "
	PromptRepeat      = "Repeat key passphrase: "
)

const (
	appTitle = "Encryption Assistant"

	keyHeading   = "Encryption key"
	filesHeading = "Files"
	filesHint    = "Drag and drop files or folders here."

	maxItems = 32

	zipTitle    = "Package encrypted files"
	zipQuestion = "Save the encrypted copies in one ZIP archive?"
)

// The desktop layouts use logical units and leave control rendering to the
// platform. The file table takes the space added when the window grows.
const (
	desktopWidth     = 720
	desktopHeight    = 660
	desktopMinHeight = 560
	windowInset      = 24
	contentInset     = windowInset + 16
	controlGap       = 8
	controlHeight    = 34

	toolbarInset        = 8
	actionTop           = 524
	actionHeight        = 36
	namingWidth         = 208
	removeSelectedLabel = "Remove selected"
	namingHelp          = "Applies to encryption. Original names are visible on the encrypted copies."
)

// Buttons, in the order every platform creates them.
const (
	buttonChooseKey = iota
	buttonCreateKey
	buttonAddFiles
	buttonAddFolder
	buttonClear
	buttonEncrypt
	buttonDecrypt
	buttonCancel
	buttonCount
)

var buttonLabels = [buttonCount]string{
	"Choose key…", "Create new key…", "Add files…", "Add folder…", "Clear list", "Encrypt", "Decrypt", "Cancel",
}

func (v view) addFilesLabel() string {
	if len(v.files) > 0 {
		return "Add more files…"
	}
	return buttonLabels[buttonAddFiles]
}

type tone int

const (
	toneGuide tone = iota
	toneBusy
	toneSuccess
	toneError
)

// view is everything a window needs to draw the current state.
type view struct {
	keyName, keyDetail string
	keyReady           bool
	files              []fileRow
	status             string
	tone               tone
	progress           int // 0-100, or -1 to hide the progress bar
	enabled            [buttonCount]bool
}

type fileRow struct {
	path, name, size, modified, directory string
}

const namingLabel = "Output filenames"

var namingChoices = [...]string{"Random names", "Keep original names"}

var fileHeadings = [...]string{"Name", "Size", "Date modified", "Location"}

func (row fileRow) cells() [len(fileHeadings)]string {
	return [...]string{row.name, row.size, row.modified, row.directory}
}

func describeFile(path string, info fs.FileInfo) fileRow {
	row := fileRow{
		path: path, name: displayPath(filepath.Base(path)), directory: displayPath(filepath.Dir(path)),
		size: "—", modified: "—",
	}
	if info != nil {
		if !info.IsDir() {
			row.size = fileSize(info.Size())
		}
		row.modified = info.ModTime().Local().Format("02 Jan 2006, 15:04:05")
	}
	return row
}

func fileSize(bytes int64) string {
	switch {
	case bytes == 0:
		return "0 KB"
	case bytes < 1000:
		return "<1 KB"
	}
	units := [...]string{"KB", "MB", "GB", "TB", "PB", "EB"}
	size := float64(bytes) / 1000
	unit := 0
	for size >= 999.95 && unit < len(units)-1 {
		size /= 1000
		unit++
	}
	decimal := strings.TrimSuffix(strconv.FormatFloat(size, 'f', 1, 64), ".0")
	return decimal + " " + units[unit]
}

func filesTitle(total, selected int) string {
	switch {
	case selected > 0:
		return fmt.Sprintf("%d of %d selected", selected, total)
	case total == 0:
		return "No items in list"
	case total == 1:
		return "1 item in list"
	default:
		return fmt.Sprintf("%d items in list", total)
	}
}

// Keep selections attached to the same paths when rows are added or removed.
func retainedSelection(previous, current []fileRow, indices []int) []int {
	paths := make(map[string]bool, len(indices))
	for _, index := range indices {
		if index >= 0 && index < len(previous) {
			paths[previous[index].path] = true
		}
	}
	var retained []int
	for index, row := range current {
		if paths[row.path] {
			retained = append(retained, index)
		}
	}
	return retained
}

func displayPath(path string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case '\n', '\r':
			return '↵'
		case '\t':
			return '⇥'
		}
		return r
	}, path)
}

type window interface {
	pickKey(title string) string
	pickFiles(title string) []string
	pickFolder(title, start string) string
	save(title, dir, name string) string
	render(view)
	confirmZip() bool
	// unlock asks for the passphrase of an existing key. retry is true after
	// a wrong passphrase.
	unlock(keyName string, retry bool) ([]byte, error)
	// create asks for a new passphrase twice and only returns one that meets
	// every container.CheckPassphrase rule and matches its confirmation.
	create() ([]byte, error)
}

type runner func(context.Context, []string, func(int), func(string) ([]byte, error)) error

type workflow struct {
	window
	run          runner
	key          string
	initialKey   <-chan string
	keepOriginal bool
	items        []string
	rows         map[string]fileRow

	status string
	tone   tone

	job *job
}

type job struct {
	operations []operation
	newKey     string
	archive    string
	done       chan error
	cancel     context.CancelFunc
	progress   chan jobProgress
	prompts    chan promptRequest
	current    jobProgress
	cancelling bool
	waiting    bool // a passphrase dialog is open
}

type operation struct {
	args              []string
	source, target    string
	decrypt, isFolder bool
}

type jobProgress struct{ index, percent int }

type promptRequest struct {
	text  string
	reply chan promptResult
}

type promptResult struct {
	value []byte
	err   error
}

func Run(run func(context.Context, []string, func(int), func(string) ([]byte, error)) error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	initialKey := make(chan string, 1)
	go func() { initialKey <- rememberedKey() }()
	app := &workflow{run: run, initialKey: initialKey}
	return runWindow(app)
}

func (app *workflow) busy() bool { return app.job != nil }

func (app *workflow) refresh() { app.render(app.view()) }

func (app *workflow) showInitialState() {
	app.restoreInitialKey()
	app.refresh()
}

func (app *workflow) restoreInitialKey() bool {
	select {
	case key := <-app.initialKey:
		app.initialKey = nil
		if key != "" {
			app.key = key
			return true
		}
	default:
	}
	return false
}

func (app *workflow) say(t tone, text string) {
	app.tone, app.status = t, text
	app.refresh()
}

func (app *workflow) view() view {
	v := view{progress: -1, tone: app.tone, status: app.status}
	if app.key == "" {
		v.keyName = "No key selected yet"
	} else {
		v.keyReady = true
		v.keyName = filepath.Base(app.key)
		v.keyDetail = fmt.Sprintf("In %s", filepath.Dir(app.key))
	}
	v.files = make([]fileRow, 0, len(app.items))
	for _, path := range app.items {
		row, ok := app.rows[path]
		if !ok {
			row = describeFile(path, nil)
		}
		v.files = append(v.files, row)
	}
	if app.busy() {
		v.enabled[buttonCancel] = !app.job.cancelling
		v.progress = app.job.overall()
		v.tone = toneBusy
		v.status = app.job.describe()
		switch {
		case app.job.cancelling:
			v.status = "Cancelling…"
		case app.job.waiting:
			v.status = "Waiting for your passphrase…"
		}
		return v
	}
	for _, b := range []int{buttonChooseKey, buttonCreateKey, buttonAddFiles, buttonAddFolder} {
		v.enabled[b] = true
	}
	v.enabled[buttonClear] = len(app.items) > 0
	v.enabled[buttonEncrypt] = app.key != "" && len(app.items) > 0
	v.enabled[buttonDecrypt] = v.enabled[buttonEncrypt]
	if v.status == "" {
		v.tone = toneGuide
		switch {
		case app.key == "" && len(app.items) == 0:
			v.status = "Choose or create a key."
		case app.key == "":
			v.status = "Choose or create a key."
		case len(app.items) == 0:
			v.status = "Add files or folders."
		}
	}
	return v
}

func (app *workflow) action(button int, selected ...int) {
	if app.busy() {
		if button == buttonCancel && !app.job.cancelling {
			app.job.cancelling = true
			app.job.cancel()
			app.refresh()
		}
		return
	}
	switch button {
	case buttonChooseKey:
		if key := app.pickKey("Choose your key file"); key != "" {
			app.useKey(key)
			app.say(toneGuide, "")
		}
	case buttonCreateKey:
		dir := ""
		if home, err := os.UserHomeDir(); err == nil {
			dir = home
		}
		if path := withExtension(app.save("Save your new key", dir, "private.key"), ".key"); path != "" {
			app.start([]operation{{args: []string{"keygen", "-out", path}, target: path}}, path, "")
		}
	case buttonAddFiles:
		app.add(app.pickFiles("Add files"))
	case buttonAddFolder:
		if dir := app.pickFolder("Add a folder to encrypt", ""); dir != "" {
			app.add([]string{dir})
		}
	case buttonClear:
		app.clearItems()
		app.say(toneGuide, "")
	case buttonEncrypt, buttonDecrypt:
		items := app.items
		if len(selected) > 0 {
			items = app.selectedItems(selected)
		}
		app.process(button == buttonDecrypt, items)
	}
}

func (app *workflow) selectedItems(indices []int) []string {
	var paths []string
	for _, index := range indices {
		if index >= 0 && index < len(app.items) {
			paths = append(paths, app.items[index])
		}
	}
	return paths
}

func (app *workflow) removeItems(indices ...int) {
	if app.busy() {
		return
	}
	if paths := app.selectedItems(indices); len(paths) != 0 {
		app.discard(paths)
		app.say(toneGuide, "")
	}
}

func (app *workflow) discard(paths []string) {
	for _, path := range paths {
		delete(app.rows, path)
	}
	app.items = slices.DeleteFunc(slices.Clone(app.items), func(path string) bool { return slices.Contains(paths, path) })
}

func (app *workflow) clearItems() {
	app.items = nil
	app.rows = nil
}

func (app *workflow) useKey(path string) {
	app.initialKey = nil
	app.key = path
	rememberKey(path)
}

// drop accepts paths dragged onto the window.
func (app *workflow) drop(paths []string) bool {
	if app.busy() || len(paths) == 0 {
		return false
	}
	for _, path := range paths {
		if !filepath.IsAbs(path) {
			return false
		}
	}
	return app.add(paths)
}

func (app *workflow) add(paths []string) bool {
	if len(paths) == 0 {
		return false
	}
	seen := make(map[string]bool, len(app.items))
	if app.rows == nil {
		app.rows = make(map[string]fileRow)
	}
	for _, item := range app.items {
		seen[item] = true
	}
	added := 0
	for _, path := range paths {
		if seen[path] {
			continue
		}
		info, err := os.Stat(path)
		if err != nil {
			app.say(toneError, fmt.Sprintf("Could not open %s: %s", filepath.Base(path), friendly(err)))
			return false
		}
		if len(app.items) == maxItems {
			app.say(toneError, fmt.Sprintf("You can add up to %d items at a time. Process these first, then add the rest.", maxItems))
			return added > 0
		}
		seen[path] = true
		app.items = append(app.items, path)
		app.rows[path] = describeFile(path, info)
		added++
	}
	app.say(toneGuide, "")
	return true
}

// plan works out the command and suggested output name for each item.
func plan(items []string, decrypt, keepOriginal bool) ([]operation, error) {
	var ops []operation
	for _, src := range items {
		info, err := os.Stat(src)
		if err != nil {
			return nil, errors.New(fmt.Sprintf("Could not open %s: %s", filepath.Base(src), friendly(err)))
		}
		op := operation{source: src, decrypt: decrypt, isFolder: info.IsDir()}
		command, name := "encrypt", ""
		switch {
		case info.IsDir() && decrypt:
			return nil, errors.New(fmt.Sprintf("%s is a folder. To decrypt, add the encrypted file instead", filepath.Base(src)))
		case info.IsDir():
			command = "encrypt-dir"
		case decrypt:
			command = "decrypt"
		}
		if !decrypt {
			if keepOriginal {
				name = filepath.Base(src)
				if info.IsDir() {
					name += ".enc"
				}
			} else {
				ext := output.OriginalExtension(src)
				if info.IsDir() {
					ext = ".enc"
				}
				name = output.EncryptedName(ext)
			}
		}
		op.args = []string{command, "-in", src}
		op.target = name
		ops = append(ops, op)
	}
	return ops, nil
}

// withExtension adds ext to a chosen path that has lost it, for example when
// the person retyped the name in a dialog that hides extensions. Without it
// the saved file would not open in the right program.
func withExtension(path, ext string) string {
	if path == "" || ext == "" || filepath.Ext(path) != "" {
		return path
	}
	return path + ext
}

func (app *workflow) process(decrypt bool, items []string) {
	if app.key == "" {
		app.say(toneError, "Please choose or create a key first.")
		return
	}
	if len(items) == 0 {
		app.say(toneError, "Please add at least one file or folder first.")
		return
	}
	ops, err := plan(items, decrypt, app.keepOriginal)
	if err != nil {
		app.say(toneError, err.Error())
		return
	}
	saveTitle := "Save the encrypted file as"
	folderTitle := "Choose a folder to save the encrypted files in"
	var archive string
	if decrypt {
		dir := app.pickFolder("Choose a folder to save the decrypted files in", filepath.Dir(ops[0].source))
		if dir == "" {
			return
		}
		for i := range ops {
			ops[i].target = dir
		}
	} else if len(ops) == 1 && !app.keepOriginal {
		dst := withExtension(app.save(saveTitle, filepath.Dir(ops[0].source), ops[0].target), filepath.Ext(ops[0].target))
		if dst == "" {
			return
		}
		ops[0].target = dst
	} else {
		var dir string
		if len(ops) > 1 && app.confirmZip() {
			archive = withExtension(app.save("Save the encrypted ZIP archive", filepath.Dir(ops[0].source), output.EncryptedName(".zip")), ".zip")
			if archive == "" {
				return
			}
		} else {
			dir = app.pickFolder(folderTitle, filepath.Dir(ops[0].source))
			if dir == "" {
				return
			}
		}
		names := make(map[string]bool)
		for i := range ops {
			lower := strings.ToLower(ops[i].target)
			if names[lower] {
				app.say(toneError, fmt.Sprintf("Two of the items would be saved as %s. Rename one of them, or process them separately.", ops[i].target))
				return
			}
			names[lower] = true
			if archive != "" {
				continue
			}
			ops[i].target = filepath.Join(dir, ops[i].target)
			if _, err := os.Lstat(ops[i].target); err == nil {
				app.say(toneError, fmt.Sprintf("%s already exists in that folder. Existing files are never overwritten, so move or rename it, or choose another folder.", filepath.Base(ops[i].target)))
				return
			}
		}
	}
	for i := range ops {
		ops[i].args = append(ops[i].args, "-key", app.key)
	}
	app.start(ops, "", archive)
}

func (app *workflow) start(ops []operation, newKey, archive string) {
	j := &job{
		operations: ops,
		newKey:     newKey,
		archive:    archive,
		done:       make(chan error, 1),
		progress:   make(chan jobProgress, 1),
		prompts:    make(chan promptRequest),
	}
	ctx, cancel := context.WithCancel(context.Background())
	j.cancel = cancel
	app.job = j
	app.status = ""
	app.refresh()
	go func() {
		defer cancel()
		// One unlock per job: the passphrase is kept only until the job ends.
		var unlocked, confirmation []byte
		defer func() { clear(unlocked); clear(confirmation) }()
		ask := func(text string) ([]byte, error) {
			switch {
			case text == PromptUnlock && unlocked != nil:
				return clone(unlocked), nil
			case text == PromptRepeat && confirmation != nil:
				value := confirmation
				confirmation = nil
				return value, nil
			}
			reply := make(chan promptResult)
			select {
			case j.prompts <- promptRequest{text, reply}:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			result := <-reply
			if result.err != nil {
				return nil, result.err
			}
			switch text {
			case PromptUnlock, PromptUnlockRetry:
				clear(unlocked)
				unlocked = clone(result.value)
			case PromptNew:
				clear(confirmation)
				confirmation = clone(result.value)
			}
			return result.value, nil
		}
		execute := func(i int, args []string) error {
			err := app.run(ctx, args, func(percent int) {
				select {
				case <-j.progress:
				default:
				}
				j.progress <- jobProgress{i, percent}
			}, ask)
			if err != nil {
				return &opError{index: i, err: err}
			}
			return nil
		}
		var err error
		switch {
		case archive != "":
			err = writeZip(ctx, archive, ops, execute)
		case newKey != "":
			err = execute(0, ops[0].args)
		default:
			for i, op := range ops {
				flag := "-out"
				if op.decrypt {
					flag = "-out-dir"
				}
				err = execute(i, append(op.args, flag, op.target))
				if err != nil {
					break
				}
			}
		}
		j.done <- err
	}()
}

type opError struct {
	index int
	err   error
}

func (e *opError) Error() string { return e.err.Error() }
func (e *opError) Unwrap() error { return e.err }

func clone(b []byte) []byte { return append([]byte{}, b...) }

func (j *job) overall() int {
	if len(j.operations) == 0 {
		return 0
	}
	return (j.current.index*100 + j.current.percent) / len(j.operations)
}

func (j *job) describe() string {
	if j.newKey != "" {
		return "Creating your key…"
	}
	op := j.operations[j.current.index]
	verb := "Encrypting"
	if op.decrypt {
		verb = "Checking and decrypting"
	}
	where := filepath.Base(op.source)
	if len(j.operations) > 1 {
		where = fmt.Sprintf("%d of %d: %s", j.current.index+1, len(j.operations), where)
	}
	return fmt.Sprintf("%s %s… %d%%", verb, where, j.overall())
}

// poll runs on the UI thread on a timer and moves the current job forward.
func (app *workflow) poll() {
	j := app.job
	if j == nil {
		if app.restoreInitialKey() {
			app.refresh()
		}
		return
	}
	select {
	case request := <-j.prompts:
		j.waiting = true
		app.refresh()
		defer func() { j.waiting = false }()
		var (
			secret []byte
			err    error
		)
		switch request.text {
		case PromptNew, PromptRepeat:
			secret, err = app.create()
		case PromptUnlockRetry:
			secret, err = app.unlock(filepath.Base(app.key), true)
		default:
			secret, err = app.unlock(filepath.Base(app.key), false)
		}
		request.reply <- promptResult{secret, err}
	case p := <-j.progress:
		j.current = p
		app.refresh()
	case err := <-j.done:
		app.job = nil
		app.finish(j, err)
	default:
	}
}

func (app *workflow) finish(j *job, err error) {
	var failed *opError
	completed := len(j.operations)
	if err != nil {
		completed = 0
		if errors.As(err, &failed) && j.archive == "" {
			completed = failed.index
		}
	}
	kept := ""
	if j.newKey == "" && completed > 0 {
		paths := make([]string, 0, completed)
		for _, op := range j.operations[:completed] {
			paths = append(paths, op.source)
		}
		app.discard(paths)
		if err != nil {
			kept = fmt.Sprintf(" %d of %d items had already finished and were saved.", completed, len(j.operations))
		}
	}
	switch {
	case errors.Is(err, context.Canceled):
		app.say(toneGuide, "Cancelled. Nothing else was saved."+kept)
	case err != nil:
		what := ""
		if j.newKey == "" && failed != nil {
			what = filepath.Base(j.operations[failed.index].source) + ": "
		}
		app.say(toneError, ""+what+friendly(err)+kept)
	case j.newKey != "":
		app.useKey(j.newKey)
		app.say(toneSuccess, fmt.Sprintf("Key created and selected: %s. Keep a backup.", filepath.Base(j.newKey)))
	case j.archive != "":
		app.say(toneSuccess, fmt.Sprintf("Saved %d encrypted items in %s.", len(j.operations), j.archive))
	default:
		op := j.operations[0]
		if op.decrypt {
			app.say(toneSuccess, fmt.Sprintf("%d items were decrypted and saved in %s.", len(j.operations), op.target))
			return
		}
		if len(j.operations) == 1 {
			app.say(toneSuccess, fmt.Sprintf("%s was encrypted and saved as %s in %s.", filepath.Base(op.source), filepath.Base(op.target), filepath.Dir(op.target)))
		} else {
			app.say(toneSuccess, fmt.Sprintf("%d items were encrypted and saved in %s.", len(j.operations), filepath.Dir(op.target)))
		}
	}
}

// friendly turns an error into a sentence a non-technical user can act on.
func friendly(err error) string {
	switch {
	case errors.Is(err, container.ErrInvalidKeyFile):
		return "The passphrase is incorrect, or the file chosen is not a key file."
	case errors.Is(err, container.ErrInvalid), errors.Is(err, container.ErrEnvelopeKey):
		return "This file could not be decrypted. It may have been encrypted with a different key, or it may be damaged."
	case errors.Is(err, fs.ErrExist):
		return "A file with that name already exists. Existing files are never overwritten, so please choose a different name."
	case errors.Is(err, fs.ErrPermission):
		return "Permission denied. Check that you are allowed to read the file and save in that folder."
	case errors.Is(err, fs.ErrNotExist):
		return "The file or folder could not be found. It may have been moved or deleted."
	}
	return sentence(err.Error())
}

func sentence(text string) string {
	if text == "" {
		return text
	}
	text = strings.ToUpper(text[:1]) + text[1:]
	if !strings.HasSuffix(text, ".") {
		text += "."
	}
	return text
}

// passphraseStatus describes each rule for the create dialogs, plus whether
// the confirmation matches. ok reports whether the passphrase can be used.
func passphraseStatus(passphrase, confirmation []byte) (rules []container.PassphraseRequirement, ok bool) {
	rules = container.CheckPassphrase(passphrase)
	rules = append(rules, container.PassphraseRequirement{
		Label: "Both passphrases match",
		Met:   len(confirmation) > 0 && string(passphrase) == string(confirmation),
	})
	ok = container.ValidatePassphrase(passphrase) == nil
	for _, rule := range rules {
		ok = ok && rule.Met
	}
	return rules, ok
}

const createIntro = "Set a passphrase for the new key."

func unlockMessage(keyName string, retry bool) string {
	if retry {
		return "That passphrase is incorrect. Please try again. Passphrases are case-sensitive, so check that Caps Lock is off."
	}
	return fmt.Sprintf("Enter the passphrase for %s.", keyName)
}

func rememberPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "Encryption Assistant", "last-key")
}

// rememberedKey returns the key used last time, if it still exists.
func rememberedKey() string {
	path := rememberPath()
	if path == "" {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) > 4096 {
		return ""
	}
	key := strings.TrimSpace(string(data))
	if !filepath.IsAbs(key) {
		return ""
	}
	if info, err := os.Stat(key); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return key
}

// rememberKey records where the key is, never the key itself.
func rememberKey(key string) {
	path := rememberPath()
	if path == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err == nil {
		_ = os.WriteFile(path, []byte(key+"\n"), 0o600)
	}
}
